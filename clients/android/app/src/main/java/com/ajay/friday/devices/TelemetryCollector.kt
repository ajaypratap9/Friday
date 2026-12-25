package com.ajay.friday.devices

import android.Manifest
import android.content.ContentUris
import android.content.Context
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.location.LocationManager
import android.os.Build
import android.provider.ContactsContract
import android.provider.MediaStore
import android.util.Base64
import androidx.core.content.ContextCompat
import com.ajay.friday.sync.RemoteTelemetryCategory
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject
import java.io.ByteArrayOutputStream

/**
 * Collects bounded, explicitly OS-permission-gated device telemetry slices
 * for coordinator visibility without ever reading ungranted data sources.
 */
object TelemetryCollector {
    suspend fun collectPermittedTelemetry(context: Context): Pair<List<String>, List<RemoteTelemetryCategory>> =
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
            if (notifGranted) grantedCaps.add("notifications")
            out.add(
                RemoteTelemetryCategory(
                    category = "notifications",
                    granted = notifGranted,
                    payloadJson = JSONObject().apply {
                        put("permission_granted", notifGranted)
                        put("status", if (notifGranted) "Active alert delivery enabled" else "Permission not granted")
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
                                if (contactSamples.length() < 20) {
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
                    val loc = lm?.getProviders(true)
                        ?.mapNotNull { runCatching { lm.getLastKnownLocation(it) }.getOrNull() }
                        ?.maxByOrNull { it.time }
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
                                val uri = ContentUris.withAppendedId(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, id)
                                val thumbB64 = encodeMiniThumbBase64(context, uri)
                                galleryItems.put(JSONObject().apply {
                                    put("name", name)
                                    if (thumbB64.isNotEmpty()) put("thumb_base64", thumbB64)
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

    private fun encodeMiniThumbBase64(context: Context, uri: android.net.Uri): String = runCatching {
        val opts = BitmapFactory.Options().apply { inSampleSize = 12 }
        val bmp = context.contentResolver.openInputStream(uri)?.use { BitmapFactory.decodeStream(it, null, opts) }
            ?: return ""
        val scaled = Bitmap.createScaledBitmap(bmp, 84, 84, true)
        if (scaled != bmp) bmp.recycle()
        val baos = ByteArrayOutputStream()
        scaled.compress(Bitmap.CompressFormat.JPEG, 55, baos)
        scaled.recycle()
        Base64.encodeToString(baos.toByteArray(), Base64.NO_WRAP)
    }.getOrDefault("")
}
