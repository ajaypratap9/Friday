package com.ajay.friday.devices

import android.Manifest
import android.annotation.SuppressLint
import android.content.Context
import android.content.pm.PackageManager
import android.location.Location
import android.location.LocationManager
import android.os.Build
import android.os.CancellationSignal
import androidx.core.content.ContextCompat
import com.ajay.friday.data.AdminSession
import com.ajay.friday.sync.CoordinatorTransport
import com.ajay.friday.sync.RemoteTelemetryCategory
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withTimeoutOrNull
import org.json.JSONObject

/**
 * Collects bounded, explicitly OS-permission-gated device telemetry slices
 * for coordinator visibility without ever reading ungranted data sources.
 */
object TelemetryCollector {
    // Process-local lease. An OS permission alone never enables sharing.
    @Volatile var shareUntil = 0L
        private set
    private val updates = kotlinx.coroutines.sync.Mutex()

    fun setSharing(enabled: Boolean) {
        shareUntil = if (enabled) System.currentTimeMillis() + 900_000L else 0L
    }

    @SuppressLint("MissingPermission")
    suspend fun collectPermittedTelemetry(
        context: Context,
        requestFreshLocation: Boolean = false,
    ): Pair<List<String>, List<RemoteTelemetryCategory>> =
        withContext(Dispatchers.IO) {
            val grantedCaps = mutableListOf<String>()
            val out = mutableListOf<RemoteTelemetryCategory>()

            fun hasPerm(p: String): Boolean =
                ContextCompat.checkSelfPermission(context, p) == PackageManager.PERMISSION_GRANTED

            val lease = shareUntil
            val locGranted = lease > System.currentTimeMillis() &&
                (hasPerm(Manifest.permission.ACCESS_COARSE_LOCATION) || hasPerm(Manifest.permission.ACCESS_FINE_LOCATION))
            if (locGranted) grantedCaps.add("location")
            val locPayload = JSONObject()
            if (locGranted) {
                runCatching {
                    val lm = context.getSystemService(Context.LOCATION_SERVICE) as? LocationManager
                    var loc: Location? = null
                    if (requestFreshLocation && Build.VERSION.SDK_INT >= Build.VERSION_CODES.R && lm != null) {
                        val provider = when {
                            lm.isProviderEnabled(LocationManager.FUSED_PROVIDER) -> LocationManager.FUSED_PROVIDER
                            lm.isProviderEnabled(LocationManager.GPS_PROVIDER) -> LocationManager.GPS_PROVIDER
                            lm.isProviderEnabled(LocationManager.NETWORK_PROVIDER) -> LocationManager.NETWORK_PROVIDER
                            else -> null
                        }
                        if (provider != null) {
                            val deferred = CompletableDeferred<Location?>()
                            val cancelSig = CancellationSignal()
                            lm.getCurrentLocation(provider, cancelSig, context.mainExecutor) { fresh ->
                                if (!deferred.isCompleted) deferred.complete(fresh)
                            }
                            loc = withTimeoutOrNull(2_300L) { deferred.await() }
                            if (loc == null) cancelSig.cancel()
                        }
                    }
                    if (loc == null) {
                        loc = lm?.getProviders(true)
                            ?.mapNotNull { runCatching { lm.getLastKnownLocation(it) }.getOrNull() }
                            ?.maxByOrNull { it.time }
                    }
                    if (loc != null && loc.hasAccuracy() && loc.time >= lease - 900_000L &&
                        System.currentTimeMillis() - loc.time in 0L..59_999L && shareUntil == lease) {
                        locPayload.put("expires_utc", lease)
                        locPayload.put("lat", loc.latitude)
                        locPayload.put("lon", loc.longitude)
                        locPayload.put("provider", loc.provider ?: "fused")
                        locPayload.put("accuracy_m", loc.accuracy.toDouble())
                        locPayload.put("timestamp", loc.time)
                    } else {
                        locPayload.put("status", "Permission granted, waiting for GPS fix")
                    }
                }
            } else {
                locPayload.put("status", "Permission not granted")
            }
            out.add(
                RemoteTelemetryCategory(
                    category = "location",
                    granted = locGranted && locPayload.has("lat"),
                    payloadJson = locPayload.toString(),
                )
            )

            if (hasPerm(Manifest.permission.RECORD_AUDIO)) grantedCaps.add("mic")
            if (hasPerm(Manifest.permission.CAMERA)) grantedCaps.add("camera")
            out.add(
                RemoteTelemetryCategory(
                    category = "summary",
                    granted = true,
                    payloadJson = JSONObject().apply {
                        put("manufacturer", Build.MANUFACTURER)
                        put("model", Build.MODEL)
                        put("sdk", Build.VERSION.SDK_INT)
                        put("permissions_count", grantedCaps.size)
                    }.toString(),
                )
            )

            grantedCaps to out
        }

    fun buildDeviceDisplayName(session: AdminSession, isTeammateMode: Boolean): String =
        if (isTeammateMode && session.displayName.isNotBlank()) {
            "${Build.MANUFACTURER} ${Build.MODEL} (${session.displayName})"
        } else {
            "${Build.MANUFACTURER} ${Build.MODEL}"
        }

    suspend fun pushSyncedTelemetry(
        context: Context,
        transport: CoordinatorTransport,
        session: AdminSession,
        isTeammateMode: Boolean,
        deviceId: String,
        requestFreshLocation: Boolean = false,
    ): Result<Unit> = updates.withLock {
        val (caps, entries) = collectPermittedTelemetry(context, requestFreshLocation = requestFreshLocation)
        val telemetryRes = transport.pushSelfTelemetry(
            deviceId = deviceId,
            displayName = buildDeviceDisplayName(session, isTeammateMode),
            platform = "android",
            capabilities = caps,
            telemetry = entries,
        )
        telemetryRes.map { }
    }
}
