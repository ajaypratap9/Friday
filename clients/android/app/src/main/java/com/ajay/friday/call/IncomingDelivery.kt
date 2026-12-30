package com.ajay.friday.call

import android.content.Context
import com.ajay.friday.data.AdminSession
import com.ajay.friday.data.NotificationHelper
import com.ajay.friday.data.SessionStore
import com.ajay.friday.push.phoneId
import com.ajay.friday.sync.HttpCoordinatorTransport
import com.ajay.friday.sync.RemoteCallInvite
import kotlinx.coroutines.*

/** One owner for ringing, even when push and both pollers return together. */
object IncomingDelivery {
    private val bg = BackgroundSyncCoordinator
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private var deadline: Job? = null

    @Synchronized
    fun dismiss(context: Context, id: String? = null) {
        val old = bg.activeIncomingInvite.value ?: return
        if (id != null && old.callId != id) return
        deadline?.cancel()
        CallRingtoneController.stopRinging(context)
        NotificationHelper.cancelCallInviteNotification(context)
        bg.clearIfMatches(old.callId)
        PhoneTelecom.finish(old.callId)
    }

    @Synchronized
    fun reconcile(context: Context, session: AdminSession, api: HttpCoordinatorTransport,
                  pending: List<RemoteCallInvite>, requested: String? = null) {
        val app = context.applicationContext
        val current = SessionStore.load(app) ?: return
        if (current.accessToken != session.accessToken || current.coordinatorUrl != session.coordinatorUrl) return
        if (!current.scopes.canProactiveNotify || !current.scopes.canCall || CallForegroundCoordinator.callActive.value) {
            dismiss(app)
            return
        }
        val now = System.currentTimeMillis()
        bg.activeIncomingInvite.value?.let { old ->
            if (old.expiresUtc > now && pending.any { it.callId == old.callId }) return
            dismiss(app, old.callId)
        }
        val invite = pending.firstOrNull {
            (requested == null || requested == it.callId) && !bg.isHandled(it.callId) && it.expiresUtc > now
        } ?: return
        val id = invite.callId
        val remaining = invite.expiresUtc - now
        val posted = NotificationHelper.postIncomingCallInviteNotification(app, id, timeoutMs = remaining)
        bg.publishIncomingInvite(invite)
        if (posted.isSuccess) {
            PhoneTelecom.offer(app, id, api)
            CallRingtoneController.startRinging(app)
        } else {
            bg.setSyncError("Allow call notifications to receive calls in the background")
        }
        deadline?.cancel()
        deadline = scope.launch {
            delay(remaining)
            dismiss(app, id)
        }
        scope.launch {
            // Retry acknowledgement on a transient connection failure, never after dismissal.
            repeat(3) {
                if (bg.activeIncomingInvite.value?.callId != id) return@launch
                if (CallRingtoneController.isPlaying()) {
                    when (runCatching { api.reportRinging(id, session.phoneId(app)) }.getOrNull()) {
                        204 -> return@launch
                        401, 403, 409 -> { dismiss(app, id); return@launch }
                    }
                }
                delay(750)
            }
        }
    }
}
