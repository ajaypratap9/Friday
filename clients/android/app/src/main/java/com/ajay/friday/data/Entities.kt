package com.ajay.friday.data

import androidx.room.Entity
import androidx.room.PrimaryKey

/** Separate lifecycle labels per phase7.md: queued/server-accepted != completed. */
enum class DeliveryStage(val label: String) {
    LOCAL_DRAFT("Draft (unsent)"),
    QUEUED_LOCAL("Queued (not executed)"),
    SERVER_ACCEPTED("Accepted by server"),
    RUNNING("Running"),
    FINAL_SUCCEEDED("Completed"),
    FINAL_FAILED("Failed"),
}

@Entity(tableName = "outbox_messages")
data class OutboxMessageEntity(
    @PrimaryKey val clientId: String,
    val threadId: String,
    val targetDevice: String,
    val body: String,
    val attachmentRef: String? = null,
    val transcriptEnabled: Boolean = false,
    val stage: String = DeliveryStage.QUEUED_LOCAL.name,
    val serverMessageId: String? = null,
    val serverSeq: Long = 0L,
    val attempts: Int = 0,
    val lastError: String? = null,
    val createdUtc: Long,
    val updatedUtc: Long,
)

@Entity(tableName = "messages")
data class MessageEntity(
    @PrimaryKey val messageId: String,
    val threadId: String,
    val clientId: String,
    val senderDevice: String,
    val body: String,
    val artifactId: String? = null,
    val seq: Long,
    val version: Long = 1L,
    val createdUtc: Long,
    val deletedUtc: Long? = null,
    val deliveryStage: String = DeliveryStage.SERVER_ACCEPTED.name,
    val conflictNote: String? = null,
)

@Entity(tableName = "tasks")
data class TaskEntity(
    @PrimaryKey val taskId: String,
    val operation: String,
    val selectedDevice: String,
    val executionLocation: String,
    val state: String,
    val evidenceSummary: String,
    val lastEvent: String,
    val expectedNextStep: String,
    val costEstimate: String,
    val updatedUtc: Long,
)

@Entity(tableName = "devices")
data class DeviceEntity(
    @PrimaryKey val deviceId: String,
    val displayName: String,
    val platform: String,
    val presenceStatus: String,
    val mode: String,
    val accessRevision: Long,
    val lastConfirmedCapability: String,
    val permissionOrigin: String,
    val remoteReady: Boolean,
    val lastSeenAgoLabel: String,
    val waitingReason: String = "",
)

@Entity(tableName = "decision_cards")
data class DecisionCardEntity(
    @PrimaryKey val decisionId: String,
    val taskId: String,
    val resourceName: String,
    val changeSummary: String,
    val destination: String,
    val actionDigest: String,
    val boundRevision: String,
    val decisionVersion: Int = 1,
    val expiresUtc: Long,
    val consumed: Boolean = false,
    val statusExplanation: String = "",
)

@Entity(tableName = "chat_threads")
data class ChatThreadEntity(
    @PrimaryKey val threadId: String,
    val title: String,
    val lastPreview: String = "",
    val createdUtc: Long,
    val updatedUtc: Long,
)

@Entity(tableName = "sync_cursor")
data class SyncCursorEntity(
    @PrimaryKey val id: Int = 1,
    val lastSeq: Long = 0L,
    val lastSnapshotUtc: Long = 0L,
    val conflictSummary: String = "",
)
