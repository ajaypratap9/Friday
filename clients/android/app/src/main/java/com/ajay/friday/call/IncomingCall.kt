package com.ajay.friday.call

import android.content.ComponentName
import android.content.Context
import android.telecom.PhoneAccount
import android.telecom.PhoneAccountHandle
import android.telecom.TelecomManager
import com.ajay.friday.push.MissedIncidentInboxItem
import com.ajay.friday.push.OpaquePushInvite

enum class TelecomCallState {
    IDLE,
    OFFERED_RINGING,
    CLAIMED_ACTIVE,
    CONFLICT_DISMISSED,
    EXPIRED_MISSED,
    ENDED,
}

data class IncomingCallSnapshot(
    val telecomRegistered: Boolean = false,
    val telecomState: TelecomCallState = TelecomCallState.IDLE,
    val activeInvite: OpaquePushInvite? = null,
    val claimedByDevice: String = "",
    val mediaTicket: String = "",
    val videoConsentedSeparately: Boolean = false,
    val audioFocusHeld: Boolean = false,
    val chatFeedItems: List<String> = emptyList(),
    val missedInbox: List<MissedIncidentInboxItem> = emptyList(),
    val statusNote: String = "Priority call protection ready",
)

/**
 * Coordinates Android self-managed Telecom registration, opaque call invitation ringing,
 * single-winner claim state, separate video consent, audio focus cleanup, and missed cards.
 */
class IncomingCallCoordinator {
    var snapshot: IncomingCallSnapshot = IncomingCallSnapshot()
        private set

    fun registerTelecomAccount(context: Context): Boolean {
        val registered = runCatching {
            val tm = context.getSystemService(Context.TELECOM_SERVICE) as? TelecomManager ?: return@runCatching false
            val handle = PhoneAccountHandle(
                ComponentName(context.packageName, "com.ajay.friday.call.FridayTelecomService"),
                "friday-voip",
            )
            val acct = PhoneAccount.builder(handle, "FRIDAY Calls")
                .setCapabilities(PhoneAccount.CAPABILITY_SELF_MANAGED)
                .build()
            tm.registerPhoneAccount(acct)
            true
        }.getOrDefault(false)
        snapshot = snapshot.copy(telecomRegistered = registered)
        return registered
    }

    /** P11-01: Low events add one chat item without triggering Telecom ringing or notifications. */
    fun recordLowEventChatNotice(summary: String): IncomingCallSnapshot {
        val item = "[BUILD/STATUS] $summary"
        if (snapshot.chatFeedItems.contains(item)) return snapshot
        snapshot = snapshot.copy(
            chatFeedItems = listOf(item) + snapshot.chatFeedItems,
            statusNote = "Low event delivered quietly to Chat",
        )
        return snapshot
    }

    fun onIncomingInviteOffered(invite: OpaquePushInvite, nowMs: Long): IncomingCallSnapshot {
        if (nowMs >= invite.expiresUtc) {
            val missed = MissedIncidentInboxItem(
                callId = invite.callId,
                incidentSummary = "Expired incoming call invite (${invite.callId})",
                verifiedFacts = "Arrived past server expiry; ringing suppressed (P11-04).",
                nextAction = "Inspect incident facts in Inbox.",
                recordedUtc = nowMs,
            )
            snapshot = snapshot.copy(
                telecomState = TelecomCallState.EXPIRED_MISSED,
                activeInvite = null,
                audioFocusHeld = false,
                missedInbox = listOf(missed) + snapshot.missedInbox,
                statusNote = "Delayed call invite rejected (0 phantom rings)",
            )
            return snapshot
        }
        snapshot = snapshot.copy(
            telecomState = TelecomCallState.OFFERED_RINGING,
            activeInvite = invite,
            videoConsentedSeparately = false,
            statusNote = "Incoming FRIDAY Priority Call (tap Answer or Decline)",
        )
        return snapshot
    }

    /** Clears an unpicked ringing offer once its adjusted local expiry elapses. */
    fun expireOfferedInviteIfElapsed(nowMs: Long): IncomingCallSnapshot {
        val inv = snapshot.activeInvite ?: return snapshot
        if (snapshot.telecomState != TelecomCallState.OFFERED_RINGING || nowMs < inv.expiresUtc) {
            return snapshot
        }
        val missed = MissedIncidentInboxItem(
            callId = inv.callId,
            incidentSummary = "Missed incoming call (${inv.callId})",
            verifiedFacts = "Call invitation timed out before pickup.",
            nextAction = "Call FRIDAY back or check Chat.",
            recordedUtc = nowMs,
        )
        snapshot = snapshot.copy(
            telecomState = TelecomCallState.EXPIRED_MISSED,
            activeInvite = null,
            audioFocusHeld = false,
            missedInbox = listOf(missed) + snapshot.missedInbox,
            statusNote = "Incoming call timed out",
        )
        return snapshot
    }

    fun onAnswerAccepted(claimedBy: String, mediaTicket: String): IncomingCallSnapshot {
        snapshot = snapshot.copy(
            telecomState = TelecomCallState.CLAIMED_ACTIVE,
            claimedByDevice = claimedBy,
            mediaTicket = mediaTicket,
            audioFocusHeld = true,
            videoConsentedSeparately = false, // Ask separately before enabling video
            statusNote = "Call claimed by $claimedBy (voice active; video requires separate confirmation)",
        )
        return snapshot
    }

    /** P11-03: Another device claimed the call first -> dismiss ringing & release audio focus cleanly. */
    fun onAnswerLostToSiblingDevice(reason: String = "Claimed by another device"): IncomingCallSnapshot {
        snapshot = snapshot.copy(
            telecomState = TelecomCallState.CONFLICT_DISMISSED,
            activeInvite = null,
            mediaTicket = "",
            audioFocusHeld = false,
            videoConsentedSeparately = false,
            statusNote = "$reason — ringing dismissed on this device",
        )
        return snapshot
    }

    fun onDeclinedOrMissed(reason: String, facts: String, nextAction: String, nowMs: Long): IncomingCallSnapshot {
        val cid = snapshot.activeInvite?.callId ?: "CALL"
        val card = MissedIncidentInboxItem(
            callId = cid,
            incidentSummary = "Missed Incident Call ($reason)",
            verifiedFacts = facts,
            nextAction = nextAction,
            recordedUtc = nowMs,
        )
        snapshot = snapshot.copy(
            telecomState = TelecomCallState.EXPIRED_MISSED,
            activeInvite = null,
            mediaTicket = "",
            audioFocusHeld = false,
            videoConsentedSeparately = false,
            missedInbox = listOf(card) + snapshot.missedInbox,
            chatFeedItems = listOf("[MISSED INCIDENT CARD] $facts • Next: $nextAction") + snapshot.chatFeedItems,
            statusNote = "Missed incident card posted to Chat",
        )
        return snapshot
    }

    fun grantSeparateVideoConsent(): IncomingCallSnapshot {
        if (snapshot.telecomState != TelecomCallState.CLAIMED_ACTIVE) return snapshot
        snapshot = snapshot.copy(
            videoConsentedSeparately = true,
            statusNote = "Video explicitly enabled for active call",
        )
        return snapshot
    }

    fun disconnectAndFinalize(): IncomingCallSnapshot {
        snapshot = snapshot.copy(
            telecomState = TelecomCallState.ENDED,
            activeInvite = null,
            mediaTicket = "",
            audioFocusHeld = false,
            videoConsentedSeparately = false,
            statusNote = "Telecom state closed & audio focus released",
        )
        return snapshot
    }
}
