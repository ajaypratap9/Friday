package com.ajay.friday.call

import android.annotation.SuppressLint
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.os.Build
import android.os.IBinder
import android.os.PowerManager
import androidx.core.app.NotificationCompat
import com.ajay.friday.MainActivity
import com.ajay.friday.R
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

/**
 * Coordinates the ongoing voice call across UI exits / screen-off / proximity ear detection
 * via [FridayCallForegroundService].
 */
object CallForegroundCoordinator {
    var activeClient: LiveAudioDuplexClient? = null
    private val _callActive = MutableStateFlow(false)
    val callActive: StateFlow<Boolean> = _callActive.asStateFlow()

    var speakerOn: Boolean = false
        private set
    var videoActive: Boolean = false
        private set

    fun markStarted(context: Context, client: LiveAudioDuplexClient?, speaker: Boolean, video: Boolean) {
        activeClient = client
        speakerOn = speaker
        videoActive = video
        _callActive.value = true
        runCatching {
            val intent = Intent(context, FridayCallForegroundService::class.java).apply {
                action = FridayCallForegroundService.ACTION_START_OR_UPDATE
            }
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                context.startForegroundService(intent)
            } else {
                context.startService(intent)
            }
        }
    }

    fun updateAudioVideoState(context: Context, speaker: Boolean, video: Boolean) {
        speakerOn = speaker
        videoActive = video
        if (!_callActive.value) return
        runCatching {
            val intent = Intent(context, FridayCallForegroundService::class.java).apply {
                action = FridayCallForegroundService.ACTION_UPDATE_PROXIMITY
            }
            context.startService(intent)
        }
    }

    fun stopAll(context: Context) {
        PhoneTelecom.finishActive()
        _callActive.value = false
        runCatching { activeClient?.stop() }
        activeClient = null
        runCatching {
            context.stopService(Intent(context, FridayCallForegroundService::class.java))
        }
    }
}

/**
 * Foreground service keeping FRIDAY's live duplex voice call running in background
 * even when the user closes/minimizes the UI, and enabling Android's ear proximity
 * screen-off wake lock when neither speakerphone nor video preview is active.
 */
class FridayCallForegroundService : Service() {
    companion object {
        const val ACTION_START_OR_UPDATE = "com.ajay.friday.action.CALL_START"
        const val ACTION_UPDATE_PROXIMITY = "com.ajay.friday.action.CALL_PROXIMITY"
        const val ACTION_HANG_UP = "com.ajay.friday.action.CALL_HANG_UP"
        const val EXTRA_OPEN_CALL = "open_call_screen"
        private const val CHANNEL_ID = "friday_ongoing_voice_call"
        private const val NOTIF_ID = 9411
    }

    private var proximityLock: PowerManager.WakeLock? = null

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            ACTION_HANG_UP -> {
                releaseProximityLock()
                CallForegroundCoordinator.stopAll(applicationContext)
                stopForeground(STOP_FOREGROUND_REMOVE)
                stopSelf()
                return START_NOT_STICKY
            }
            ACTION_START_OR_UPDATE -> {
                ensureChannel()
                startForeground(NOTIF_ID, buildNotification())
                syncProximityLock()
            }
            ACTION_UPDATE_PROXIMITY -> {
                syncProximityLock()
            }
        }
        return START_STICKY
    }

    override fun onDestroy() {
        releaseProximityLock()
        super.onDestroy()
    }

    private fun ensureChannel() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            val nm = getSystemService(NotificationManager::class.java) ?: return
            if (nm.getNotificationChannel(CHANNEL_ID) == null) {
                val ch = NotificationChannel(
                    CHANNEL_ID,
                    "FRIDAY Ongoing Call",
                    NotificationManager.IMPORTANCE_LOW,
                ).apply {
                    description = "Keeps live voice calls active when app is in background"
                    setSound(null, null)
                }
                nm.createNotificationChannel(ch)
            }
        }
    }

    private fun buildNotification(): Notification {
        val openIntent = Intent(this, MainActivity::class.java).apply {
            flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_NEW_TASK
            putExtra(EXTRA_OPEN_CALL, true)
        }
        val openPi = PendingIntent.getActivity(
            this,
            101,
            openIntent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
        val hangIntent = Intent(this, FridayCallForegroundService::class.java).apply {
            action = ACTION_HANG_UP
        }
        val hangPi = PendingIntent.getService(
            this,
            102,
            hangIntent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )

        return NotificationCompat.Builder(this, CHANNEL_ID)
            .setSmallIcon(R.mipmap.ic_launcher)
            .setContentTitle("FRIDAY Voice Call")
            .setContentText("Call active • Tap to return or hold near ear")
            .setOngoing(true)
            .setCategory(NotificationCompat.CATEGORY_CALL)
            .setPriority(NotificationCompat.PRIORITY_LOW)
            .setContentIntent(openPi)
            .addAction(android.R.drawable.ic_menu_close_clear_cancel, "Hang Up", hangPi)
            .build()
    }

    @SuppressLint("WakelockTimeout")
    private fun syncProximityLock() {
        val shouldTurnOffNearEar =
            CallForegroundCoordinator.callActive.value &&
                !CallForegroundCoordinator.speakerOn &&
                !CallForegroundCoordinator.videoActive
        if (shouldTurnOffNearEar) {
            acquireProximityLock()
        } else {
            releaseProximityLock()
        }
    }

    @SuppressLint("WakelockTimeout")
    private fun acquireProximityLock() {
        runCatching {
            val pm = getSystemService(Context.POWER_SERVICE) as? PowerManager ?: return
            val existing = proximityLock
            if (existing != null && existing.isHeld) return
            if (!pm.isWakeLockLevelSupported(PowerManager.PROXIMITY_SCREEN_OFF_WAKE_LOCK)) return
            val wl = pm.newWakeLock(PowerManager.PROXIMITY_SCREEN_OFF_WAKE_LOCK, "friday:call_proximity")
            wl.setReferenceCounted(false)
            wl.acquire()
            proximityLock = wl
        }
    }

    private fun releaseProximityLock() {
        runCatching {
            val wl = proximityLock ?: return
            if (wl.isHeld) {
                wl.release(PowerManager.RELEASE_FLAG_WAIT_FOR_NO_PROXIMITY)
            }
            proximityLock = null
        }
    }
}
