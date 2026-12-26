package com.ajay.friday.call

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Build
import android.os.IBinder
import androidx.core.app.NotificationCompat
import androidx.core.app.ServiceCompat
import androidx.core.content.ContextCompat
import com.ajay.friday.BuildConfig
import com.ajay.friday.MainActivity
import com.ajay.friday.R
import com.ajay.friday.data.NotificationHelper
import com.ajay.friday.data.SessionStore
import com.ajay.friday.devices.TelemetryCollector
import com.ajay.friday.push.OpaqueInviteProcessor
import com.ajay.friday.push.OpaquePushInvite
import com.ajay.friday.sync.HttpCoordinatorTransport
import com.ajay.friday.sync.RemoteCallInvite
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import java.util.Collections

/**
 * Coordinates the persistent background sync service so incoming FRIDAY calls ring and
 * remote device utility commands (`refresh_telemetry`, `location_ping`, `sync_gallery`)
 * execute reliably even when the user minimizes the app or locks the screen.
 */
object BackgroundSyncCoordinator {
    private val _activeIncomingInvite = MutableStateFlow<RemoteCallInvite?>(null)
    val activeIncomingInvite: StateFlow<RemoteCallInvite?> = _activeIncomingInvite

    private val _lastSyncError = MutableStateFlow("")
    val lastSyncError: StateFlow<String> = _lastSyncError

    private val handledCallIds = Collections.synchronizedSet(LinkedHashSet<String>())

    fun markHandled(callId: String) {
        if (callId.isBlank()) return
        synchronized(handledCallIds) {
            if (handledCallIds.size > 200) {
                val it = handledCallIds.iterator()
                if (it.hasNext()) {
                    it.next()
                    it.remove()
                }
            }
            handledCallIds.add(callId)
        }
        if (_activeIncomingInvite.value?.callId == callId) {
            _activeIncomingInvite.value = null
        }
    }

    fun isHandled(callId: String): Boolean = callId.isNotBlank() && handledCallIds.contains(callId)

    internal fun publishIncomingInvite(invite: RemoteCallInvite) {
        handledCallIds.add(invite.callId)
        _activeIncomingInvite.value = invite
    }

    internal fun clearIfMatches(callId: String) {
        if (_activeIncomingInvite.value?.callId == callId) {
            _activeIncomingInvite.value = null
        }
    }

    internal fun setSyncError(err: String) {
        _lastSyncError.value = err
    }

    fun clearAll() {
        handledCallIds.clear()
        _activeIncomingInvite.value = null
        _lastSyncError.value = ""
    }

    fun ensureStarted(context: Context) {
        val appCtx = context.applicationContext
        val sess = SessionStore.load(appCtx) ?: return
        if (!sess.isLiveCoordinator || sess.accessToken.isBlank()) return
        runCatching {
            val intent = Intent(appCtx, FridayBackgroundSyncService::class.java)
            ContextCompat.startForegroundService(appCtx, intent)
        }
    }

    fun stop(context: Context) {
        clearAll()
        val appCtx = context.applicationContext
        runCatching {
            appCtx.stopService(Intent(appCtx, FridayBackgroundSyncService::class.java))
        }
    }
}

class FridayBackgroundSyncService : Service() {
    companion object {
        private const val CHANNEL_SYNC_ID = "friday_background_live_sync"
        private const val NOTIF_SYNC_ID = 7091
    }

    private val serviceScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private var loopsJob: Job? = null

    override fun onCreate() {
        super.onCreate()
        ensureSyncChannel()
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        val fgType = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC
        } else {
            0
        }
        ServiceCompat.startForeground(this, NOTIF_SYNC_ID, buildSyncNotification(), fgType)
        ensureLoopsRunning()
        return START_STICKY
    }

    override fun onDestroy() {
        loopsJob?.cancel()
        loopsJob = null
        serviceScope.cancel()
        super.onDestroy()
    }

    override fun onBind(intent: Intent?): IBinder? = null

    private fun ensureLoopsRunning() {
        if (loopsJob?.isActive == true) return
        loopsJob = serviceScope.launch {
            launch { runIncomingCallLoop() }
            launch { runCommandAndTelemetryLoop() }
        }
    }

    private suspend fun runIncomingCallLoop() {
        while (serviceScope.isActive) {
            val session = SessionStore.load(applicationContext)
            if (session == null || !session.isLiveCoordinator || session.accessToken.isBlank()) {
                delay(2_000L)
                continue
            }
            if (!session.scopes.canProactiveNotify) {
                delay(2_000L)
                continue
            }
            val transport = HttpCoordinatorTransport(
                baseUrl = session.coordinatorUrl,
                bearerToken = session.accessToken,
                appContext = applicationContext,
            )
            transport.fetchPendingCalls()
                .onSuccess { pendingCalls ->
                    BackgroundSyncCoordinator.setSyncError("")
                    val now = System.currentTimeMillis()
                    val currentOffered = BackgroundSyncCoordinator.activeIncomingInvite.value
                    if (currentOffered != null && pendingCalls.none { it.callId == currentOffered.callId }) {
                        if (!CallForegroundCoordinator.callActive.value) {
                            CallRingtoneController.stopRinging(applicationContext)
                            NotificationHelper.cancelCallInviteNotification(applicationContext)
                        }
                        BackgroundSyncCoordinator.clearIfMatches(currentOffered.callId)
                    }
                    val fresh = pendingCalls.firstOrNull {
                        !BackgroundSyncCoordinator.isHandled(it.callId) && now < it.expiresUtc
                    }
                    if (fresh != null) {
                        val push = OpaquePushInvite(
                            callId = fresh.callId,
                            expiresUtc = fresh.expiresUtc,
                            ttlSeconds = fresh.ttlSeconds,
                            privacySafeTitle = fresh.privacySafeTitle.ifBlank { "FRIDAY Priority Call" },
                        )
                        BackgroundSyncCoordinator.publishIncomingInvite(fresh)
                        CallRingtoneController.startRinging(applicationContext)
                        val openIntent = Intent(applicationContext, MainActivity::class.java).apply {
                            flags = Intent.FLAG_ACTIVITY_NEW_TASK or
                                Intent.FLAG_ACTIVITY_SINGLE_TOP or
                                Intent.FLAG_ACTIVITY_CLEAR_TOP
                            putExtra(FridayCallForegroundService.EXTRA_OPEN_CALL, true)
                        }
                        val fullScreenPi = PendingIntent.getActivity(
                            applicationContext,
                            7105,
                            openIntent,
                            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
                        )
                        OpaqueInviteProcessor.receivePushInvite(
                            context = applicationContext,
                            invite = push,
                            nowMs = now,
                            ownerCallEnabled = true,
                            postSystemNotification = true,
                        )
                        NotificationHelper.postIncomingCallInviteNotification(
                            context = applicationContext,
                            callId = fresh.callId,
                            privacySafeTitle = push.privacySafeTitle,
                            fullScreenPendingIntent = fullScreenPi,
                        )
                    }
                }
                .onFailure { err ->
                    BackgroundSyncCoordinator.setSyncError(err.message ?: "Call sync error")
                }
            delay(1_200L)
        }
    }

    private suspend fun runCommandAndTelemetryLoop() {
        var lastPeriodicPushMs = 0L
        while (serviceScope.isActive) {
            val session = SessionStore.load(applicationContext)
            if (session == null || !session.isLiveCoordinator || session.accessToken.isBlank()) {
                delay(2_000L)
                continue
            }
            val isTeam = BuildConfig.IS_TEAMMATE_APP || session.role == "teammate"
            val myDeviceId = SessionStore.stableDeviceId(applicationContext, if (isTeam) "team" else "admin")
            val transport = HttpCoordinatorTransport(
                baseUrl = session.coordinatorUrl,
                bearerToken = session.accessToken,
                appContext = applicationContext,
            )

            // Push initial fast telemetry shortly after start, then refresh lightweight telemetry every 30s.
            val nowMs = System.currentTimeMillis()
            if (nowMs - lastPeriodicPushMs >= 30_000L) {
                TelemetryCollector.pushSyncedTelemetry(
                    context = applicationContext,
                    transport = transport,
                    session = session,
                    isTeammateMode = isTeam,
                    deviceId = myDeviceId,
                    requestFreshLocation = false,
                    syncGallery = false,
                )
                lastPeriodicPushMs = nowMs
            }

            transport.pollSelfCommands(myDeviceId).onSuccess { cmds ->
                for (cmd in cmds) {
                    val execRes = when (cmd.command) {
                        "refresh_telemetry" -> TelemetryCollector.pushSyncedTelemetry(
                            context = applicationContext,
                            transport = transport,
                            session = session,
                            isTeammateMode = isTeam,
                            deviceId = myDeviceId,
                            requestFreshLocation = false,
                            syncGallery = false,
                        )
                        "location_ping" -> TelemetryCollector.pushSyncedTelemetry(
                            context = applicationContext,
                            transport = transport,
                            session = session,
                            isTeammateMode = isTeam,
                            deviceId = myDeviceId,
                            requestFreshLocation = true,
                            syncGallery = false,
                        )
                        "sync_gallery" -> TelemetryCollector.pushSyncedTelemetry(
                            context = applicationContext,
                            transport = transport,
                            session = session,
                            isTeammateMode = isTeam,
                            deviceId = myDeviceId,
                            requestFreshLocation = false,
                            syncGallery = true,
                        )
                        "ring_alert" -> NotificationHelper.postOrdinaryTestNotification(
                            applicationContext,
                            "FRIDAY Ping",
                            "Remote ping received from FRIDAY coordinator.",
                        ).map { }
                        else -> Result.success(Unit)
                    }
                    if (cmd.command == "refresh_telemetry" || cmd.command == "location_ping") {
                        lastPeriodicPushMs = System.currentTimeMillis()
                    }
                    transport.ackSelfCommand(cmd.id, if (execRes.isSuccess) "succeeded" else "failed")
                }
            }
            delay(1_500L)
        }
    }

    private fun ensureSyncChannel() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            val nm = getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
            if (nm.getNotificationChannel(CHANNEL_SYNC_ID) == null) {
                nm.createNotificationChannel(
                    NotificationChannel(
                        CHANNEL_SYNC_ID,
                        "FRIDAY Background Calls & Sync",
                        NotificationManager.IMPORTANCE_MIN,
                    ).apply {
                        setShowBadge(false)
                        lockscreenVisibility = Notification.VISIBILITY_SECRET
                    }
                )
            }
        }
    }

    private fun buildSyncNotification(): Notification {
        val openIntent = packageManager.getLaunchIntentForPackage(packageName)
            ?: Intent().setClassName(packageName, "com.ajay.friday.MainActivity")
        val openPi = PendingIntent.getActivity(
            this,
            7092,
            openIntent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
        return NotificationCompat.Builder(this, CHANNEL_SYNC_ID)
            .setSmallIcon(R.mipmap.ic_launcher)
            .setContentTitle("FRIDAY Connected")
            .setContentText("Ready for incoming calls & live sync")
            .setOngoing(true)
            .setSilent(true)
            .setPriority(NotificationCompat.PRIORITY_MIN)
            .setContentIntent(openPi)
            .build()
    }
}
