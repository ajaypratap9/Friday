package com.ajay.friday.call

import android.annotation.SuppressLint
import android.content.Context
import android.media.AudioAttributes
import android.media.AudioFormat
import android.media.AudioManager
import android.media.AudioRecord
import android.media.AudioTrack
import android.media.MediaRecorder
import android.media.audiofx.AcousticEchoCanceler
import android.util.Base64
import android.os.SystemClock
import android.util.Log
import java.util.concurrent.ArrayBlockingQueue
import java.util.concurrent.atomic.AtomicInteger
import org.json.JSONObject
import java.io.BufferedInputStream
import java.io.EOFException
import java.io.InputStream
import java.io.OutputStream
import java.net.InetSocketAddress
import java.net.Socket
import java.net.URI
import java.net.URLEncoder
import java.security.SecureRandom
import java.util.concurrent.atomic.AtomicBoolean
import javax.net.ssl.SSLSocket
import javax.net.ssl.SSLSocketFactory

data class LiveDuplexCallbacks(
    val onReady: (String) -> Unit,
    val onUserTranscript: (String) -> Unit,
    val onAiTranscript: (String) -> Unit,
    val onTurnComplete: () -> Unit,
    val onInterrupted: () -> Unit,
    val onAudioLevel: (Float) -> Unit,
    val onError: (String) -> Unit,
    val onClosed: () -> Unit,
    val onMicStarted: (Long) -> Unit = {},
    val onTaskStarted: (taskId: String, originUrl: String) -> Unit = { _, _ -> },
)

/**
 * Pure JDK RFC6455 WebSocket + Android AudioRecord(16kHz)/AudioTrack(24kHz) duplex client
 * wired to fridayd's `/v1/live/duplex` Gemini Bidi bridge.
 */
class LiveAudioDuplexClient(
    private val context: Context,
    private val baseUrl: String,
    private val bearerToken: String,
    private val sslFactory: SSLSocketFactory?,
    private val callbacks: LiveDuplexCallbacks,
    private val callId: String = "",
    private val mediaTicket: String = "",
) {
    private val running = AtomicBoolean(false)
    private val muted = AtomicBoolean(false)
    @Volatile private var socket: Socket? = null
    @Volatile private var outStream: OutputStream? = null
    private val writeLock = Any()
    private val rng = SecureRandom()
    private val voice = VoiceFrames()
    private data class SpeakerChunk(val pcm: ByteArray, val generation: Int)
    private val playback = ArrayBlockingQueue<SpeakerChunk>(32)
    private val generation = AtomicInteger()
    private val ready = AtomicBoolean(false)
    private val firstReply = AtomicBoolean(false)
    @Volatile private var audioTrack: AudioTrack? = null
    @Volatile private var sender: Thread? = null
    @Volatile private var player: Thread? = null
    private var started = 0L

    private fun mark(event: String): Long {
        val elapsed = SystemClock.elapsedRealtime() - started
        Log.i("FridayVoice", "$event=$elapsed")
        return elapsed
    }

    fun setMuted(isMuted: Boolean) {
        val wasMuted = muted.getAndSet(isMuted)
        voice.mute(isMuted)
        if (!wasMuted && isMuted && running.get() && ready.get()) {
            Thread {
                runCatching { sendWsFrame(0x1, """{"type":"audio_stream_end"}""".toByteArray(Charsets.UTF_8)) }
            }.start()
        }
    }

    fun setSpeakerphone(speakerOn: Boolean) {
        val am = context.getSystemService(Context.AUDIO_SERVICE) as? AudioManager ?: return
        am.mode = AudioManager.MODE_IN_COMMUNICATION
        @Suppress("DEPRECATION")
        am.isSpeakerphoneOn = speakerOn
    }

    fun sendTextTurn(text: String) {
        if (!running.get() || !ready.get()) return
        val json = JSONObject().apply {
            put("type", "text")
            put("text", text)
        }.toString()
        Thread {
            runCatching { sendWsFrame(0x1, json.toByteArray(Charsets.UTF_8)) }
        }.start()
    }

    fun sendVideoFrameJpeg(jpegBytes: ByteArray) {
        if (!running.get() || !ready.get() || jpegBytes.isEmpty()) return
        val json = JSONObject().apply {
            put("type", "image_jpeg")
            put("data", Base64.encodeToString(jpegBytes, Base64.NO_WRAP))
        }.toString()
        Thread {
            runCatching { sendWsFrame(0x1, json.toByteArray(Charsets.UTF_8)) }
        }.start()
    }

    fun start(startMuted: Boolean = false) {
        if (!running.compareAndSet(false, true)) return
        started = SystemClock.elapsedRealtime()
        muted.set(startMuted)
        voice.mute(startMuted)
        // Only called after a deliberate start or a successful single-device answer claim.
        Thread({ worker { recordMic() } }, "FridayMic").start()
        Thread({
            try {
                worker { runLoop() }
            } finally {
                stop()
                callbacks.onClosed()
            }
        }, "FridaySocket").start()
    }

    private fun worker(action: () -> Unit) {
        try {
            if (running.get()) action()
        } catch (failure: Exception) {
            if (running.get()) {
                callbacks.onError(failure.message ?: "Voice connection lost")
                stop()
            }
        }
    }

    fun stop() {
        if (!running.getAndSet(false)) return
        voice.close()
        ready.set(false)
        playback.clear()
        // Closing directly unblocks an in-flight write even on a stalled connection.
        runCatching { socket?.close() }
        sender?.interrupt()
        player?.interrupt()
        runCatching { audioTrack?.pause() }
        runCatching { audioTrack?.flush() }
        runCatching {
            val am = context.getSystemService(Context.AUDIO_SERVICE) as AudioManager
            @Suppress("DEPRECATION")
            am.isSpeakerphoneOn = false
            am.mode = AudioManager.MODE_NORMAL
        }
        Log.i("FridayVoice", "upload_drops=${voice.dropped.get()}")
    }

    @SuppressLint("MissingPermission")
    private fun recordMic() {
        runCatching { android.os.Process.setThreadPriority(android.os.Process.THREAD_PRIORITY_AUDIO) }
        setSpeakerphone(false)
        val min = AudioRecord.getMinBufferSize(16000, AudioFormat.CHANNEL_IN_MONO,
            AudioFormat.ENCODING_PCM_16BIT).coerceAtLeast(VoiceFrames.FRAME_BYTES * 4)
        var rec: AudioRecord? = null
        var echo: AcousticEchoCanceler? = null
        try {
            for (source in listOf(MediaRecorder.AudioSource.VOICE_COMMUNICATION, MediaRecorder.AudioSource.MIC)) {
                if (!running.get()) return
                val candidate = runCatching {
                    AudioRecord(source, 16000, AudioFormat.CHANNEL_IN_MONO,
                        AudioFormat.ENCODING_PCM_16BIT, min)
                }.getOrNull() ?: continue
                if (candidate.state == AudioRecord.STATE_INITIALIZED && running.get() &&
                    runCatching {
                        candidate.startRecording()
                        candidate.recordingState == AudioRecord.RECORDSTATE_RECORDING
                    }.getOrDefault(false)) {
                    rec = candidate
                    break
                }
                candidate.release()
            }
            val mic = checkNotNull(rec) { "Microphone unavailable. Check permission and other calls." }
            echo = runCatching {
                if (AcousticEchoCanceler.isAvailable()) AcousticEchoCanceler.create(mic.audioSessionId)?.apply {
                    enabled = true
                } else null
            }.getOrNull()
            val frame = ByteArray(VoiceFrames.FRAME_BYTES)
            var first = true
            var lastLevel = 0L
            while (running.get()) {
                val n = mic.read(frame, 0, frame.size, AudioRecord.READ_BLOCKING)
                if (!running.get()) break
                check(n > 0) { "Microphone read failed ($n)" }
                if (first) {
                    callbacks.onMicStarted(mark("mic_first_ms"))
                    first = false
                }
                if (muted.get()) continue
                var peak = 0
                var sum = 0
                for (i in 0 until (n - 1) step 2) {
                    val sample = kotlin.math.abs((frame[i + 1].toInt() shl 8) or (frame[i].toInt() and 255))
                    if (sample > peak) peak = sample
                    sum += sample
                }
                voice.offer(frame, n, peak)
                val now = SystemClock.elapsedRealtime()
                if (now - lastLevel >= 50) {
                    callbacks.onAudioLevel((sum / (n * 4000f)).coerceIn(0f, 1f))
                    lastLevel = now
                }
            }
        } finally {
            runCatching { echo?.release() }
            runCatching { rec?.stop() }
            runCatching { rec?.release() }
        }
    }

    private fun upload() {
        var first = true
        while (running.get()) {
            val frame = voice.take()
            synchronized(writeLock) {
                if (running.get() && !muted.get() && voice.valid(frame)) {
                    sendWsFrame(0x2, frame.pcm)
                    if (first) {
                        mark("first_upload_ms")
                        first = false
                    }
                }
            }
        }
    }

    private fun runLoop() {
        val cidParam = callId.trim().takeIf { it.isNotEmpty() }
            ?.let { "?call_id=${URLEncoder.encode(it, "UTF-8")}" } ?: ""
        val uri = URI(baseUrl.trimEnd('/') + "/v1/live/duplex" + cidParam)
        val isTls = uri.scheme.equals("https", true) || uri.scheme.equals("wss", true)
        val port = if (uri.port > 0) uri.port else if (isTls) 443 else 80
        val rawSocket = Socket()
        socket = rawSocket
        if (!running.get()) { rawSocket.close(); return }
        rawSocket.tcpNoDelay = true
        rawSocket.soTimeout = 8_000
        rawSocket.connect(InetSocketAddress(uri.host, port), 6_000)
        val conn = if (isTls) {
            val f = sslFactory ?: (SSLSocketFactory.getDefault() as SSLSocketFactory)
            (f.createSocket(rawSocket, uri.host, port, true) as SSLSocket).apply {
                sslParameters = sslParameters.apply { endpointIdentificationAlgorithm = "HTTPS" }
                startHandshake()
            }
        } else {
            rawSocket
        }
        socket = conn
        if (!running.get()) { conn.close(); return }
        conn.soTimeout = 10_000

        val out = conn.getOutputStream()
        outStream = out
        val inp = BufferedInputStream(conn.getInputStream(), 65536)

        val wsKeyBytes = ByteArray(16).also { rng.nextBytes(it) }
        val wsKey = Base64.encodeToString(wsKeyBytes, Base64.NO_WRAP)
        val req = buildString {
            append("GET ").append(socketTarget(uri)).append(" HTTP/1.1\r\n")
            append("Host: ").append(uri.host).append(":").append(port).append("\r\n")
            append("Upgrade: websocket\r\n")
            append("Connection: Upgrade\r\n")
            append("Sec-WebSocket-Key: ").append(wsKey).append("\r\n")
            append("Sec-WebSocket-Version: 13\r\n")
            if (mediaTicket.matches(Regex("mtk-[a-f0-9]{24}"))) {
                append("X-Friday-Media: ").append(mediaTicket).append("\r\n")
            }
            append("Authorization: Bearer ").append(bearerToken).append("\r\n\r\n")
        }
        out.write(req.toByteArray(Charsets.US_ASCII))
        out.flush()

        val statusLine = readHttpLine(inp)
        if (statusLine.split(" ").getOrNull(1) != "101") {
            error("WebSocket upgrade failed: $statusLine")
        }
        while (true) {
            val line = readHttpLine(inp)
            if (line.isEmpty()) break
        }

        mark("upgrade_ms")
        player = Thread({ worker { playAudio() } }, "FridayPlayback").also { it.start() }
        while (running.get()) {
            val (op, payload) = readWsMessage(inp) ?: break
            when (op) {
                0x8 -> break
                0x9 -> sendWsFrame(0xA, payload)
                0x2 -> if (payload.isNotEmpty()) {
                    if (firstReply.compareAndSet(false, true)) mark("reply_audio_ms")
                    val chunk = SpeakerChunk(payload, generation.get())
                    if (!playback.offer(chunk)) {
                        playback.poll()
                        playback.offer(chunk)
                    }
                }
                0x1 -> handleServerJson(String(payload, Charsets.UTF_8))
            }
        }
    }

    // Speaker backpressure must never stall WebSocket reads, especially interruption events.
    private fun playAudio() {
        runCatching { android.os.Process.setThreadPriority(android.os.Process.THREAD_PRIORITY_AUDIO) }
        val minPlayBuf = AudioTrack.getMinBufferSize(
            24000,
            AudioFormat.CHANNEL_OUT_MONO,
            AudioFormat.ENCODING_PCM_16BIT,
        ).coerceAtLeast(1920)
        val track = AudioTrack.Builder()
            .setAudioAttributes(
                AudioAttributes.Builder()
                    .setUsage(AudioAttributes.USAGE_VOICE_COMMUNICATION)
                    .setContentType(AudioAttributes.CONTENT_TYPE_SPEECH)
                    .build()
            )
            .setAudioFormat(
                AudioFormat.Builder()
                    .setSampleRate(24000)
                    .setEncoding(AudioFormat.ENCODING_PCM_16BIT)
                    .setChannelMask(AudioFormat.CHANNEL_OUT_MONO)
                    .build()
            )
            .setPerformanceMode(AudioTrack.PERFORMANCE_MODE_LOW_LATENCY)
            .setBufferSizeInBytes(minPlayBuf)
            .setTransferMode(AudioTrack.MODE_STREAM)
            .build()
        try {
            audioTrack = track
            track.play()
            while (running.get()) {
                val chunk = playback.take()
                var pos = 0
                while (running.get() && pos < chunk.pcm.size && chunk.generation == generation.get()) {
                    val written = track.write(chunk.pcm, pos, minOf(960, chunk.pcm.size - pos))
                    if (chunk.generation != generation.get()) break
                    check(written > 0) { "Speaker playback failed" }
                    pos += written
                }
            }
        } finally {
            audioTrack = null
            runCatching { track.release() }
        }
    }

    private fun handleServerJson(raw: String) {
        val obj = runCatching { JSONObject(raw) }.getOrNull() ?: return
        when (obj.optString("type")) {
            "ready" -> if (running.get() && ready.compareAndSet(false, true)) {
                mark("ready_ms")
                socket?.soTimeout = 0
                voice.connected()
                sender = Thread({ worker { upload() } }, "FridayUpload").also { it.start() }
                callbacks.onReady(obj.optString("model", "gemini-live"))
            }
            "user_transcript" -> callbacks.onUserTranscript(obj.optString("text"))
            "ai_transcript" -> callbacks.onAiTranscript(obj.optString("text"))
            "task_started" -> callbacks.onTaskStarted(
                obj.optString("task_id", ""),
                obj.optString("origin_url", ""),
            )
            "turn_complete" -> callbacks.onTurnComplete()
            "interrupted" -> {
                generation.incrementAndGet()
                playback.clear()
                runCatching {
                    audioTrack?.pause()
                    audioTrack?.flush()
                    audioTrack?.play()
                }
                callbacks.onInterrupted()
            }
            "error" -> callbacks.onError(obj.optString("message", "Live error"))
        }
    }

    private fun sendWsFrame(opcode: Int, payload: ByteArray) {
        synchronized(writeLock) {
            if (!running.get()) return
            val out = outStream ?: return
            val n = payload.size
            val header = when {
                n < 126 -> byteArrayOf((0x80 or opcode).toByte(), (0x80 or n).toByte())
                n <= 0xFFFF -> byteArrayOf(
                    (0x80 or opcode).toByte(),
                    (0x80 or 126).toByte(),
                    ((n ushr 8) and 0xFF).toByte(),
                    (n and 0xFF).toByte(),
                )
                else -> byteArrayOf(
                    (0x80 or opcode).toByte(),
                    (0x80 or 127).toByte(),
                    0, 0, 0, 0,
                    ((n ushr 24) and 0xFF).toByte(),
                    ((n ushr 16) and 0xFF).toByte(),
                    ((n ushr 8) and 0xFF).toByte(),
                    (n and 0xFF).toByte(),
                )
            }
            val mask = ByteArray(4).also { rng.nextBytes(it) }
            val packet = ByteArray(header.size + 4 + n)
            header.copyInto(packet)
            mask.copyInto(packet, header.size)
            for (i in 0 until n) packet[header.size + 4 + i] =
                (payload[i].toInt() xor mask[i % 4].toInt()).toByte()
            out.write(packet)
            out.flush()
        }
    }

    private fun readHttpLine(inp: InputStream): String {
        val sb = StringBuilder()
        while (true) {
            val b = inp.read()
            if (b == -1) throw EOFException("unexpected EOF in HTTP headers")
            if (b == '\n'.code) break
            if (b != '\r'.code) sb.append(b.toChar())
        }
        return sb.toString()
    }

    private fun readWsMessage(inp: InputStream): Pair<Int, ByteArray>? {
        var msgOp = 0
        val acc = java.io.ByteArrayOutputStream()
        while (true) {
            val b1 = inp.read()
            val b2 = inp.read()
            if (b1 == -1 || b2 == -1) return null
            val fin = (b1 and 0x80) != 0
            val op = b1 and 0x0F
            var len = (b2 and 0x7F).toLong()
            if (len == 126L) {
                val hi = inp.read()
                val lo = inp.read()
                if (hi == -1 || lo == -1) return null
                len = ((hi shl 8) or lo).toLong()
            } else if (len == 127L) {
                var v = 0L
                for (i in 0 until 8) {
                    val b = inp.read()
                    if (b == -1) return null
                    v = (v shl 8) or (b.toLong() and 0xFF)
                }
                len = v
            }
            val masked = (b2 and 0x80) != 0
            val mask = if (masked) ByteArray(4).also { readFully(inp, it) } else null
            val data = ByteArray(len.toInt())
            if (len > 0) readFully(inp, data)
            if (mask != null) {
                for (i in data.indices) data[i] = (data[i].toInt() xor mask[i % 4].toInt()).toByte()
            }
            if (op == 0x9 || op == 0xA || op == 0x8) return op to data
            if (op != 0) msgOp = op
            acc.write(data)
            if (fin) return msgOp to acc.toByteArray()
        }
    }

    private fun readFully(inp: InputStream, buf: ByteArray) {
        var off = 0
        while (off < buf.size) {
            val r = inp.read(buf, off, buf.size - off)
            if (r < 0) throw EOFException("unexpected EOF in ws frame")
            off += r
        }
    }
}
