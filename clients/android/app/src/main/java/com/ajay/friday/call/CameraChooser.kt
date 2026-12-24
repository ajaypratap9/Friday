package com.ajay.friday.call

enum class CameraFeedMode {
    OFF,
    FRONT,
    REAR,
    DUAL_COMPOSITE,
    SCREEN_APPROVED,
}

data class CameraHardwareCaps(
    val hasFront: Boolean = true,
    val hasRear: Boolean = true,
    val supportsConcurrentDual: Boolean = false,
    val cameraPermitted: Boolean = false,
    val screenApproved: Boolean = false,
)

data class CameraSelectionState(
    val activeMode: CameraFeedMode = CameraFeedMode.OFF,
    val sampledFps: Int = 0,
    val flipControlOffered: Boolean = true,
    val permissionDenied: Boolean = false,
    val dualFallbackUsed: Boolean = false,
    val statusLabel: String = "Camera off (privacy default)",
)

/**
 * Resolves camera/screen feed requests with video off by default, graceful handling when
 * camera permission is denied (P10-02), and safe single-camera Flip fallback when dual
 * simultaneous capture is unsupported (P10-03). Duplex samples at 1 FPS.
 */
object CameraChooser {
    fun select(requested: CameraFeedMode, caps: CameraHardwareCaps): CameraSelectionState {
        if (requested == CameraFeedMode.OFF) {
            return CameraSelectionState(
                activeMode = CameraFeedMode.OFF,
                sampledFps = 0,
                flipControlOffered = caps.hasFront && caps.hasRear,
                statusLabel = "Camera off (privacy default)",
            )
        }
        if (requested == CameraFeedMode.SCREEN_APPROVED) {
            return if (caps.screenApproved) {
                CameraSelectionState(
                    activeMode = CameraFeedMode.SCREEN_APPROVED,
                    sampledFps = 1,
                    flipControlOffered = false,
                    statusLabel = "Approved screen share (1 FPS duplex sampling)",
                )
            } else {
                CameraSelectionState(
                    activeMode = CameraFeedMode.OFF,
                    sampledFps = 0,
                    flipControlOffered = caps.hasFront && caps.hasRear,
                    statusLabel = "Screen capture not approved — camera off",
                )
            }
        }
        if (!caps.cameraPermitted) {
            return CameraSelectionState(
                activeMode = CameraFeedMode.OFF,
                sampledFps = 0,
                flipControlOffered = false,
                permissionDenied = true,
                statusLabel = "Camera denied — voice audio active with camera off",
            )
        }
        if (requested == CameraFeedMode.DUAL_COMPOSITE && !caps.supportsConcurrentDual) {
            val single = if (caps.hasFront) CameraFeedMode.FRONT else CameraFeedMode.REAR
            return CameraSelectionState(
                activeMode = single,
                sampledFps = 1,
                flipControlOffered = caps.hasFront && caps.hasRear,
                dualFallbackUsed = true,
                statusLabel = "Dual camera unavailable — ${single.name.lowercase()} cam + Flip active (1 FPS)",
            )
        }
        if (requested == CameraFeedMode.REAR && !caps.hasRear) {
            val fallback = if (caps.hasFront) CameraFeedMode.FRONT else CameraFeedMode.OFF
            return CameraSelectionState(
                activeMode = fallback,
                sampledFps = if (fallback == CameraFeedMode.OFF) 0 else 1,
                flipControlOffered = false,
                statusLabel = "Rear camera unavailable",
            )
        }
        return CameraSelectionState(
            activeMode = requested,
            sampledFps = 1,
            flipControlOffered = caps.hasFront && caps.hasRear,
            statusLabel = "${requested.name.lowercase().replaceFirstChar { it.uppercase() }} camera active (1 FPS duplex)",
        )
    }

    fun flip(current: CameraFeedMode, caps: CameraHardwareCaps): CameraSelectionState {
        val next = if (current == CameraFeedMode.REAR) CameraFeedMode.FRONT else CameraFeedMode.REAR
        return select(next, caps)
    }
}
