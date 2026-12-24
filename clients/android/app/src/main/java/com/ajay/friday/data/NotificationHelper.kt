package com.ajay.friday.data

import android.Manifest
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.content.Context
import android.content.pm.PackageManager
import android.os.Build
import androidx.core.content.ContextCompat

/**
 * Posts privacy-safe ordinary notifications (`VISIBILITY_PRIVATE` by default per PRD section 5)
 * and explicitly reports permission denials without silent failures.
 */
object NotificationHelper {
    const val CHANNEL_ID = "friday_general"
    const val TEST_NOTIFICATION_ID = 7001

    fun hasNotificationPermission(context: Context): Boolean {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU) {
            return true
        }
        return ContextCompat.checkSelfPermission(
            context,
            Manifest.permission.POST_NOTIFICATIONS,
        ) == PackageManager.PERMISSION_GRANTED
    }

    fun ensureChannel(context: Context): NotificationManager {
        val nm = context.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
        if (nm.getNotificationChannel(CHANNEL_ID) == null) {
            val channel = NotificationChannel(
                CHANNEL_ID,
                "FRIDAY Updates",
                NotificationManager.IMPORTANCE_DEFAULT,
            ).apply {
                description = "Ordinary status and task completion notices"
                lockscreenVisibility = Notification.VISIBILITY_PRIVATE
            }
            nm.createNotificationChannel(channel)
        }
        return nm
    }

    fun postOrdinaryTestNotification(context: Context, title: String, body: String): Result<Int> {
        if (!hasNotificationPermission(context)) {
            return Result.failure(SecurityException("POST_NOTIFICATIONS permission denied"))
        }
        val nm = ensureChannel(context)
        val notification = Notification.Builder(context, CHANNEL_ID)
            .setSmallIcon(android.R.drawable.ic_dialog_info)
            .setContentTitle(title)
            .setContentText(body)
            .setVisibility(Notification.VISIBILITY_PRIVATE)
            .setAutoCancel(true)
            .build()
        nm.notify(TEST_NOTIFICATION_ID, notification)
        return Result.success(TEST_NOTIFICATION_ID)
    }
}
