package com.ajay.friday.push

import android.content.Context
import com.ajay.friday.call.BackgroundSyncCoordinator
import com.ajay.friday.call.IncomingDelivery
import com.ajay.friday.data.AdminSession
import com.ajay.friday.data.SessionStore
import com.ajay.friday.sync.HttpCoordinatorTransport
import com.google.firebase.FirebaseApp
import com.google.firebase.messaging.FirebaseMessaging
import com.google.firebase.messaging.FirebaseMessagingService
import com.google.firebase.messaging.RemoteMessage
import kotlinx.coroutines.*

private fun AdminSession.transport(context: Context) =
    HttpCoordinatorTransport(baseUrl = coordinatorUrl, bearerToken = accessToken, appContext = context.applicationContext)

class FridayMessagingService : FirebaseMessagingService() {
    companion object {
        private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)

        fun refresh(context: Context) {
            val app = context.applicationContext
            if (FirebaseApp.getApps(app).isEmpty()) return
            FirebaseMessaging.getInstance().token.addOnSuccessListener { token ->
                scope.launch { sync(app, token) }
            }.addOnFailureListener { BackgroundSyncCoordinator.setSyncError("Push unavailable. Using polling") }
        }

        private suspend fun sync(context: Context, token: String) {
            val session = SessionStore.load(context) ?: return
            if (!session.isLiveCoordinator || session.accessToken.isBlank()) return
            val allowed = session.scopes.canProactiveNotify && session.scopes.canCall
            val ok = runCatching {
                session.transport(context).registerPhone(session.phoneId(context), token.takeIf { allowed })
            }.getOrDefault(false)
            if (!ok) BackgroundSyncCoordinator.setSyncError("Could not register for incoming calls")
        }

        fun unregister(context: Context, session: AdminSession) {
            if (!session.isLiveCoordinator) return
            val app = context.applicationContext
            val id = session.phoneId(app)
            scope.launch { runCatching { session.transport(app).registerPhone(id, null) } }
        }
    }

    override fun onNewToken(token: String) {
        runBlocking { sync(applicationContext, token) }
    }

    override fun onMessageReceived(message: RemoteMessage) {
        val id = message.data["call_id"] ?: return
        val session = SessionStore.load(this) ?: return
        if (!session.isLiveCoordinator || session.accessToken.isBlank() ||
            !session.scopes.canProactiveNotify || !session.scopes.canCall) return
        // Treat push as a wake-up only. The coordinator checks account, expiry and sibling claims.
        val api = session.transport(this)
        runBlocking {
            val pending = api.fetchPendingCalls().getOrNull() ?: return@runBlocking
            if (pending.any { it.callId == id }) {
                IncomingDelivery.reconcile(applicationContext, session, api, pending, id)
            }
        }
    }
}
