package com.ajay.friday.sync

import com.ajay.friday.data.DeviceEntity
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
    val kind: String,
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

data class RemoteAuthSession(
    val owner: String,
    val displayName: String,
    val username: String,
    val role: String,
    val accessToken: String,
)

data class RemoteModelRole(
    val role: String,
    val account: String,
    val project: String,
    val model: String,
    val circuitOpen: Boolean,
    val disabledReason: String = "",
)

data class RemoteModelReply(
    val requestId: String,
    val role: String,
    val account: String,
    val model: String,
    val visibleText: String,
    val fallbackUsed: Boolean,
    val simulated: Boolean,
    val localOnlyHeld: Boolean,
    val errorCode: String = "",
)

/**
 * Typed network interface to the Go coordinator (`reference/api.md`).
 * Credentials stay strictly server-side; the Android client never holds raw AI keys.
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

    suspend fun login(username: String, password: String): Result<RemoteAuthSession> =
        Result.failure(UnsupportedOperationException("Auth login disabled"))

    suspend fun fetchDevices(): Result<List<DeviceEntity>> = Result.success(emptyList())

    suspend fun fetchModelRoles(): Result<List<RemoteModelRole>> = Result.success(emptyList())

    suspend fun routeModelMessage(
        requestId: String,
        prompt: String,
        purpose: String = "simple_qa",
        providerGrant: Boolean = true,
    ): Result<RemoteModelReply> = Result.failure(UnsupportedOperationException("Model routing disabled"))
}
