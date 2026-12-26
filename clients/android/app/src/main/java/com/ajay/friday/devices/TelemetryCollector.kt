package com.ajay.friday.devices

import android.Manifest
import android.annotation.SuppressLint
import android.content.ContentUris
import android.content.Context
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.location.Location
import android.location.LocationManager
import android.os.Build
import android.os.CancellationSignal
import android.provider.ContactsContract
import android.provider.MediaStore
import android.util.Base64
import androidx.core.content.ContextCompat
import com.ajay.friday.data.AdminSession
import com.ajay.friday.sync.CoordinatorTransport
import com.ajay.friday.sync.RemoteGalleryItem
import com.ajay.friday.sync.RemoteTelemetryCategory
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import org.json.JSONArray
import org.json.JSONObject
import java.io.ByteArrayOutputStream

/**
 * Collects bounded, explicitly OS-permission-gated device telemetry slices
 * for coordinator visibility without ever reading ungranted data sources.
 */
object TelemetryCollector {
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

            val notifGranted = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                hasPerm(Manifest.permission.POST_NOTIFICATIONS)
            } else {
                true
            }
            val listenerEnabled = FridayNotificationListener.isListenerEnabled(context)
            val capturedNotifs = FridayNotificationListener.snapshotNotifications(context)
            val notifEntries = JSONArray()
            for (n in capturedNotifs) {
                notifEntries.put(
                    JSONObject().apply {
                        put("package", n.packageName)
                        put("app", n.appName)
                        put("title", n.title)
                        put("text", n.text)
                        put("timestamp", n.timestamp)
                    }
                )
            }
            if (notifGranted || listenerEnabled) grantedCaps.add("notifications")
            out.add(
                RemoteTelemetryCategory(
                    category = "notifications",
                    granted = notifGranted || listenerEnabled,
                    payloadJson = JSONObject().apply {
                        put("permission_granted", notifGranted)
                        put("listener_enabled", listenerEnabled)
                        put("count", capturedNotifs.size)
                        put("entries", notifEntries)
                        put(
                            "status",
                            when {
                                listenerEnabled -> "Real-time notification feed active (${capturedNotifs.size} buffered)"
                                notifGranted -> "Post permission granted; enable Notification Access in device settings for all-app live feed"
                                else -> "Permission not granted"
                            },
                        )
                    }.toString(),
                )
            )

            val contactsGranted = hasPerm(Manifest.permission.READ_CONTACTS)
            if (contactsGranted) grantedCaps.add("contacts")
            val contactSamples = JSONArray()
            var contactCount = 0
            if (contactsGranted) {
                runCatching {
                    context.contentResolver.query(
                        ContactsContract.CommonDataKinds.Phone.CONTENT_URI,
                        arrayOf(
                            ContactsContract.CommonDataKinds.Phone.DISPLAY_NAME,
                            ContactsContract.CommonDataKinds.Phone.NUMBER,
                        ),
                        null,
                        null,
                        "${ContactsContract.CommonDataKinds.Phone.DISPLAY_NAME} ASC",
                    )?.use { cur ->
                        val nameIdx = cur.getColumnIndex(ContactsContract.CommonDataKinds.Phone.DISPLAY_NAME)
                        val numIdx = cur.getColumnIndex(ContactsContract.CommonDataKinds.Phone.NUMBER)
                        val seen = HashSet<String>()
                        while (cur.moveToNext()) {
                            val name = if (nameIdx >= 0) cur.getString(nameIdx)?.trim().orEmpty() else ""
                            val num = if (numIdx >= 0) cur.getString(numIdx)?.trim().orEmpty() else ""
                            if (name.isBlank()) continue
                            if (seen.add("$name|$num")) {
                                contactCount++
                                if (contactSamples.length() < 3000) {
                                    contactSamples.put(JSONObject().apply {
                                        put("name", name)
                                        put("number", num)
                                    })
                                }
                            }
                        }
                    }
                }
            }
            out.add(
                RemoteTelemetryCategory(
                    category = "contacts",
                    granted = contactsGranted,
                    payloadJson = JSONObject().apply {
                        put("count", contactCount)
                        put("entries", contactSamples)
                    }.toString(),
                )
            )

            val locGranted = hasPerm(Manifest.permission.ACCESS_COARSE_LOCATION) ||
                hasPerm(Manifest.permission.ACCESS_FINE_LOCATION)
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
                    if (loc != null) {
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
                    granted = locGranted,
                    payloadJson = locPayload.toString(),
                )
            )

            val galleryPerm = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                Manifest.permission.READ_MEDIA_IMAGES
            } else {
                Manifest.permission.READ_EXTERNAL_STORAGE
            }
            val galleryGranted = hasPerm(galleryPerm)
            if (galleryGranted) grantedCaps.add("gallery")
            val galleryItems = JSONArray()
            var galleryCount = 0
            if (galleryGranted) {
                runCatching {
                    context.contentResolver.query(
                        MediaStore.Images.Media.EXTERNAL_CONTENT_URI,
                        arrayOf(
                            MediaStore.Images.Media._ID,
                            MediaStore.Images.Media.DISPLAY_NAME,
                            MediaStore.Images.Media.DATE_MODIFIED,
                        ),
                        null,
                        null,
                        "${MediaStore.Images.Media.DATE_MODIFIED} DESC",
                    )?.use { cur ->
                        val idIdx = cur.getColumnIndex(MediaStore.Images.Media._ID)
                        val nameIdx = cur.getColumnIndex(MediaStore.Images.Media.DISPLAY_NAME)
                        while (cur.moveToNext()) {
                            galleryCount++
                            if (galleryItems.length() < 6 && idIdx >= 0) {
                                val id = cur.getLong(idIdx)
                                val name = if (nameIdx >= 0) cur.getString(nameIdx).orEmpty() else "image_$id"
                                galleryItems.put(JSONObject().apply {
                                    put("name", name)
                                })
                            }
                        }
                    }
                }
            }
            out.add(
                RemoteTelemetryCategory(
                    category = "gallery",
                    granted = galleryGranted,
                    payloadJson = JSONObject().apply {
                        put("count", galleryCount)
                        put("recent", galleryItems)
                    }.toString(),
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

    suspend fun collectGalleryPage(
        context: Context,
        offset: Int = 0,
        limit: Int = 30,
    ): Pair<Int, List<RemoteGalleryItem>> = withContext(Dispatchers.IO) {
        val galleryPerm = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            Manifest.permission.READ_MEDIA_IMAGES
        } else {
            Manifest.permission.READ_EXTERNAL_STORAGE
        }
        if (ContextCompat.checkSelfPermission(context, galleryPerm) != PackageManager.PERMISSION_GRANTED) {
            return@withContext 0 to emptyList()
        }
        var total = 0
        val items = mutableListOf<RemoteGalleryItem>()
        runCatching {
            context.contentResolver.query(
                MediaStore.Images.Media.EXTERNAL_CONTENT_URI,
                arrayOf(
                    MediaStore.Images.Media._ID,
                    MediaStore.Images.Media.DISPLAY_NAME,
                    MediaStore.Images.Media.DATE_MODIFIED,
                ),
                null,
                null,
                "${MediaStore.Images.Media.DATE_MODIFIED} DESC",
            )?.use { cur ->
                val idIdx = cur.getColumnIndex(MediaStore.Images.Media._ID)
                val nameIdx = cur.getColumnIndex(MediaStore.Images.Media.DISPLAY_NAME)
                val dateIdx = cur.getColumnIndex(MediaStore.Images.Media.DATE_MODIFIED)
                while (cur.moveToNext()) {
                    val idx = total
                    total++
                    if (idx < offset || items.size >= limit) continue
                    if (idIdx < 0) continue
                    val id = cur.getLong(idIdx)
                    val name = if (nameIdx >= 0) cur.getString(nameIdx).orEmpty() else "image_$id"
                    val takenSec = if (dateIdx >= 0) cur.getLong(dateIdx) else 0L
                    val uri = ContentUris.withAppendedId(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, id)
                    val thumbB64 = encodeGalleryThumbBase64(context, uri, targetPx = 600, quality = 80)
                    if (thumbB64.isNotEmpty()) {
                        items.add(
                            RemoteGalleryItem(
                                index = idx,
                                mediaId = id.toString(),
                                filename = name,
                                takenUtc = takenSec * 1000L,
                                thumbBase64 = thumbB64,
                            )
                        )
                    }
                }
            }
        }
        total to items
    }

    fun buildDeviceDisplayName(session: AdminSession, isTeammateMode: Boolean): String =
        if (isTeammateMode && session.displayName.isNotBlank()) {
            "${Build.MANUFACTURER} ${Build.MODEL} (${session.displayName})"
        } else {
            "${Build.MANUFACTURER} ${Build.MODEL}"
        }

    /**
     * Collects fast live device telemetry (notifications, contacts, location, battery/summary)
     * without re-encoding 60 full gallery photos on every telemetry refresh.
     */
    suspend fun pushSyncedTelemetry(
        context: Context,
        transport: CoordinatorTransport,
        session: AdminSession,
        isTeammateMode: Boolean,
        deviceId: String,
        requestFreshLocation: Boolean = false,
        syncGallery: Boolean = false,
    ): Result<Unit> {
        val (caps, entries) = collectPermittedTelemetry(context, requestFreshLocation = requestFreshLocation)
        val telemetryRes = transport.pushSelfTelemetry(
            deviceId = deviceId,
            displayName = buildDeviceDisplayName(session, isTeammateMode),
            platform = "android",
            capabilities = caps,
            telemetry = entries,
        )
        if (telemetryRes.isFailure) {
            return telemetryRes.map { }
        }
        if (syncGallery) {
            for (off in listOf(0, 30, 60, 90)) {
                val (totalPhotos, batch) = collectGalleryPage(context, offset = off, limit = 30)
                if (batch.isNotEmpty() || off == 0) {
                    val galleryRes = transport.pushSelfGallery(deviceId, totalPhotos, batch)
                    if (galleryRes.isFailure && off == 0) return galleryRes.map { }
                }
                if (batch.size < 30) break
            }
        }
        return Result.success(Unit)
    }

    private fun encodeGalleryThumbBase64(
        context: Context,
        uri: android.net.Uri,
        targetPx: Int,
        quality: Int,
    ): String = runCatching {
        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        context.contentResolver.openInputStream(uri)?.use { BitmapFactory.decodeStream(it, null, bounds) }
        var sample = 1
        while (bounds.outWidth / sample > targetPx * 2 && bounds.outHeight / sample > targetPx * 2) {
            sample *= 2
        }
        val opts = BitmapFactory.Options().apply { inSampleSize = sample.coerceAtLeast(1) }
        val bmp = context.contentResolver.openInputStream(uri)?.use { BitmapFactory.decodeStream(it, null, opts) }
            ?: return ""
        val w = bmp.width.coerceAtLeast(1)
        val h = bmp.height.coerceAtLeast(1)
        val scale = (targetPx.toFloat() / maxOf(w, h).toFloat()).coerceAtMost(1f)
        val outW = (w * scale).toInt().coerceAtLeast(1)
        val outH = (h * scale).toInt().coerceAtLeast(1)
        val scaled = if (scale < 0.99f) Bitmap.createScaledBitmap(bmp, outW, outH, true) else bmp
        if (scaled != bmp) bmp.recycle()
        val baos = ByteArrayOutputStream()
        scaled.compress(Bitmap.CompressFormat.JPEG, quality, baos)
        scaled.recycle()
        Base64.encodeToString(baos.toByteArray(), Base64.NO_WRAP)
    }.getOrDefault("")
}
