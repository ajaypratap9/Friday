package com.ajay.friday.data

import android.Manifest
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Person
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.drawable.Icon
import android.media.AudioAttributes
import android.net.Uri
import android.os.Build
import androidx.core.content.ContextCompat
import com.ajay.friday.R

/**
 * Posts privacy-safe notifications (`VISIBILITY_PRIVATE` by default per PRD section 5 & Phase 11)
 * including `CallStyle` incoming call invitations on API 31+ without leaking incident text on lockscreen.
 */
object NotificationHelper {
    // Reject forged call actions delivered to the exported launcher.
    internal val actionNonce = java.util.UUID.randomUUID().toString()
    const val CHANNEL_ID = "friday_general"
    const val CHANNEL_CALL_INVITES = "friday_priority_calls_sunflower_v2"
    const val TEST_NOTIFICATION_ID = 7001
    const val CALL_NOTIFICATION_ID = 7002

    fun hasNotificationPermission(context: Context): Boolean {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU) {
            return true
        }
        return ContextCompat.checkSelfPermission(
            context,
            Manifest.permission.POST_NOTIFICATIONS,
        ) == PackageManager.PERMISSION_GRANTED
    }

    fun canUseFullScreenIntent(context: Context): Boolean {
        val nm = context.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
        return if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            runCatching { nm.canUseFullScreenIntent() }.getOrDefault(false)
        } else {
            true
        }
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
        if (nm.getNotificationChannel(CHANNEL_CALL_INVITES) == null) {
            val ringtoneUri = Uri.parse("android.resource://${context.packageName}/${R.raw.sunflower_spiderman}")
            val ringAttrs = AudioAttributes.Builder()
                .setUsage(AudioAttributes.USAGE_NOTIFICATION_RINGTONE)
                .setContentType(AudioAttributes.CONTENT_TYPE_MUSIC)
                .build()
            val callChannel = NotificationChannel(
                CHANNEL_CALL_INVITES,
                "FRIDAY Priority Calls (Sunflower)",
                NotificationManager.IMPORTANCE_HIGH,
            ).apply {
                description = "Opaque high-priority call invitations with Spider-Man Sunflower motif ringtone"
                lockscreenVisibility = Notification.VISIBILITY_PRIVATE
                setSound(ringtoneUri, ringAttrs)
                enableVibration(true)
                vibrationPattern = longArrayOf(0L, 280L, 180L, 240L)
            }
            nm.createNotificationChannel(callChannel)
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

    /**
     * Posts a privacy-safe CallStyle priority call notification using opaque invite fields only
     * (`privacySafeTitle` never includes raw incident body or secrets on locked screens).
     */
    fun postIncomingCallInviteNotification(
        context: Context,
        callId: String,
        privacySafeTitle: String = "FRIDAY Priority Call",
        fullScreenPendingIntent: PendingIntent? = null,
        timeoutMs: Long = 35_000L,
    ): Result<Notification> {
        if (!hasNotificationPermission(context)) {
            return Result.failure(SecurityException("POST_NOTIFICATIONS permission denied"))
        }
        val nm = ensureChannel(context)

        val baseIntent = context.packageManager.getLaunchIntentForPackage(context.packageName)
            ?: Intent().setClassName(context.packageName, "com.ajay.friday.MainActivity")
        baseIntent.flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
        baseIntent.action = "com.ajay.friday.CALL.$callId"
        baseIntent.putExtra("friday_call_nonce", actionNonce)
        val answerIntent = Intent(baseIntent).putExtra("friday_call_action", "answer").putExtra("friday_call_id", callId)
        val declineIntent = Intent(baseIntent).putExtra("friday_call_action", "decline").putExtra("friday_call_id", callId)

        val piFlags = PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        val contentPi = PendingIntent.getActivity(context, 7100, baseIntent, piFlags)
        val answerPi = PendingIntent.getActivity(context, 7101, answerIntent, piFlags)
        val declinePi = PendingIntent.getActivity(context, 7102, declineIntent, piFlags)

        val fullScreenPi = fullScreenPendingIntent
            ?: PendingIntent.getActivity(context, 7103, baseIntent, piFlags)

        fun buildCallNotification(useCallStyle: Boolean): Notification {
            val builder = Notification.Builder(context, CHANNEL_CALL_INVITES)
                .setSmallIcon(android.R.drawable.sym_call_incoming)
                .setContentTitle(privacySafeTitle)
                .setContentText("Tap to authenticate & answer")
                .setCategory(Notification.CATEGORY_CALL)
                .setVisibility(Notification.VISIBILITY_PRIVATE)
                .setContentIntent(contentPi)
                .setTimeoutAfter(timeoutMs.coerceAtLeast(1L))
                .setOngoing(useCallStyle)
                .setAutoCancel(true)

            if (useCallStyle && Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                val caller = Person.Builder()
                    .setName("FRIDAY")
                    .setImportant(true)
                    .build()
                builder.style = Notification.CallStyle.forIncomingCall(caller, declinePi, answerPi)
                if (canUseFullScreenIntent(context) && fullScreenPendingIntent != null) {
                    builder.setFullScreenIntent(fullScreenPi, true)
                }
            } else {
                builder.addAction(
                    Notification.Action.Builder(Icon.createWithResource(context, android.R.drawable.ic_menu_call), "Answer", answerPi).build()
                )
                builder.addAction(
                    Notification.Action.Builder(Icon.createWithResource(context, android.R.drawable.ic_menu_close_clear_cancel), "Decline", declinePi).build()
                )
            }
            return builder.build()
        }

        // Prefer CallStyle when foreground/full-screen eligible; fall back to standard call notification on OEM/API 34+ denials.
        val preferCallStyle = Build.VERSION.SDK_INT >= Build.VERSION_CODES.S
        val primary = buildCallNotification(useCallStyle = preferCallStyle)
        val posted = runCatching {
            nm.notify(CALL_NOTIFICATION_ID, primary)
            primary
        }.recoverCatching {
            val fallback = buildCallNotification(useCallStyle = false)
            nm.notify(CALL_NOTIFICATION_ID, fallback)
            fallback
        }
        return posted
    }

    fun cancelCallInviteNotification(context: Context) {
        val nm = context.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
        nm.cancel(CALL_NOTIFICATION_ID)
    }
}
