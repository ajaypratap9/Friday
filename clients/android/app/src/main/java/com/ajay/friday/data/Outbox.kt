package com.ajay.friday.data

import com.ajay.friday.sync.CoordinatorTransport
import java.util.UUID

/** Injectable clock for deterministic Android tests and decision expiry checks. */
interface Clock {
    fun nowMs(): Long
}

object SystemClock : Clock {
    override fun nowMs(): Long = System.currentTimeMillis()
}

class FakeClock(private var currentMs: Long) : Clock {
    override fun nowMs(): Long = currentMs
    fun advanceMs(deltaMs: Long) {
        currentMs += deltaMs
    }
}

/**
 * Persists user drafts and client IDs locally in Room BEFORE network send.
 * Guarantees offline drafts survive restarts and retries use the same clientId (P07-01).
 */
class OutboxRepository(
    private val db: FridayDatabase,
    private val clock: Clock = SystemClock,
) {
    suspend fun enqueueMessage(
        threadId: String,
        targetDevice: String,
        body: String,
        clientId: String = UUID.randomUUID().toString(),
        attachmentRef: String? = null,
        transcriptEnabled: Boolean = false,
    ): OutboxMessageEntity {
        val now = clock.nowMs()
        val entry = OutboxMessageEntity(
            clientId = clientId,
            threadId = threadId,
            targetDevice = targetDevice,
            body = body.trim(),
            attachmentRef = attachmentRef,
            transcriptEnabled = transcriptEnabled,
            stage = DeliveryStage.QUEUED_LOCAL.name,
            createdUtc = now,
            updatedUtc = now,
        )
        db.outboxDao().insertIfAbsent(entry)
        return entry
    }

    /**
     * Flushes locally queued items to the coordinator using their durable clientId.
     * Marks accepted items SERVER_ACCEPTED (never conflated with task completion).
     */
    suspend fun flushPending(transport: CoordinatorTransport): FlushSummary {
        val pending = db.outboxDao().getPendingToSend()
        var accepted = 0
        var failed = 0
        for (item in pending) {
            val result = transport.postMessage(
                threadId = item.threadId,
                clientId = item.clientId,
                body = item.body,
                artifactId = item.attachmentRef,
                targetDevice = item.targetDevice,
            )
            result.fold(
                onSuccess = { remote ->
                    val now = clock.nowMs()
                    db.outboxDao().markAccepted(
                        clientId = item.clientId,
                        stage = DeliveryStage.SERVER_ACCEPTED.name,
                        serverMsgId = remote.messageId,
                        seq = remote.seq,
                        updatedUtc = now,
                    )
                    db.messageDao().upsertAll(
                        listOf(
                            MessageEntity(
                                messageId = remote.messageId,
                                threadId = remote.threadId,
                                clientId = remote.clientId,
                                senderDevice = remote.senderDevice,
                                body = remote.body,
                                artifactId = remote.artifactId,
                                seq = remote.seq,
                                version = remote.version,
                                createdUtc = remote.createdUtc,
                                deletedUtc = remote.deletedUtc,
                                deliveryStage = DeliveryStage.SERVER_ACCEPTED.name,
                            )
                        )
                    )
                    accepted++
                },
                onFailure = { err ->
                    val msg = err.message ?: "offline"
                    val isPermanentClientErr = msg.contains("HTTP 400") || msg.contains("HTTP 401") || msg.contains("HTTP 403")
                    if (isPermanentClientErr || item.attempts >= 5) {
                        db.outboxDao().markFailed(
                            clientId = item.clientId,
                            error = msg,
                            updatedUtc = clock.nowMs(),
                        )
                    } else {
                        db.outboxDao().recordAttemptFailure(
                            clientId = item.clientId,
                            error = msg,
                            updatedUtc = clock.nowMs(),
                        )
                    }
                    failed++
                },
            )
        }
        return FlushSummary(acceptedCount = accepted, pendingRemaining = failed)
    }

    suspend fun clearStalePending() {
        db.outboxDao().clearPendingAndFailed()
    }
}

data class FlushSummary(
    val acceptedCount: Int,
    val pendingRemaining: Int,
)
