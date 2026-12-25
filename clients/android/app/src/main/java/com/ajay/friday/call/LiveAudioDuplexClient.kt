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
) {
    private val running = AtomicBoolean(false)
    private val muted = AtomicBoolean(false)
    private var socket: Socket? = null
    private var outStream: OutputStream? = null
    private val writeLock = Any()
    private val rng = SecureRandom()
    private var audioRecord: AudioRecord? = null
    private var audioTrack: AudioTrack? = null
    private var aec: AcousticEchoCanceler? = null

    fun setMuted(isMuted: Boolean) {
        muted.set(isMuted)
    }

    fun setSpeakerphone(speakerOn: Boolean) {
        val am = context.getSystemService(Context.AUDIO_SERVICE) as? AudioManager ?: return
        am.mode = AudioManager.MODE_IN_COMMUNICATION
        @Suppress("DEPRECATION")
        am.isSpeakerphoneOn = speakerOn
    }

    fun sendTextTurn(text: String) {
        val json = JSONObject().apply {
            put("type", "text")
            put("text", text)
        }.toString()
        Thread {
            runCatching { sendWsFrame(0x1, json.toByteArray(Charsets.UTF_8)) }
        }.start()
    }

    fun sendVideoFrameJpeg(jpegBytes: ByteArray) {
        if (!running.get() || jpegBytes.isEmpty()) return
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
        muted.set(startMuted)
        Thread {
            try {
                runLoop()
            } catch (t: Throwable) {
                if (running.get()) {
                    callbacks.onError(t.message ?: "Live call connection lost")
                }
            } finally {
                stop()
                callbacks.onClosed()
            }
        }.start()
    }

    fun stop() {
        if (!running.getAndSet(false)) {
            releaseMedia()
            return
        }
        runCatching { sendWsFrame(0x8, ByteArray(0)) }
        runCatching { socket?.close() }
        releaseMedia()
    }

    private fun releaseMedia() {
        runCatching {
            val am = context.getSystemService(Context.AUDIO_SERVICE) as? AudioManager
            if (am != null) {
                @Suppress("DEPRECATION")
                am.isSpeakerphoneOn = false
                am.mode = AudioManager.MODE_NORMAL
            }
        }
        runCatching { aec?.release() }
        aec = null
        runCatching { audioRecord?.stop() }
        runCatching { audioRecord?.release() }
        audioRecord = null
        runCatching { audioTrack?.stop() }
        runCatching { audioTrack?.release() }
        audioTrack = null
    }

    @SuppressLint("MissingPermission")
    private fun runLoop() {
        val cidParam = callId.trim().takeIf { it.isNotEmpty() }
            ?.let { "?call_id=${URLEncoder.encode(it, "UTF-8")}" } ?: ""
        val uri = URI(baseUrl.trimEnd('/') + "/v1/live/duplex" + cidParam)
        val isTls = uri.scheme.equals("https", true) || uri.scheme.equals("wss", true)
        val port = if (uri.port > 0) uri.port else if (isTls) 443 else 80
        val rawSocket = Socket().apply {
            tcpNoDelay = true
            connect(InetSocketAddress(uri.host, port), 10_000)
        }
        val conn = if (isTls) {
            val f = sslFactory ?: (SSLSocketFactory.getDefault() as SSLSocketFactory)
            (f.createSocket(rawSocket, uri.host, port, true) as SSLSocket).apply { startHandshake() }
        } else {
            rawSocket
        }
        socket = conn
        conn.soTimeout = 0

        val out = conn.getOutputStream()
        outStream = out
        val inp = BufferedInputStream(conn.getInputStream(), 65536)

        val wsKeyBytes = ByteArray(16).also { rng.nextBytes(it) }
        val wsKey = Base64.encodeToString(wsKeyBytes, Base64.NO_WRAP)
        val req = buildString {
            append("GET ").append(uri.rawPath).append(" HTTP/1.1\r\n")
            append("Host: ").append(uri.host).append(":").append(port).append("\r\n")
            append("Upgrade: websocket\r\n")
            append("Connection: Upgrade\r\n")
            append("Sec-WebSocket-Key: ").append(wsKey).append("\r\n")
            append("Sec-WebSocket-Version: 13\r\n")
            append("Authorization: Bearer ").append(bearerToken).append("\r\n\r\n")
        }
        out.write(req.toByteArray(Charsets.US_ASCII))
        out.flush()

        val statusLine = readHttpLine(inp)
        if (!statusLine.contains("101")) {
            error("WebSocket upgrade failed: $statusLine")
        }
        while (true) {
            val line = readHttpLine(inp)
            if (line.isEmpty()) break
        }

        // Prepare AudioTrack (24kHz PCM 16-bit mono from Gemini Native Audio) with low latency
        setSpeakerphone(false)
        val minPlayBuf = AudioTrack.getMinBufferSize(
            24000,
            AudioFormat.CHANNEL_OUT_MONO,
            AudioFormat.ENCODING_PCM_16BIT,
        ).coerceAtLeast(3840)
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
        track.play()
        audioTrack = track

        // Prepare AudioRecord (16kHz PCM 16-bit mono) streaming 20ms frames for rapid VAD response
        val minRecBuf = AudioRecord.getMinBufferSize(
            16000,
            AudioFormat.CHANNEL_IN_MONO,
            AudioFormat.ENCODING_PCM_16BIT,
        ).coerceAtLeast(1280)
        val rec = AudioRecord(
            MediaRecorder.AudioSource.VOICE_COMMUNICATION,
            16000,
            AudioFormat.CHANNEL_IN_MONO,
            AudioFormat.ENCODING_PCM_16BIT,
            minRecBuf * 2,
        )
        if (rec.state == AudioRecord.STATE_INITIALIZED) {
            if (AcousticEchoCanceler.isAvailable()) {
                aec = runCatching { AcousticEchoCanceler.create(rec.audioSessionId)?.apply { enabled = true } }.getOrNull()
            }
            audioRecord = rec
            rec.startRecording()
            Thread {
                runCatching { android.os.Process.setThreadPriority(android.os.Process.THREAD_PRIORITY_URGENT_AUDIO) }
                val frame = ByteArray(640) // 20ms @ 16kHz mono 16-bit
                var noiseFloor = 220f
                var speaking = false
                var quietFrames = 0
                while (running.get()) {
                    val n = rec.read(frame, 0, frame.size)
                    if (n > 0) {
                        if (!muted.get()) {
                            var energy = 0L
                            var i = 0
                            while (i + 1 < n) {
                                val s = ((frame[i + 1].toInt() shl 8) or (frame[i].toInt() and 0xFF)).toShort().toInt()
                                energy += kotlin.math.abs(s)
                                i += 2
                            }
                            val avgAbs = energy / (n / 2f).coerceAtLeast(1f)
                            val threshold = maxOf(420f, noiseFloor * 2.2f)
                            if (avgAbs > threshold) {
                                speaking = true
                                quietFrames = 0
                            } else {
                                noiseFloor = (noiseFloor * 0.96f) + (avgAbs * 0.04f)
                                if (speaking) {
                                    quietFrames++
                                    // After 340ms (17 * 20ms) real silence following speech, hint instant turn completion
                                    if (quietFrames >= 17) {
                                        speaking = false
                                        quietFrames = 0
                                        runCatching {
                                            sendWsFrame(0x1, """{"type":"audio_stream_end"}""".toByteArray(Charsets.UTF_8))
                                        }
                                    }
                                }
                            }
                            callbacks.onAudioLevel((avgAbs / 10000f).coerceIn(0f, 1f))
                            runCatching { sendWsFrame(0x2, frame.copyOf(n)) }
                        } else {
                            speaking = false
                            quietFrames = 0
                            callbacks.onAudioLevel(0f)
                        }
                    }
                }
            }.start()
        }

        runCatching { android.os.Process.setThreadPriority(android.os.Process.THREAD_PRIORITY_URGENT_AUDIO) }
        // Read loop: incoming PCM audio (0x2) & transcript JSON (0x1)
        while (running.get()) {
            val (op, payload) = readWsMessage(inp) ?: break
            when (op) {
                0x8 -> break
                0x9 -> sendWsFrame(0xA, payload)
                0x2 -> if (payload.isNotEmpty()) {
                    track.write(payload, 0, payload.size)
                }
                0x1 -> handleServerJson(String(payload, Charsets.UTF_8))
            }
        }
    }

    private fun handleServerJson(raw: String) {
        val obj = runCatching { JSONObject(raw) }.getOrNull() ?: return
        when (obj.optString("type")) {
            "ready" -> callbacks.onReady(obj.optString("model", "gemini-live"))
            "user_transcript" -> callbacks.onUserTranscript(obj.optString("text"))
            "ai_transcript" -> callbacks.onAiTranscript(obj.optString("text"))
            "task_started" -> callbacks.onTaskStarted(
                obj.optString("task_id", ""),
                obj.optString("origin_url", ""),
            )
            "turn_complete" -> callbacks.onTurnComplete()
            "interrupted" -> {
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
            val masked = ByteArray(n)
            for (i in 0 until n) masked[i] = (payload[i].toInt() xor mask[i % 4].toInt()).toByte()
            out.write(header)
            out.write(mask)
            if (n > 0) out.write(masked)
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
