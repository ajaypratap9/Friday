package com.ajay.friday.sync

import androidx.room.withTransaction
import com.ajay.friday.data.Clock
import com.ajay.friday.data.DeliveryStage
import com.ajay.friday.data.FridayDatabase
import com.ajay.friday.data.MessageEntity
import com.ajay.friday.data.SyncCursorEntity
import com.ajay.friday.data.SystemClock

data class SyncOutcome(
    val usedSnapshot: Boolean,
    val newCursor: Long,
    val appliedEvents: Int,
    val conflictNotes: List<String>,
)

/**
 * Fetches ordered deltas after the local Room cursor, recovers expired cursors via snapshot,
 * applies rows + cursor in one atomic Room transaction, and ensures deletions survive resync (P07-02).
 */
class EventSync(
    private val db: FridayDatabase,
    private val transport: CoordinatorTransport,
    private val clock: Clock = SystemClock,
) {
    suspend fun syncOnce(): Result<SyncOutcome> {
        val currentCursor = db.syncCursorDao().get()?.lastSeq ?: 0L
        val deltaRes = transport.fetchEvents(currentCursor)
        val delta = deltaRes.getOrElse { return Result.failure(it) }

        if (delta.snapshotRequired) {
            val snap = transport.fetchSnapshot().getOrElse { return Result.failure(it) }
            return applySnapshotTransaction(snap)
        }
        return applyDeltaTransaction(currentCursor, delta)
    }

    private suspend fun applySnapshotTransaction(snap: RemoteSnapshot): Result<SyncOutcome> {
        val conflicts = mutableListOf<String>()
        db.withTransaction {
            val messageEntities = mutableListOf<MessageEntity>()
            for (rm in snap.messages) {
                val existing = db.messageDao().findById(rm.messageId)
                if (rm.deletedUtc != null && existing != null && existing.deletedUtc == null) {
                    conflicts.add("Message ${rm.messageId} was deleted on another device; tombstone kept.")
                }
                val isTombstone = rm.deletedUtc != null || existing?.deletedUtc != null
                messageEntities.add(
                    MessageEntity(
                        messageId = rm.messageId,
                        threadId = rm.threadId,
                        clientId = rm.clientId,
                        senderDevice = rm.senderDevice,
                        body = if (isTombstone) "" else rm.body,
                        artifactId = rm.artifactId,
                        seq = rm.seq,
                        version = rm.version,
                        createdUtc = rm.createdUtc,
                        deletedUtc = rm.deletedUtc ?: existing?.deletedUtc,
                        deliveryStage = DeliveryStage.SERVER_ACCEPTED.name,
                    )
                )
            }
            if (messageEntities.isNotEmpty()) {
                db.messageDao().upsertAll(messageEntities)
            }
            if (snap.tasks.isNotEmpty()) {
                db.taskDao().upsertAll(snap.tasks)
            }
            if (snap.devices.isNotEmpty()) {
                db.deviceDao().upsertAll(snap.devices)
            }
            db.syncCursorDao().save(
                SyncCursorEntity(
                    id = 1,
                    lastSeq = snap.cursor,
                    lastSnapshotUtc = clock.nowMs(),
                    conflictSummary = conflicts.joinToString("; "),
                )
            )
        }
        return Result.success(
            SyncOutcome(
                usedSnapshot = true,
                newCursor = snap.cursor,
                appliedEvents = snap.messages.size + snap.tasks.size,
                conflictNotes = conflicts,
            )
        )
    }

    private suspend fun applyDeltaTransaction(currentCursor: Long, page: RemoteDeltaPage): Result<SyncOutcome> {
        val conflicts = mutableListOf<String>()
        var applied = 0
        var maxSeq = currentCursor

        db.withTransaction {
            for (ev in page.events) {
                if (ev.seq <= currentCursor) continue
                when (ev.kind) {
                    "message.created", "message.edited" -> {
                        val rm = ev.message ?: continue
                        val existing = db.messageDao().findById(rm.messageId)
                        // Tombstone always wins: stale edit cannot revive a deleted message (P07-02).
                        if (existing?.deletedUtc != null || rm.deletedUtc != null) {
                            conflicts.add("Ignored stale edit for deleted message ${rm.messageId}")
                        } else {
                            db.messageDao().upsertAll(
                                listOf(
                                    MessageEntity(
                                        messageId = rm.messageId,
                                        threadId = rm.threadId,
                                        clientId = rm.clientId,
                                        senderDevice = rm.senderDevice,
                                        body = rm.body,
                                        artifactId = rm.artifactId,
                                        seq = rm.seq,
                                        version = rm.version,
                                        createdUtc = rm.createdUtc,
                                        deletedUtc = null,
                                        deliveryStage = DeliveryStage.SERVER_ACCEPTED.name,
                                    )
                                )
                            )
                        }
                        applied++
                    }
                    "message.deleted" -> {
                        val delId = ev.deletedMessageId ?: ev.message?.messageId
                        val delAt = ev.deletedUtc ?: clock.nowMs()
                        if (delId != null) {
                            val existing = db.messageDao().findById(delId)
                            if (existing != null) {
                                db.messageDao().markTombstoned(
                                    messageId = delId,
                                    deletedUtc = delAt,
                                    seq = ev.seq,
                                    conflictNote = "Deleted across devices",
                                )
                            } else {
                                db.messageDao().upsertAll(
                                    listOf(
                                        MessageEntity(
                                            messageId = delId,
                                            threadId = ev.message?.threadId ?: "thread-main",
                                            clientId = ev.message?.clientId ?: delId,
                                            senderDevice = ev.message?.senderDevice ?: "remote",
                                            body = "",
                                            seq = ev.seq,
                                            createdUtc = delAt,
                                            deletedUtc = delAt,
                                        )
                                    )
                                )
                            }
                            applied++
                        }
                    }
                    "task.updated" -> {
                        ev.task?.let {
                            db.taskDao().upsertAll(listOf(it))
                            applied++
                        }
                    }
                }
                if (ev.seq > maxSeq) maxSeq = ev.seq
            }
            val nextSeq = maxOf(maxSeq, page.cursor)
            db.syncCursorDao().save(
                SyncCursorEntity(
                    id = 1,
                    lastSeq = nextSeq,
                    lastSnapshotUtc = db.syncCursorDao().get()?.lastSnapshotUtc ?: 0L,
                    conflictSummary = conflicts.joinToString("; "),
                )
            )
        }

        return Result.success(
            SyncOutcome(
                usedSnapshot = false,
                newCursor = maxOf(maxSeq, page.cursor),
                appliedEvents = applied,
                conflictNotes = conflicts,
            )
        )
    }
}
