package com.ajay.friday.push

import android.content.Context
import com.ajay.friday.data.NotificationHelper

/**
 * Opaque high-priority push invite payload matching FCM TTL semantics: carries only an
 * expiring call identifier — never raw incident text, memory, or credentials.
 */
data class OpaquePushInvite(
    val callId: String,
    val expiresUtc: Long,
    val ttlSeconds: Int = 35,
    val privacySafeTitle: String = "FRIDAY Priority Call",
    val priority: String = "high",
)

data class MissedIncidentInboxItem(
    val callId: String,
    val incidentSummary: String,
    val verifiedFacts: String,
    val nextAction: String,
    val recordedUtc: Long,
)

data class InviteDeliveryOutcome(
    val ringingPosted: Boolean,
    val expiredRejected: Boolean,
    val phantomRingPrevented: Boolean,
    val usedHeadsUpOrInboxFallback: Boolean,
    val inboxFallbackCard: MissedIncidentInboxItem? = null,
    val errorNotice: String = "",
)

/**
 * Handles opaque incoming push invitations (P11-04 delayed-push expiry guard,
 * privacy-safe lockscreen notification, and full-screen eligibility fallback).
 */
object OpaqueInviteProcessor {
    fun receivePushInvite(
        context: Context,
        invite: OpaquePushInvite,
        nowMs: Long,
        ownerCallEnabled: Boolean,
        postSystemNotification: Boolean = true,
    ): InviteDeliveryOutcome {
        // P11-04: Never produce phantom ringing on delayed push received at or past server expiry.
        if (invite.callId.isBlank() || nowMs >= invite.expiresUtc) {
            NotificationHelper.cancelCallInviteNotification(context)
            return InviteDeliveryOutcome(
                ringingPosted = false,
                expiredRejected = true,
                phantomRingPrevented = true,
                usedHeadsUpOrInboxFallback = true,
                inboxFallbackCard = MissedIncidentInboxItem(
                    callId = invite.callId.ifBlank { "EXPIRED" },
                    incidentSummary = "Missed priority call invitation (delayed past TTL)",
                    verifiedFacts = "Push arrived after 35s server deadline; phantom ring suppressed.",
                    nextAction = "Open Alerts or Chat to inspect authenticated incident card.",
                    recordedUtc = nowMs,
                ),
            )
        }

        if (!ownerCallEnabled) {
            return InviteDeliveryOutcome(
                ringingPosted = false,
                expiredRejected = false,
                phantomRingPrevented = true,
                usedHeadsUpOrInboxFallback = true,
                inboxFallbackCard = MissedIncidentInboxItem(
                    callId = invite.callId,
                    incidentSummary = "Call invitation recorded in Inbox (call ringing disabled)",
                    verifiedFacts = "Owner call notifications disabled on this device.",
                    nextAction = "Enable Priority Calls in Call settings to receive ring invites.",
                    recordedUtc = nowMs,
                ),
            )
        }

        if (!postSystemNotification) {
            return InviteDeliveryOutcome(
                ringingPosted = true,
                expiredRejected = false,
                phantomRingPrevented = false,
                usedHeadsUpOrInboxFallback = false,
            )
        }

        val fullScreenCapable = NotificationHelper.canUseFullScreenIntent(context)
        val res = NotificationHelper.postIncomingCallInviteNotification(
            context = context,
            callId = invite.callId,
            privacySafeTitle = invite.privacySafeTitle,
        )
        return res.fold(
            onSuccess = {
                InviteDeliveryOutcome(
                    ringingPosted = true,
                    expiredRejected = false,
                    phantomRingPrevented = false,
                    usedHeadsUpOrInboxFallback = !fullScreenCapable,
                )
            },
            onFailure = { err ->
                InviteDeliveryOutcome(
                    ringingPosted = false,
                    expiredRejected = false,
                    phantomRingPrevented = true,
                    usedHeadsUpOrInboxFallback = true,
                    inboxFallbackCard = MissedIncidentInboxItem(
                        callId = invite.callId,
                        incidentSummary = "Notification permission denied — saved to Incident Inbox",
                        verifiedFacts = err.message ?: "POST_NOTIFICATIONS denied",
                        nextAction = "Grant notifications permission or answer directly from Call tab.",
                        recordedUtc = nowMs,
                    ),
                    errorNotice = err.message ?: "Notification blocked",
                )
            },
        )
    }
}
