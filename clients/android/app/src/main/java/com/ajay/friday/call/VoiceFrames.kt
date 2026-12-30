package com.ajay.friday.call

import java.net.URI
import java.util.ArrayDeque
import java.util.concurrent.ArrayBlockingQueue
import java.util.concurrent.atomic.AtomicInteger

/** Mono PCM16 at 16 kHz. The recorder never waits on a socket or on playback. */
internal class VoiceFrames {
    data class Frame(val pcm: ByteArray, val epoch: Int)

    companion object {
        const val FRAME_BYTES = 640 // 20 ms
        const val START_LIMIT = 150 // at most 3 s / 96 kB of local audio
        const val LIVE_LIMIT = 8 // cap transient upload backlog at 160 ms
        private const val PRE_ROLL = 10
    }

    private val pending = ArrayDeque<Frame>()
    private val live = ArrayBlockingQueue<Frame>(START_LIMIT)
    private var ready = false
    private var speech = false
    private var closed = false
    private var muted = false
    @Volatile private var epoch = 0
    val dropped = AtomicInteger()

    @Synchronized
    fun mute(value: Boolean) {
        if (value == muted) return
        muted = value
        epoch++
        pending.clear()
        live.clear()
        speech = false
    }

    @Synchronized
    fun close() {
        closed = true
        epoch++
        pending.clear()
        live.clear()
    }

    @Synchronized
    fun offer(bytes: ByteArray, length: Int, peak: Int) {
        if (muted || closed || length < 2) return
        val frame = Frame(bytes.copyOf(length), epoch)
        if (ready) {
            if (live.size >= LIVE_LIMIT && !drainingStartup && live.poll() != null) dropped.incrementAndGet()
            if (!live.offer(frame)) {
                live.poll()
                dropped.incrementAndGet()
                live.offer(frame)
            }
            return
        }
        // Only trim leading silence during connection. Quiet live speech always goes through.
        speech = speech || peak >= 360
        val capacity = if (speech) START_LIMIT else PRE_ROLL
        if (pending.size >= capacity) {
            pending.removeFirst()
            if (speech) dropped.incrementAndGet()
        }
        pending.addLast(frame)
    }

    @Volatile private var drainingStartup = false

    @Synchronized
    fun connected() {
        if (ready || closed) return
        drainingStartup = pending.isNotEmpty()
        live.addAll(pending)
        pending.clear()
        ready = true
    }

    fun take(): Frame {
        val frame = live.take()
        if (live.size < LIVE_LIMIT) drainingStartup = false
        return frame
    }

    fun valid(frame: Frame) = frame.epoch == epoch

    @Synchronized fun size() = live.size + pending.size
}

internal fun socketTarget(uri: URI): String =
    uri.rawPath + (uri.rawQuery?.let { "?$it" } ?: "")
