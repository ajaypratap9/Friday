package com.ajay.friday.sync

import com.ajay.friday.data.Clock
import com.ajay.friday.data.DecisionCardEntity
import com.ajay.friday.data.FridayDatabase
import com.ajay.friday.data.SystemClock

sealed class DecisionOutcome {
    data class Approved(val decisionId: String) : DecisionOutcome()
    data class RejectedStaleOrExpired(val explanation: String) : DecisionOutcome()
}

/**
 * Enforces single-use decision card expiry and digest/revision binding (P07-03).
 * Stale approvals produce zero remote effects and update the local explanation.
 */
class DecisionGuard(
    private val db: FridayDatabase,
    private val transport: CoordinatorTransport,
    private val clock: Clock = SystemClock,
) {
    suspend fun submitDecision(
        decisionId: String,
        presentedDigest: String,
        presentedRevision: String,
        approve: Boolean,
    ): DecisionOutcome {
        val card = db.decisionDao().findById(decisionId)
            ?: return DecisionOutcome.RejectedStaleOrExpired("Decision card not found; refresh tasks.")

        if (card.consumed) {
            val msg = "Decision already acted upon; cannot replay."
            db.decisionDao().updateStatus(card.decisionId, true, msg)
            return DecisionOutcome.RejectedStaleOrExpired(msg)
        }

        val now = clock.nowMs()
        if (now > card.expiresUtc) {
            val msg = "Decision expired before approval; no remote action executed. Request a fresh card."
            db.decisionDao().updateStatus(card.decisionId, false, msg)
            return DecisionOutcome.RejectedStaleOrExpired(msg)
        }

        if (presentedDigest != card.actionDigest || presentedRevision != card.boundRevision) {
            val msg = "Proposal changed since card generation; review the updated decision card."
            db.decisionDao().updateStatus(card.decisionId, false, msg)
            return DecisionOutcome.RejectedStaleOrExpired(msg)
        }

        val result = transport.submitDecisionApproval(
            decisionId = card.decisionId,
            actionDigest = card.actionDigest,
            boundRevision = card.boundRevision,
            approved = approve,
        )
        return result.fold(
            onSuccess = {
                val label = if (approve) "Approved once (bound to ${card.boundRevision})" else "Denied by owner"
                db.decisionDao().updateStatus(card.decisionId, true, label)
                DecisionOutcome.Approved(card.decisionId)
            },
            onFailure = { err ->
                val msg = "Approval blocked (${err.message ?: "stale or offline"}); no change executed."
                db.decisionDao().updateStatus(card.decisionId, false, msg)
                DecisionOutcome.RejectedStaleOrExpired(msg)
            },
        )
    }

    /** Creates a brand-new decision card when a proposal changes rather than mutating an old card silently. */
    suspend fun publishUpdatedProposal(newCard: DecisionCardEntity) {
        db.decisionDao().upsert(newCard)
    }
}
