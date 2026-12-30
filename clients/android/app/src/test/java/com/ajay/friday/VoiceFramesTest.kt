package com.ajay.friday.call

import java.net.URI
import org.junit.Assert.*
import org.junit.Test

class VoiceFramesTest {
    private fun VoiceFrames.push(i: Int, peak: Int = 600) =
        offer(byteArrayOf(i.toByte(), 0), 2, peak)

    @Test(timeout = 3000)
    fun catchesFirstWordDuringSetupAndKeepsOrder() {
        val frames = VoiceFrames()
        repeat(100) { frames.push(it, 0) }
        assertEquals(10, frames.size())
        for (i in 100..139) frames.push(i)
        frames.connected()
        frames.connected()
        frames.push(140)
        for (i in 90..140) assertEquals(i.toByte(), frames.take().pcm.first())
        assertEquals(0, frames.size())
    }

    @Test(timeout = 3000)
    fun muteAndHangupInvalidateEvenFramesWaitingForTheSocket() {
        val frames = VoiceFrames()
        frames.push(1)
        frames.mute(true)
        frames.push(2)
        frames.connected()
        assertEquals(0, frames.size())
        frames.mute(false)
        frames.push(3)
        val old = frames.take()
        frames.push(4)
        frames.mute(true)
        frames.mute(false)
        assertFalse(frames.valid(old))
        assertEquals(0, frames.size())
        frames.push(5)
        val last = frames.take()
        frames.close()
        frames.push(6)
        assertFalse(frames.valid(last))
        assertEquals(0, frames.size())
    }

    @Test(timeout = 3000)
    fun slowSetupAndStalledNetworkHaveBoundedQueues() {
        val frames = VoiceFrames()
        repeat(250) { frames.push(it) }
        assertEquals(VoiceFrames.START_LIMIT, frames.size())
        assertEquals(100, frames.dropped.get())
        frames.connected()
        repeat(150) { assertEquals((100 + it).toByte(), frames.take().pcm.first()) }
        repeat(1000) { frames.push(it, 0) }
        assertEquals(VoiceFrames.LIVE_LIMIT, frames.size())
        assertEquals(992.toByte(), frames.take().pcm.first())
    }

    @Test(timeout = 3000)
    fun reusingRecorderMemoryCannotChangeQueuedSpeech() {
        val frames = VoiceFrames()
        val buffer = ByteArray(640) { 22 }
        frames.offer(buffer, 320, 3000)
        buffer.fill(0)
        frames.connected()
        assertArrayEquals(ByteArray(320) { 22 }, frames.take().pcm)
    }

    @Test
    fun realInviteKeepsItsEncodedQuery() {
        assertEquals("/v1/live/duplex?call_id=CAL-23%2F4",
            socketTarget(URI("https://friday.invalid/v1/live/duplex?call_id=CAL-23%2F4")))
        assertEquals("/v1/live/duplex", socketTarget(URI("https://friday.invalid/v1/live/duplex")))
    }
}
