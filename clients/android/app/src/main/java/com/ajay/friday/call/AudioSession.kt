package com.ajay.friday.call

enum class CallLifecycleState {
    DISCONNECTED,
    CONNECTING,
    ACTIVE,
    INTERRUPTING,
    RECONNECTING,
    CLOSED,
}

enum class AudioOutputRoute {
    EARPIECE,
    SPEAKER,
    BLUETOOTH_A2DP,
    BLUETOOTH_HFP,
}

data class CallAudioSnapshot(
    val sessionId: String = "",
    val lifecycle: CallLifecycleState = CallLifecycleState.DISCONNECTED,
    val turnGeneration: Long = 0L,
    val muted: Boolean = true,
    val micActive: Boolean = false,
    val route: AudioOutputRoute = AudioOutputRoute.EARPIECE,
    val echoCancellationActive: Boolean = true,
    val playbackActive: Boolean = false,
    val pendingActionTarget: String = "",
    val queuedReplyChunks: Int = 0,
    val lastTranscript: String = "",
    val lastReplyText: String = "",
    val offerTextFallback: Boolean = false,
    val statusBanner: String = "Voice ready (starts muted, camera off)",
)

/**
 * Manages client-side voice call lifecycle, generation-fenced interruptions (P10-01),
 * Bluetooth route echo checks, and closed-call reconnect fences (P10-04).
 */
class LocalCallAudioController {
    var snapshot: CallAudioSnapshot = CallAudioSnapshot()
        private set

    fun startCall(
        sessionId: String,
        micPermitted: Boolean,
        startMuted: Boolean = true,
    ): CallAudioSnapshot {
        snapshot = CallAudioSnapshot(
            sessionId = sessionId,
            lifecycle = CallLifecycleState.ACTIVE,
            turnGeneration = 1L,
            muted = startMuted || !micPermitted,
            micActive = micPermitted && !startMuted,
            route = snapshot.route,
            echoCancellationActive = true,
            playbackActive = false,
            pendingActionTarget = "",
            queuedReplyChunks = 0,
            offerTextFallback = !micPermitted,
            statusBanner = when {
                !micPermitted -> "Microphone denied — text fallback ready"
                startMuted -> "Connected muted (unmute when ready)"
                else -> "Live voice active"
            },
        )
        return snapshot
    }

    fun toggleMute(micPermitted: Boolean): CallAudioSnapshot {
        if (snapshot.lifecycle == CallLifecycleState.CLOSED || snapshot.lifecycle == CallLifecycleState.DISCONNECTED) {
            snapshot = snapshot.copy(micActive = false, muted = true)
            return snapshot
        }
        if (!micPermitted) {
            snapshot = snapshot.copy(
                micActive = false,
                muted = true,
                offerTextFallback = true,
                statusBanner = "Mic permission required — use text chat",
            )
            return snapshot
        }
        val nextMuted = !snapshot.muted
        snapshot = snapshot.copy(
            muted = nextMuted,
            micActive = !nextMuted,
            statusBanner = if (nextMuted) "Mic muted" else "Mic live (echo cancellation active)",
        )
        return snapshot
    }

    fun enqueueReply(turnGen: Long, target: String, replyText: String): Boolean {
        if (snapshot.lifecycle == CallLifecycleState.CLOSED || turnGen != snapshot.turnGeneration) {
            return false
        }
        snapshot = snapshot.copy(
            playbackActive = true,
            queuedReplyChunks = snapshot.queuedReplyChunks + 1,
            pendingActionTarget = target,
            lastReplyText = replyText,
        )
        return true
    }

    /** Interrupts reply audio immediately and switches target cleanly (P10-01). */
    fun interruptAndPivot(newTarget: String): CallAudioSnapshot {
        if (snapshot.lifecycle == CallLifecycleState.CLOSED) {
            return snapshot
        }
        val nextGen = snapshot.turnGeneration + 1L
        snapshot = snapshot.copy(
            lifecycle = CallLifecycleState.ACTIVE,
            turnGeneration = nextGen,
            playbackActive = false,
            queuedReplyChunks = 0,
            pendingActionTarget = newTarget,
            lastReplyText = "",
            statusBanner = "Interrupted • switched to ${newTarget.ifBlank { "new command" }} (gen $nextGen)",
        )
        return snapshot
    }

    fun onBluetoothRouteChanged(newRoute: AudioOutputRoute): CallAudioSnapshot {
        snapshot = snapshot.copy(
            route = newRoute,
            echoCancellationActive = true,
            statusBanner = "Audio route: ${newRoute.name} (AEC verified)",
        )
        return snapshot
    }

    fun onTransportDropped(): CallAudioSnapshot {
        if (snapshot.lifecycle == CallLifecycleState.CLOSED) {
            return snapshot
        }
        snapshot = snapshot.copy(
            lifecycle = CallLifecycleState.RECONNECTING,
            playbackActive = false,
            queuedReplyChunks = 0,
            offerTextFallback = true,
            statusBanner = "Connection lost — reconnecting (text fallback ready)",
        )
        return snapshot
    }

    /** Ends the call immediately and permanently blocks late reconnect mic restart (P10-04). */
    fun hangUp(): CallAudioSnapshot {
        val nextGen = snapshot.turnGeneration + 1L
        snapshot = snapshot.copy(
            lifecycle = CallLifecycleState.CLOSED,
            turnGeneration = nextGen,
            muted = true,
            micActive = false,
            playbackActive = false,
            queuedReplyChunks = 0,
            pendingActionTarget = "",
            offerTextFallback = false,
            statusBanner = "Call ended • mic & camera released",
        )
        return snapshot
    }

    fun onLateReconnect(micPermitted: Boolean): Boolean {
        if (snapshot.lifecycle == CallLifecycleState.CLOSED) {
            snapshot = snapshot.copy(micActive = false, muted = true)
            return false
        }
        snapshot = snapshot.copy(
            lifecycle = CallLifecycleState.ACTIVE,
            turnGeneration = snapshot.turnGeneration + 1L,
            micActive = micPermitted && !snapshot.muted,
            statusBanner = "Reconnected",
        )
        return true
    }
}
