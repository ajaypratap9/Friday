package com.ajay.friday.devices

import android.content.Intent
import android.os.Build
import android.provider.Settings

sealed class MicAnswerCheckResult {
    data class Ready(val note: String) : MicAnswerCheckResult()
    data class Limited(val code: String, val explanation: String, val offerTextFallback: Boolean = true) : MicAnswerCheckResult()
}

data class AudioConnectOutcome(
    val directConnected: Boolean,
    val openSystemPicker: Boolean,
    val unsupportedProfile: Boolean,
    val settingsAction: String,
    val explanation: String,
)

data class WifiPanelOutcome(
    val requiresSystemPanel: Boolean,
    val settingsAction: String,
    val warnManagementDrop: Boolean,
    val explanation: String,
)

data class HotspotStatusOutcome(
    val status: String, // "local_only", "internet_tethering", "disabled", "unverified"
    val hasInternetSharing: Boolean,
    val offerSettingsAction: String?,
    val explanation: String,
)

/**
 * Implements Android 10–16 honest utility & hardware state checks without silent radio spoofing:
 * P12-01 (revoked mic limitation), P12-03 (unsupported BT profile -> system picker),
 * and P12-04 (local-only hotspot vs Internet tethering).
 */
object NetworkActions {
    /** P12-01: Never captures silently in background; explains limitation when mic is revoked. */
    fun checkMicBeforeAnswer(micGranted: Boolean, isForegroundVisible: Boolean): MicAnswerCheckResult {
        if (!isForegroundVisible) {
            return MicAnswerCheckResult.Limited(
                code = "FOREGROUND_REQUIRED",
                explanation = "Open the app in foreground to answer with voice; no background capture started.",
            )
        }
        if (!micGranted) {
            return MicAnswerCheckResult.Limited(
                code = "MIC_PERMISSION_REVOKED",
                explanation = "Microphone permission is revoked. Voice capture blocked; use Text Chat or grant mic access in Settings.",
            )
        }
        return MicAnswerCheckResult.Ready("Microphone ready for visible active call.")
    }

    /** P12-03: Verifies permission & profile support; falls back to system picker when direct API unsupported. */
    fun requestBluetoothAudioConnect(
        deviceName: String,
        bluetoothConnectGranted: Boolean,
        supportsDirectProfileApi: Boolean,
        isActuallyConnectedAfterProbe: Boolean = false,
        sdkInt: Int = Build.VERSION.SDK_INT,
    ): AudioConnectOutcome {
        if (sdkInt >= Build.VERSION_CODES.S && !bluetoothConnectGranted) {
            return AudioConnectOutcome(
                directConnected = false,
                openSystemPicker = true,
                unsupportedProfile = false,
                settingsAction = Settings.ACTION_BLUETOOTH_SETTINGS,
                explanation = "Nearby Bluetooth permission required on Android 12+; opening Bluetooth Settings.",
            )
        }
        if (!supportsDirectProfileApi) {
            return AudioConnectOutcome(
                directConnected = false,
                openSystemPicker = true,
                unsupportedProfile = true,
                settingsAction = Settings.ACTION_BLUETOOTH_SETTINGS,
                explanation = "Direct profile control unavailable for \"$deviceName\" — choose device in system Bluetooth picker.",
            )
        }
        return AudioConnectOutcome(
            directConnected = isActuallyConnectedAfterProbe,
            openSystemPicker = !isActuallyConnectedAfterProbe,
            unsupportedProfile = false,
            settingsAction = Settings.ACTION_BLUETOOTH_SETTINGS,
            explanation = if (isActuallyConnectedAfterProbe) {
                "Verified audio connected to $deviceName."
            } else {
                "Could not confirm connection to $deviceName; open Bluetooth Settings to verify."
            },
        )
    }

    /** Android 10+ bars silent Wi-Fi toggling; warns before dropping active management path. */
    fun requestWifiSettingsPanel(
        isActiveManagementRoute: Boolean,
        sdkInt: Int = Build.VERSION.SDK_INT,
    ): WifiPanelOutcome {
        val action = if (sdkInt >= Build.VERSION_CODES.Q) {
            Settings.Panel.ACTION_INTERNET_CONNECTIVITY
        } else {
            Settings.ACTION_WIFI_SETTINGS
        }
        return WifiPanelOutcome(
            requiresSystemPanel = sdkInt >= Build.VERSION_CODES.Q,
            settingsAction = action,
            warnManagementDrop = isActiveManagementRoute,
            explanation = if (isActiveManagementRoute) {
                "Warning: toggling Wi-Fi off may disconnect your active coordinator link."
            } else {
                "Use the Android system panel to change Wi-Fi state."
            },
        )
    }

    /** P12-04: Never reports Internet connectivity on local-only hotspot or undisclosed OS state. */
    fun evaluateHotspotState(
        localOnlyHotspotActive: Boolean,
        internetTetherActive: Boolean?,
        carrierProvisioned: Boolean,
        sdkInt: Int = Build.VERSION.SDK_INT,
    ): HotspotStatusOutcome {
        if (localOnlyHotspotActive) {
            return HotspotStatusOutcome(
                status = "local_only",
                hasInternetSharing = false,
                offerSettingsAction = Settings.ACTION_WIRELESS_SETTINGS,
                explanation = "Local-only hotspot is active for direct peer links (no Internet sharing).",
            )
        }
        if (internetTetherActive == true && carrierProvisioned) {
            return HotspotStatusOutcome(
                status = "internet_tethering",
                hasInternetSharing = true,
                offerSettingsAction = null,
                explanation = "Carrier-provisioned Internet hotspot active.",
            )
        }
        if (internetTetherActive == null || !carrierProvisioned) {
            return HotspotStatusOutcome(
                status = "unverified",
                hasInternetSharing = false,
                offerSettingsAction = Settings.ACTION_WIRELESS_SETTINGS,
                explanation = if (sdkInt >= Build.VERSION_CODES.Q) {
                    "Internet tethering state unverified on Android $sdkInt; open System Hotspot & Tethering settings."
                } else {
                    "Hotspot provisioning unverified; open System Settings."
                },
            )
        }
        return HotspotStatusOutcome(
            status = "disabled",
            hasInternetSharing = false,
            offerSettingsAction = Settings.ACTION_WIRELESS_SETTINGS,
            explanation = "Hotspot is off; open Tethering settings to enable manually.",
        )
    }

    fun buildSettingsIntent(action: String): Intent =
        Intent(action).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
}
