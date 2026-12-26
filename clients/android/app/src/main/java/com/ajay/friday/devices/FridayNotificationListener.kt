package com.ajay.friday.devices

import android.app.Notification
import android.content.ComponentName
import android.content.Context
import android.content.pm.PackageManager
import android.provider.Settings
import android.service.notification.NotificationListenerService
import android.service.notification.StatusBarNotification
import androidx.core.app.NotificationManagerCompat
import java.util.concurrent.CopyOnWriteArrayList

data class CapturedNotification(
    val packageName: String,
    val appName: String,
    val title: String,
    val text: String,
    val timestamp: Long,
)

/**
 * Captures posted notifications in real time when notification access is enabled,
 * keeping a bounded ring buffer for authorized device telemetry sync.
 */
class FridayNotificationListener : NotificationListenerService() {

    override fun onListenerConnected() {
        super.onListenerConnected()
        instance = this
        refreshActiveFromService()
    }

    override fun onListenerDisconnected() {
        if (instance === this) instance = null
        super.onListenerDisconnected()
    }

    override fun onNotificationPosted(sbn: StatusBarNotification?) {
        sbn ?: return
        recordSbn(this, sbn)
    }

    private fun refreshActiveFromService() {
        runCatching {
            activeNotifications?.forEach { sbn -> recordSbn(this, sbn) }
        }
    }

    companion object {
        private const val MAX_BUFFER = 40
        private val buffer = CopyOnWriteArrayList<CapturedNotification>()

        @Volatile
        private var instance: FridayNotificationListener? = null

        fun isListenerEnabled(context: Context): Boolean = runCatching {
            val appCtx = context.applicationContext
            val cn = ComponentName(appCtx, FridayNotificationListener::class.java)
            val nm = appCtx.getSystemService(Context.NOTIFICATION_SERVICE) as? android.app.NotificationManager
            val osGranted = if (android.os.Build.VERSION.SDK_INT >= android.os.Build.VERSION_CODES.O_MR1 && nm != null) {
                runCatching { nm.isNotificationListenerAccessGranted(cn) }.getOrDefault(false)
            } else {
                false
            }
            val compatEnabled = NotificationManagerCompat.getEnabledListenerPackages(appCtx).contains(appCtx.packageName)
            val secureFlat = Settings.Secure.getString(appCtx.contentResolver, "enabled_notification_listeners").orEmpty()
            val settingEnabled = secureFlat.split(':').any { entry ->
                entry.startsWith("${appCtx.packageName}/") || entry == appCtx.packageName
            }
            val enabled = instance != null || osGranted || compatEnabled || settingEnabled
            if (enabled && instance == null) {
                runCatching {
                    requestRebind(cn)
                }
            }
            enabled
        }.getOrDefault(false)

        fun snapshotNotifications(context: Context): List<CapturedNotification> {
            runCatching { instance?.refreshActiveFromService() }
            if (buffer.isEmpty()) {
                // Fallback to app's own active notifications if OS listener is not toggled on yet.
                val nm = context.getSystemService(Context.NOTIFICATION_SERVICE) as? android.app.NotificationManager
                runCatching {
                    nm?.activeNotifications?.forEach { sbn -> recordSbn(context, sbn) }
                }
            }
            return buffer.toList()
        }

        private fun recordSbn(context: Context, sbn: StatusBarNotification) {
            val pkg = sbn.packageName.orEmpty()
            if (pkg == context.packageName && sbn.id == 7091) return
            val extras = sbn.notification?.extras ?: return
            val title = extras.getCharSequence(Notification.EXTRA_TITLE)?.toString()?.trim().orEmpty()
            val body = (extras.getCharSequence(Notification.EXTRA_BIG_TEXT)
                ?: extras.getCharSequence(Notification.EXTRA_TEXT))?.toString()?.trim().orEmpty()
            if (title.isBlank() && body.isBlank()) return
            val appLabel = runCatching {
                val pm = context.packageManager
                val ai = pm.getApplicationInfo(pkg, 0)
                pm.getApplicationLabel(ai).toString()
            }.getOrDefault(pkg.substringAfterLast('.'))
            val item = CapturedNotification(
                packageName = pkg,
                appName = appLabel,
                title = title.take(120),
                text = body.take(220),
                timestamp = sbn.postTime,
            )
            buffer.removeAll { it.packageName == item.packageName && it.title == item.title && it.timestamp == item.timestamp }
            buffer.add(0, item)
            while (buffer.size > MAX_BUFFER) {
                buffer.removeAt(buffer.size - 1)
            }
        }
    }
}
