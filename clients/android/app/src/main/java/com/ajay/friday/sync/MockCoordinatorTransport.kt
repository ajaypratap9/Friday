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

    val sampleMemories = mutableListOf(
        RemoteMemoryItem(
            memoryId = "MEM-MOCK-1",
            recordType = "preference",
            project = "FRIDAY",
            sensitivity = "SHARED",
            contentText = "Call owner Ajay • Default concise Hinglish replies",
            sourceRef = "prd:defaults",
            version = 1L,
            pinned = true,
            whyAppeared = listOf("pinned", "owner_memory_index"),
        ),
        RemoteMemoryItem(
            memoryId = "MEM-MOCK-2",
            recordType = "episode",
            project = "BeUnwrapd",
            sensitivity = "SHARED",
            contentText = "BeUnwrapd mobile 360px preview check queued cleanly",
            sourceRef = "episode:2026-12-24",
            version = 1L,
            pinned = false,
            whyAppeared = listOf("alias_match:Unfoldd"),
        ),
    )

    val sampleReminders = mutableListOf(
        RemoteReminderItem(
            scheduleId = "REM-MOCK-1",
            title = "Presentation",
            localTime = "2026-12-25 14:00",
            ianaZone = "Asia/Kolkata",
            nextOccurrenceId = "OCC-MOCK-1",
            state = "active",
            version = 1L,
        )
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

    override suspend fun searchMemory(query: String): Result<RemoteMemorySearch> {
        if (!online) return Result.failure(IllegalStateException("Network offline"))
        val q = query.trim().lowercase()
        val matches = if (q.isEmpty()) {
            sampleMemories.toList()
        } else {
            sampleMemories.filter {
                it.contentText.lowercase().contains(q) ||
                    it.project.lowercase().contains(q) ||
                    (q.contains("unfoldd") && it.project.equals("BeUnwrapd", ignoreCase = true))
            }
        }
        return Result.success(
            RemoteMemorySearch(
                hits = matches,
                abstained = matches.isEmpty(),
                replyText = if (matches.isEmpty()) "Clear memory match nahi mila." else matches.first().contentText,
            )
        )
    }

    override suspend fun writeMemory(
        recordType: String,
        project: String,
        sensitivity: String,
        contentText: String,
        sourceRef: String,
        aliases: List<String>,
    ): Result<RemoteMemoryItem> {
        if (!online) return Result.failure(IllegalStateException("Network offline"))
        val item = RemoteMemoryItem(
            memoryId = "MEM-MOCK-${++nextSeq}",
            recordType = recordType,
            project = project,
            sensitivity = sensitivity,
            contentText = contentText,
            sourceRef = sourceRef,
            version = 1L,
            pinned = false,
            whyAppeared = listOf("owner:direct"),
        )
        sampleMemories.add(0, item)
        return Result.success(item)
    }

    override suspend fun pinMemory(memoryId: String, pinned: Boolean): Result<RemoteMemoryItem> {
        val idx = sampleMemories.indexOfFirst { it.memoryId == memoryId }
        if (idx < 0) return Result.failure(NoSuchElementException(memoryId))
        val updated = sampleMemories[idx].copy(pinned = pinned, version = sampleMemories[idx].version + 1)
        sampleMemories[idx] = updated
        return Result.success(updated)
    }

    override suspend fun editMemory(memoryId: String, expectedVersion: Long, contentText: String): Result<RemoteMemoryItem> {
        val idx = sampleMemories.indexOfFirst { it.memoryId == memoryId }
        if (idx < 0) return Result.failure(NoSuchElementException(memoryId))
        val updated = sampleMemories[idx].copy(contentText = contentText, version = sampleMemories[idx].version + 1)
        sampleMemories[idx] = updated
        return Result.success(updated)
    }

    override suspend fun forgetMemory(memoryId: String, expectedVersion: Long): Result<Unit> {
        sampleMemories.removeAll { it.memoryId == memoryId }
        return Result.success(Unit)
    }

    override suspend fun exportMemory(): Result<String> = Result.success(
        "Exported ${sampleMemories.size} items. Forgotten entries purge during encrypted backup restore verification."
    )

    override suspend fun fetchReminders(): Result<List<RemoteReminderItem>> = Result.success(sampleReminders.toList())

    override suspend fun createReminder(title: String, localTime: String, leadMinutes: Int): Result<String> {
        sampleReminders.add(
            RemoteReminderItem(
                scheduleId = "REM-MOCK-${++nextSeq}",
                title = title,
                localTime = localTime,
                ianaZone = "Asia/Kolkata",
                nextOccurrenceId = "OCC-MOCK-$nextSeq",
                state = "active",
                version = 1L,
            )
        )
        return Result.success("$title $localTime (Asia/Kolkata) par set kar diya.")
    }

    override suspend fun shiftReminder(targetHint: String, newLocalTime: String): Result<String> {
        val idx = sampleReminders.indexOfFirst { it.title.contains(targetHint, ignoreCase = true) }
        if (idx < 0) return Result.failure(NoSuchElementException("Reminder not found"))
        val cur = sampleReminders[idx]
        sampleReminders[idx] = cur.copy(localTime = "2026-12-25 $newLocalTime", version = cur.version + 1)
        return Result.success("${cur.title} ab $newLocalTime (Asia/Kolkata) hai. Purana reminder cancel karke set kar diya.")
    }
}
