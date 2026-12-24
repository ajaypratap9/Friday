package com.ajay.friday.devices

import android.Manifest
import android.content.Context
import android.content.pm.PackageManager
import android.os.Build
import androidx.core.content.ContextCompat

data class CapabilityEntry(
    val key: String,
    val label: String,
    val minSdk: Int,
    val requiredPermission: String?,
    val requiredFeature: String?,
    val foregroundOnly: Boolean,
    val supportedOnOs: Boolean,
    val granted: Boolean,
    val observedState: String,
)

sealed class ExecutionGateResult {
    data class Permitted(val entry: CapabilityEntry, val manifestRevision: Long) : ExecutionGateResult()
    data class Denied(val code: String, val explanation: String, val openSettingsHint: Boolean) : ExecutionGateResult()
}

/**
 * Tracks local runtime grants, OS feature support, and foreground constraints cleanly;
 * rechecks live permissions on resume and before executing any utility action (R03, R14).
 */
class CapabilityRegistry {
    var manifestRevision: Long = 1L
        private set

    var entries: List<CapabilityEntry> = emptyList()
        private set

    fun recheckAll(
        context: Context,
        notificationListenerEnabled: Boolean = false,
        permissionsOverride: Map<String, Boolean>? = null,
    ): List<CapabilityEntry> {
        val sdk = Build.VERSION.SDK_INT
        val pm = context.packageManager

        fun hasPerm(perm: String): Boolean {
            permissionsOverride?.get(perm)?.let { return it }
            return ContextCompat.checkSelfPermission(context, perm) == PackageManager.PERMISSION_GRANTED
        }

        fun hasFeat(feat: String?): Boolean {
            if (feat == null) return true
            return runCatching { pm.hasSystemFeature(feat) }.getOrDefault(false)
        }

        val micGranted = hasPerm(Manifest.permission.RECORD_AUDIO)
        val camGranted = hasPerm(Manifest.permission.CAMERA)
        val notifGranted = if (sdk >= Build.VERSION_CODES.TIRAMISU) {
            hasPerm(Manifest.permission.POST_NOTIFICATIONS)
        } else {
            true
        }
        val contactsGranted = hasPerm(Manifest.permission.READ_CONTACTS)
        val btGranted = if (sdk >= Build.VERSION_CODES.S) {
            hasPerm(Manifest.permission.BLUETOOTH_CONNECT)
        } else {
            true
        }
        val locGranted = hasPerm(Manifest.permission.ACCESS_COARSE_LOCATION)

        entries = listOf(
            CapabilityEntry(
                key = "mic",
                label = "Microphone",
                minSdk = 26,
                requiredPermission = Manifest.permission.RECORD_AUDIO,
                requiredFeature = PackageManager.FEATURE_MICROPHONE,
                foregroundOnly = true,
                supportedOnOs = true,
                granted = micGranted,
                observedState = if (micGranted) "granted" else "revoked",
            ),
            CapabilityEntry(
                key = "camera",
                label = "Camera",
                minSdk = 26,
                requiredPermission = Manifest.permission.CAMERA,
                requiredFeature = PackageManager.FEATURE_CAMERA_ANY,
                foregroundOnly = true,
                supportedOnOs = hasFeat(PackageManager.FEATURE_CAMERA_ANY),
                granted = camGranted,
                observedState = if (camGranted) "granted" else "denied",
            ),
            CapabilityEntry(
                key = "notifications",
                label = "Notifications",
                minSdk = 26,
                requiredPermission = Manifest.permission.POST_NOTIFICATIONS,
                requiredFeature = null,
                foregroundOnly = false,
                supportedOnOs = true,
                granted = notifGranted,
                observedState = if (notifGranted) "granted" else "denied",
            ),
            CapabilityEntry(
                key = "contacts",
                label = "Contacts Picker",
                minSdk = 26,
                requiredPermission = Manifest.permission.READ_CONTACTS,
                requiredFeature = null,
                foregroundOnly = false,
                supportedOnOs = true,
                granted = contactsGranted,
                observedState = if (contactsGranted) "granted" else "picker_only",
            ),
            CapabilityEntry(
                key = "bluetooth_audio",
                label = "Bluetooth Audio",
                minSdk = 26,
                requiredPermission = if (sdk >= Build.VERSION_CODES.S) Manifest.permission.BLUETOOTH_CONNECT else null,
                requiredFeature = PackageManager.FEATURE_BLUETOOTH,
                foregroundOnly = false,
                supportedOnOs = true,
                granted = btGranted,
                observedState = if (btGranted) "granted" else "denied",
            ),
            CapabilityEntry(
                key = "wifi_panel",
                label = "Wi-Fi System Panel",
                minSdk = 26,
                requiredPermission = Manifest.permission.ACCESS_WIFI_STATE,
                requiredFeature = PackageManager.FEATURE_WIFI,
                foregroundOnly = true,
                supportedOnOs = sdk >= Build.VERSION_CODES.Q,
                granted = true,
                observedState = if (sdk >= Build.VERSION_CODES.Q) "system_panel" else "legacy_direct",
            ),
            CapabilityEntry(
                key = "hotspot",
                label = "Hotspot & Tethering",
                minSdk = 26,
                requiredPermission = Manifest.permission.ACCESS_COARSE_LOCATION,
                requiredFeature = PackageManager.FEATURE_WIFI,
                foregroundOnly = true,
                supportedOnOs = true,
                granted = locGranted,
                observedState = if (locGranted) "local_or_tether" else "restricted",
            ),
            CapabilityEntry(
                key = "notification_listener",
                label = "Notification Filter",
                minSdk = 26,
                requiredPermission = null,
                requiredFeature = null,
                foregroundOnly = false,
                supportedOnOs = true,
                granted = notificationListenerEnabled,
                observedState = if (notificationListenerEnabled) "enabled_filtered" else "disabled",
            ),
        )
        return entries
    }

    /** Returns coarse non-sensitive strings suitable for VPS sync via PUT /v1/devices/self/capabilities. */
    fun coarseCapabilitiesForVps(): List<String> = entries.map { "${it.key}:${it.observedState}" }

    fun bumpRevision(): Long {
        manifestRevision += 1L
        return manifestRevision
    }

    /**
     * Enforces local permission recheck + expiry + foreground safety immediately before executing
     * a remote or local utility request so stale cached grants are rejected cleanly (Reproducible drill).
     */
    fun checkBeforeExecute(
        featureKey: String,
        isForegroundVisible: Boolean,
        requestExpiresUtc: Long,
        nowMs: Long,
    ): ExecutionGateResult {
        if (nowMs >= requestExpiresUtc) {
            return ExecutionGateResult.Denied(
                code = "REQUEST_EXPIRED",
                explanation = "Stale remote request expired before execution.",
                openSettingsHint = false,
            )
        }
        val entry = entries.firstOrNull { it.key == featureKey }
            ?: return ExecutionGateResult.Denied(
                code = "UNSUPPORTED_FEATURE",
                explanation = "Unknown utility feature: $featureKey",
                openSettingsHint = false,
            )
        if (!entry.supportedOnOs) {
            return ExecutionGateResult.Denied(
                code = "OS_UNSUPPORTED",
                explanation = "${entry.label} is not supported on this hardware/OS.",
                openSettingsHint = false,
            )
        }
        if (entry.foregroundOnly && !isForegroundVisible) {
            return ExecutionGateResult.Denied(
                code = "FOREGROUND_REQUIRED",
                explanation = "${entry.label} requires active foreground app visibility; no background capture allowed.",
                openSettingsHint = false,
            )
        }
        if (!entry.granted) {
            return ExecutionGateResult.Denied(
                code = "PERMISSION_REVOKED_LOCALLY",
                explanation = "${entry.label} permission was revoked on this phone; grant in Settings or use manual alternative.",
                openSettingsHint = true,
            )
        }
        return ExecutionGateResult.Permitted(entry, manifestRevision)
    }
}
