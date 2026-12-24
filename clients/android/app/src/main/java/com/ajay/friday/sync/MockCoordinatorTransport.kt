package com.ajay.friday.sync

import com.ajay.friday.data.DeviceEntity
import com.ajay.friday.data.TaskEntity

/**
 * Deterministic mock coordinator transport (`isSimulated = true`) used in Phase 7 offline/continuity
 * drills and UI mock mode until paired with a live HTTPS coordinator.
 */
class MockCoordinatorTransport(
    var online: Boolean = true,
) : CoordinatorTransport {
    override val isSimulated: Boolean = true

    private var nextSeq: Long = 10L
    private val messagesByClient = linkedMapOf<String, RemoteMessage>()
    private val eventLog = mutableListOf<RemoteSyncEvent>()

    val sampleDevices = mutableListOf(
        DeviceEntity(
            deviceId = "linux-laptop-01",
            displayName = "Ajay Laptop",
            platform = "linux",
            presenceStatus = "last_seen",
            mode = "wake_only",
            accessRevision = 4L,
            lastConfirmedCapability = "wake_only, open_sample",
            permissionOrigin = "Local pairing approval",
            remoteReady = false,
            lastSeenAgoLabel = "Last seen 12 min ago",
            waitingReason = "DEVICE_WAKE_ONLY",
        ),
        DeviceEntity(
            deviceId = "cloud-worker-01",
            displayName = "Cloud Workspace",
            platform = "worker",
            presenceStatus = "connected",
            mode = "remote_ready",
            accessRevision = 2L,
            lastConfirmedCapability = "browser.preview, project.test",
            permissionOrigin = "Owner workspace grant",
            remoteReady = true,
            lastSeenAgoLabel = "Available on demand",
        ),
    )

    val sampleTasks = mutableListOf(
        TaskEntity(
            taskId = "T17",
            operation = "project.preview",
            selectedDevice = "cloud-worker-01",
            executionLocation = "Cloud Workspace (isolated copy)",
            state = "running",
            evidenceSummary = "360/390/1440px check queued; zero production deploys",
            lastEvent = "step.claimed (gen 1)",
            expectedNextStep = "Verify overflow diff and send preview",
            costEstimate = "Mock / $0.00",
            updatedUtc = 1_766_590_000_000L,
        )
    )

    override suspend fun postMessage(
        threadId: String,
        clientId: String,
        body: String,
        artifactId: String?,
        targetDevice: String,
    ): Result<RemoteMessage> {
        if (!online) {
            return Result.failure(IllegalStateException("Network offline (airplane mode)"))
        }
        messagesByClient[clientId]?.let { existing ->
            return Result.success(existing)
        }
        val seq = ++nextSeq
        val msg = RemoteMessage(
            messageId = "MSG-SIM-$seq",
            threadId = threadId,
            clientId = clientId,
            senderDevice = "android-companion",
            body = body,
            artifactId = artifactId,
            seq = seq,
            version = 1L,
            createdUtc = 1_766_590_000_000L + seq * 1000L,
        )
        messagesByClient[clientId] = msg
        eventLog.add(RemoteSyncEvent(seq = seq, kind = "message.created", message = msg))
        return Result.success(msg)
    }

    override suspend fun fetchEvents(afterSeq: Long): Result<RemoteDeltaPage> {
        if (!online) return Result.failure(IllegalStateException("Network offline"))
        val filtered = eventLog.filter { it.seq > afterSeq }
        return Result.success(
            RemoteDeltaPage(
                after = afterSeq,
                cursor = filtered.lastOrNull()?.seq ?: afterSeq,
                snapshotRequired = false,
                events = filtered,
            )
        )
    }

    override suspend fun fetchSnapshot(): Result<RemoteSnapshot> {
        if (!online) return Result.failure(IllegalStateException("Network offline"))
        return Result.success(
            RemoteSnapshot(
                cursor = nextSeq,
                messages = messagesByClient.values.toList(),
                tasks = sampleTasks.toList(),
                devices = sampleDevices.toList(),
            )
        )
    }

    override suspend fun submitDecisionApproval(
        decisionId: String,
        actionDigest: String,
        boundRevision: String,
        approved: Boolean,
    ): Result<Unit> {
        if (!online) return Result.failure(IllegalStateException("Network offline"))
        return Result.success(Unit)
    }

    override suspend fun cancelTask(taskId: String, reason: String): Result<String> {
        if (!online) return Result.failure(IllegalStateException("Network offline"))
        return Result.success("cancelled")
    }

    override suspend fun login(username: String, password: String): Result<RemoteAuthSession> {
        if (!online) return Result.failure(IllegalStateException("Network offline"))
        if (username.isBlank() || password.isBlank()) {
            return Result.failure(IllegalArgumentException("Username and password required"))
        }
        return Result.success(
            RemoteAuthSession(
                owner = username.trim(),
                displayName = "Ajay Pratap Singh",
                username = username.trim(),
                role = "admin",
                accessToken = "mock-session-token",
            )
        )
    }

    override suspend fun fetchDevices(): Result<List<DeviceEntity>> {
        if (!online) return Result.failure(IllegalStateException("Network offline"))
        return Result.success(sampleDevices.toList())
    }

    override suspend fun fetchModelRoles(): Result<List<RemoteModelRole>> {
        if (!online) return Result.failure(IllegalStateException("Network offline"))
        return Result.success(
            listOf(
                RemoteModelRole("chat", "google-A", "friday-chat-A", "gemini-3.5-flash-lite", false),
                RemoteModelRole("plan", "google-B", "friday-plan-B", "gemini-helium", false),
                RemoteModelRole("live", "google-C", "friday-live-C", "gemini-live-duplex-1", false),
                RemoteModelRole("fallback", "groq-D", "friday-rescue", "openai/gpt-oss-20b", false),
            )
        )
    }

    override suspend fun routeModelMessage(
        requestId: String,
        prompt: String,
        purpose: String,
        providerGrant: Boolean,
    ): Result<RemoteModelReply> {
        if (!online) return Result.failure(IllegalStateException("Network offline"))
        return Result.success(
            RemoteModelReply(
                requestId = requestId,
                role = "chat",
                account = "google-A",
                model = "gemini-3.5-flash-lite",
                visibleText = "[SIMULATED] Samajh gaya Ajay — \"$prompt\" local mock queue me recorded hai.",
                fallbackUsed = false,
                simulated = true,
                localOnlyHeld = false,
            )
        )
    }
}
