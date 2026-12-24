package com.ajay.friday.sync

import com.ajay.friday.data.DeviceEntity
import com.ajay.friday.data.MessageEntity
import com.ajay.friday.data.TaskEntity

data class RemoteMessage(
    val messageId: String,
    val threadId: String,
    val clientId: String,
    val senderDevice: String,
    val body: String,
    val artifactId: String? = null,
    val seq: Long,
    val version: Long,
    val createdUtc: Long,
    val deletedUtc: Long? = null,
)

data class RemoteSyncEvent(
    val seq: Long,
    val kind: String, // "message.created", "message.edited", "message.deleted", "task.updated"
    val message: RemoteMessage? = null,
    val deletedMessageId: String? = null,
    val deletedUtc: Long? = null,
    val task: TaskEntity? = null,
)

data class RemoteDeltaPage(
    val after: Long,
    val cursor: Long,
    val snapshotRequired: Boolean,
    val events: List<RemoteSyncEvent>,
)

data class RemoteSnapshot(
    val cursor: Long,
    val messages: List<RemoteMessage>,
    val tasks: List<TaskEntity>,
    val devices: List<DeviceEntity>,
)

/**
 * Typed network interface to the Go coordinator (`reference/api.md`).
 * Allows clean mock injection with `isSimulated = true` vs real HTTP transport.
 */
interface CoordinatorTransport {
    val isSimulated: Boolean

    suspend fun postMessage(
        threadId: String,
        clientId: String,
        body: String,
        artifactId: String?,
        targetDevice: String,
    ): Result<RemoteMessage>

    suspend fun fetchEvents(afterSeq: Long): Result<RemoteDeltaPage>

    suspend fun fetchSnapshot(): Result<RemoteSnapshot>

    suspend fun submitDecisionApproval(
        decisionId: String,
        actionDigest: String,
        boundRevision: String,
        approved: Boolean,
    ): Result<Unit>

    suspend fun cancelTask(taskId: String, reason: String): Result<String>
}
