package com.ajay.friday.call

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.telecom.DisconnectCause
import androidx.core.telecom.CallAttributesCompat
import androidx.core.telecom.CallsManager
import com.ajay.friday.MainActivity
import com.ajay.friday.data.NotificationHelper
import com.ajay.friday.sync.HttpCoordinatorTransport
import kotlinx.coroutines.*

object PhoneTelecom {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private var manager: CallsManager? = null
    private class Line(val id: String) {
        val claimed = CompletableDeferred<Boolean>()
        val closed = CompletableDeferred<Unit>()
        @Volatile var remoteAnswer = false
        @Volatile var active = false
    }
    @Volatile private var line: Line? = null

    @Synchronized
    fun register(context: Context): Boolean {
        if (manager != null) return true
        manager = runCatching {
            CallsManager(context.applicationContext).apply {
                registerAppWithTelecom(CallsManager.CAPABILITY_BASELINE)
            }
        }.getOrNull()
        return manager != null
    }

    fun answered(id: String) {
        line?.takeIf { it.id == id }?.let {
            it.active = true
            it.claimed.complete(true)
        }
    }

    fun finishActive() {
        line?.takeIf { it.active }?.let { finish(it.id) }
    }

    @Synchronized
    fun finish(id: String) {
        val old = line?.takeIf { it.id == id } ?: return
        line = null
        old.claimed.complete(false)
        old.closed.complete(Unit)
    }

    @Synchronized
    fun offer(app: Context, id: String, api: HttpCoordinatorTransport) {
        if (!register(app) || line != null) return
        val telecom = manager ?: return
        val call = Line(id)
        line = call
        scope.launch {
            try {
                val attrs = CallAttributesCompat(
                    displayName = "FRIDAY",
                    address = Uri.parse("sip:friday@desk.invalid"),
                    direction = CallAttributesCompat.DIRECTION_INCOMING,
                    callType = CallAttributesCompat.CALL_TYPE_AUDIO_CALL,
                    callCapabilities = 0,
                )
                telecom.addCall(attrs, {
                    // A headset answer must win the same authenticated server claim as the UI.
                    check(line === call)
                    call.remoteAnswer = true
                    app.startActivity(Intent(app, MainActivity::class.java).apply {
                        flags = Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
                        putExtra("friday_call_nonce", NotificationHelper.actionNonce)
                        putExtra("friday_call_id", id)
                        putExtra("friday_call_action", "answer")
                    })
                    check(withTimeout(4500L) { call.claimed.await() })
                }, {
                    if (line === call) {
                        finish(id)
                        if (call.active) {
                            CallForegroundCoordinator.stopAll(app)
                            api.endCallInvite(id, "telecom_disconnect")
                        } else {
                            IncomingDelivery.dismiss(app, id)
                            BackgroundSyncCoordinator.markHandled(id)
                            api.declineCallInvite(id, "telecom_decline")
                        }
                    }
                }, {}, { error("Hold unavailable") }) {
                    launch {
                        if (call.claimed.await()) {
                            if (!call.remoteAnswer) answer(CallAttributesCompat.CALL_TYPE_AUDIO_CALL)
                            call.closed.await()
                        }
                        disconnect(DisconnectCause(if (call.active) DisconnectCause.LOCAL else DisconnectCause.REJECTED))
                    }
                }
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                BackgroundSyncCoordinator.setSyncError("Telecom unavailable. Use the FRIDAY notification")
            } finally {
                finish(id)
            }
        }
    }
}
