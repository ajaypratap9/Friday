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

data class RemoteThreadItem(
    val threadId: String,
    val title: String,
    val project: String = "",
    val updatedUtc: Long = 0L,
)

data class RemoteSnapshot(
    val cursor: Long,
    val threads: List<RemoteThreadItem> = emptyList(),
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
    val scopes: com.ajay.friday.data.UserScopes = com.ajay.friday.data.UserScopes.defaultsForRole(role),
)

data class RemoteGalleryItem(
    val index: Int,
    val mediaId: String = "",
    val filename: String,
    val takenUtc: Long = 0L,
    val thumbBase64: String,
)

data class RemoteGalleryPage(
    val deviceId: String,
    val offset: Int,
    val limit: Int,
    val total: Int,
    val hasMore: Boolean,
    val items: List<RemoteGalleryItem>,
)

data class RemoteDeviceCommand(
    val id: Long,
    val deviceId: String,
    val command: String,
    val status: String,
    val resultJson: String = "{}",
    val createdUtc: Long = 0L,
)

data class RemoteUserScopeEntry(
    val username: String,
    val displayName: String,
    val owner: String,
    val role: String,
    val scopes: com.ajay.friday.data.UserScopes,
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

data class RemoteMemoryItem(
    val memoryId: String,
    val recordType: String,
    val project: String,
    val sensitivity: String,
    val contentText: String,
    val sourceRef: String,
    val version: Long,
    val pinned: Boolean,
    val whyAppeared: List<String> = emptyList(),
)

data class RemoteMemorySearch(
    val hits: List<RemoteMemoryItem>,
    val abstained: Boolean,
    val replyText: String = "",
)

data class RemoteReminderItem(
    val scheduleId: String,
    val title: String,
    val localTime: String,
    val ianaZone: String,
    val nextOccurrenceId: String,
    val state: String,
    val version: Long,
)

data class RemoteArtifactItem(
    val artifactId: String,
    val taskId: String,
    val mediaClass: String,
    val mimeType: String,
    val sizeBytes: Long,
    val audience: String,
    val revision: String,
    val summaryJson: String,
    val available: Boolean,
)

data class RemoteTakeoverState(
    val taskId: String,
    val sessionId: String,
    val state: String,
    val originUrl: String,
    val snapshotSuspended: Boolean,
    val generation: Long,
    val actionToken: String = "",
)

data class RemoteLiveSession(
    val sessionId: String,
    val state: String,
    val candidateModel: String,
    val storeDisabled: Boolean,
    val ephemeralToken: String,
    val turnGeneration: Long,
    val micMuted: Boolean,
    val micActive: Boolean,
    val cameraFeed: String,
    val cameraActive: Boolean,
    val cameraDeniedNotice: String = "",
    val flipControlOffered: Boolean = false,
    val sampledVideoFps: Int = 0,
    val echoCancellation: Boolean = true,
    val offerTextOption: Boolean = false,
    val activeTarget: String = "",
)

data class RemoteLiveTurnResult(
    val session: RemoteLiveSession,
    val accepted: Boolean,
    val turnGeneration: Long,
    val stopCommandHit: Boolean,
    val correctedTarget: String = "",
    val intent: String = "",
    val replyText: String = "",
)

data class RemoteCallInvite(
    val callId: String,
    val incidentId: String = "",
    val reason: String,
    val state: String,
    val expiresUtc: Long,
    val claimedBy: String = "",
    val mediaTicket: String = "",
    val videoConsented: Boolean = false,
    val dismissDevices: List<String> = emptyList(),
    val privacySafeTitle: String = "FRIDAY Priority Call",
    val missedCardPosted: Boolean = false,
    val ttlSeconds: Int = 60,
)

data class RemoteSignalOutcome(
    val incidentId: String,
    val severity: String,
    val state: String,
    val chatMessageSent: Boolean,
    val shouldStartCall: Boolean,
    val suppressedReason: String = "",
    val callInvite: RemoteCallInvite? = null,
)

data class InlineAttachmentPayload(
    val name: String,
    val mimeType: String,
    val base64Data: String = "",
    val textExcerpt: String = "",
)

data class ChatDispatchResult(
    val requestId: String,
    val actionType: String,
    val intentSummary: String,
    val replyText: String,
    val model: String,
    val role: String,
    val fallbackUsed: Boolean = false,
    val taskId: String = "",
    val taskState: String = "",
    val browserActive: Boolean = false,
    val originUrl: String = "",
    val userMessage: RemoteMessage? = null,
    val aiMessage: RemoteMessage? = null,
)

data class RemoteTakeoverFrame(
    val taskId: String,
    val seq: Long,
    val currentUrl: String,
    val statusText: String,
    val taskState: String,
    val takeoverState: String,
    val snapshotSuspended: Boolean,
    val activeInput: Boolean = false,
    val frameJpegBase64: String = "",
    val updatedUtc: Long = 0L,
)

data class RemoteTelemetryCategory(
    val category: String,
    val granted: Boolean,
    val payloadJson: String,
    val updatedUtc: Long = 0L,
)

data class RemoteDeviceTelemetryReport(
    val device: DeviceEntity,
    val owner: String,
    val telemetry: List<RemoteTelemetryCategory>,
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

    suspend fun searchMemory(query: String = ""): Result<RemoteMemorySearch> =
        Result.success(RemoteMemorySearch(emptyList(), false, ""))

    suspend fun writeMemory(
        recordType: String,
        project: String,
        sensitivity: String,
        contentText: String,
        sourceRef: String,
        aliases: List<String> = emptyList(),
    ): Result<RemoteMemoryItem> = Result.failure(UnsupportedOperationException("Memory disabled"))

    suspend fun pinMemory(memoryId: String, pinned: Boolean): Result<RemoteMemoryItem> =
        Result.failure(UnsupportedOperationException("Memory disabled"))

    suspend fun editMemory(memoryId: String, expectedVersion: Long, contentText: String): Result<RemoteMemoryItem> =
        Result.failure(UnsupportedOperationException("Memory disabled"))

    suspend fun forgetMemory(memoryId: String, expectedVersion: Long): Result<Unit> =
        Result.failure(UnsupportedOperationException("Memory disabled"))

    suspend fun exportMemory(): Result<String> =
        Result.failure(UnsupportedOperationException("Memory export disabled"))

    suspend fun fetchReminders(): Result<List<RemoteReminderItem>> = Result.success(emptyList())

    suspend fun createReminder(title: String, localTime: String, leadMinutes: Int = 30): Result<String> =
        Result.failure(UnsupportedOperationException("Reminders disabled"))

    suspend fun shiftReminder(targetHint: String, newLocalTime: String): Result<String> =
        Result.failure(UnsupportedOperationException("Reminders disabled"))

    suspend fun createBrowserLayoutTask(
        project: String = "checkout-preview",
        target: String = "cloud-worker",
    ): Result<TaskEntity> = Result.failure(UnsupportedOperationException("Browser workspace disabled"))

    suspend fun fetchTasks(): Result<List<TaskEntity>> = Result.success(emptyList())

    suspend fun fetchArtifacts(taskId: String = ""): Result<List<RemoteArtifactItem>> = Result.success(emptyList())

    suspend fun pauseTakeover(taskId: String, originUrl: String = ""): Result<RemoteTakeoverState> =
        Result.failure(UnsupportedOperationException("Takeover disabled"))

    suspend fun resumeTakeover(taskId: String, originUrl: String = ""): Result<RemoteTakeoverState> =
        Result.failure(UnsupportedOperationException("Takeover disabled"))

    suspend fun stopTakeover(taskId: String): Result<RemoteTakeoverState> =
        Result.failure(UnsupportedOperationException("Takeover disabled"))

    suspend fun startLiveSession(
        micPermitted: Boolean = true,
        cameraRequested: Boolean = false,
        requestedCameraMode: String = "off",
        cameraPermitted: Boolean = false,
        dualCameraSupported: Boolean = false,
    ): Result<RemoteLiveSession> = Result.failure(UnsupportedOperationException("Live sessions disabled"))

    suspend fun submitLiveTurn(
        sessionId: String,
        turnGeneration: Long,
        transcript: String,
    ): Result<RemoteLiveTurnResult> = Result.failure(UnsupportedOperationException("Live sessions disabled"))

    suspend fun interruptLiveSession(
        sessionId: String,
        reason: String,
        target: String,
    ): Result<RemoteLiveSession> = Result.failure(UnsupportedOperationException("Live sessions disabled"))

    suspend fun dropLiveSession(sessionId: String): Result<RemoteLiveSession> =
        Result.failure(UnsupportedOperationException("Live sessions disabled"))

    suspend fun reconnectLiveSession(sessionId: String, micPermitted: Boolean = true): Result<RemoteLiveSession> =
        Result.failure(UnsupportedOperationException("Live sessions disabled"))

    suspend fun endLiveSession(sessionId: String): Result<RemoteLiveSession> =
        Result.failure(UnsupportedOperationException("Live sessions disabled"))

    suspend fun setAlertPreferences(callSubscribed: Boolean, allowCriticalOverride: Boolean = false): Result<Unit> =
        Result.failure(UnsupportedOperationException("Alerts disabled"))

    suspend fun sendAlertSignal(
        dedupKey: String,
        source: String,
        severity: String,
        summary: String,
    ): Result<RemoteSignalOutcome> = Result.failure(UnsupportedOperationException("Alerts disabled"))

    suspend fun createCallInvite(
        reason: String,
        ttlSeconds: Long = 35L,
        incidentId: String = "",
    ): Result<RemoteCallInvite> = Result.failure(UnsupportedOperationException("Calls disabled"))

    suspend fun acceptCallInvite(
        callId: String,
        deviceId: String,
        videoConsent: Boolean = false,
    ): Result<RemoteCallInvite> = Result.failure(UnsupportedOperationException("Calls disabled"))

    suspend fun declineCallInvite(
        callId: String,
        reason: String = "owner_declined",
    ): Result<RemoteCallInvite> = Result.failure(UnsupportedOperationException("Calls disabled"))

    suspend fun endCallInvite(
        callId: String,
        reason: String = "hangup",
    ): Result<RemoteCallInvite> = Result.failure(UnsupportedOperationException("Calls disabled"))

    suspend fun updateSelfCapabilities(
        revision: Long,
        mode: String = "remote_ready",
        capabilities: List<String>,
    ): Result<DeviceEntity> = Result.failure(UnsupportedOperationException("Device capabilities disabled"))

    suspend fun dispatchChat(
        threadId: String,
        threadTitle: String,
        clientId: String,
        requestId: String,
        prompt: String,
        attachments: List<InlineAttachmentPayload> = emptyList(),
        privateSession: Boolean = false,
        purpose: String = "",
        history: List<Pair<String, String>> = emptyList(),
    ): Result<ChatDispatchResult> = Result.failure(UnsupportedOperationException("Chat dispatch disabled"))

    suspend fun fetchTakeoverFrame(taskId: String): Result<RemoteTakeoverFrame> =
        Result.failure(UnsupportedOperationException("Live browser frames unavailable"))

    suspend fun sendTakeoverInput(
        taskId: String,
        kind: String,
        xNorm: Float = 0f,
        yNorm: Float = 0f,
        textValue: String = "",
        urlValue: String = "",
    ): Result<Unit> = Result.failure(UnsupportedOperationException("Takeover input unavailable"))

    suspend fun pushSelfTelemetry(
        deviceId: String,
        displayName: String,
        platform: String,
        capabilities: List<String>,
        telemetry: List<RemoteTelemetryCategory>,
    ): Result<Unit> = Result.failure(UnsupportedOperationException("Telemetry sync unavailable"))

    suspend fun fetchDeviceTelemetry(deviceId: String): Result<RemoteDeviceTelemetryReport> =
        Result.failure(UnsupportedOperationException("Device telemetry inspect unavailable"))

    suspend fun pushSelfGallery(deviceId: String, total: Int, items: List<RemoteGalleryItem>): Result<Unit> =
        Result.failure(UnsupportedOperationException("Gallery push unavailable"))

    suspend fun fetchDeviceGallery(deviceId: String, offset: Int = 0, limit: Int = 30): Result<RemoteGalleryPage> =
        Result.failure(UnsupportedOperationException("Gallery inspect unavailable"))

    suspend fun sendDeviceCommand(deviceId: String, command: String): Result<RemoteDeviceCommand> =
        Result.failure(UnsupportedOperationException("Device command unavailable"))

    suspend fun fetchDeviceCommands(deviceId: String): Result<List<RemoteDeviceCommand>> =
        Result.success(emptyList())

    suspend fun pollSelfCommands(deviceId: String): Result<List<RemoteDeviceCommand>> =
        Result.success(emptyList())

    suspend fun ackSelfCommand(cmdId: Long, status: String = "succeeded"): Result<Unit> =
        Result.success(Unit)

    suspend fun wipeAllChats(): Result<Unit> =
        Result.failure(UnsupportedOperationException("Chat wipe disabled"))

    suspend fun fetchPendingCalls(): Result<List<RemoteCallInvite>> =
        Result.success(emptyList())

    suspend fun fetchAllUserScopes(): Result<List<RemoteUserScopeEntry>> =
        Result.success(emptyList())

    suspend fun updateUserScopes(username: String, scopes: com.ajay.friday.data.UserScopes): Result<com.ajay.friday.data.UserScopes> =
        Result.failure(UnsupportedOperationException("User scope editor disabled"))
}
