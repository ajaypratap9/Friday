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

    private var takeoverGen = 1L
    private var takeoverState: RemoteTakeoverState? = null
    private val sampleArtifacts = mutableListOf<RemoteArtifactItem>()

    override suspend fun shiftReminder(targetHint: String, newLocalTime: String): Result<String> {
        val idx = sampleReminders.indexOfFirst { it.title.contains(targetHint, ignoreCase = true) }
        if (idx < 0) return Result.failure(NoSuchElementException("Reminder not found"))
        val cur = sampleReminders[idx]
        sampleReminders[idx] = cur.copy(localTime = "2026-12-25 $newLocalTime", version = cur.version + 1)
        return Result.success("${cur.title} ab $newLocalTime (Asia/Kolkata) hai. Purana reminder cancel karke set kar diya.")
    }

    override suspend fun createBrowserLayoutTask(project: String, target: String): Result<TaskEntity> {
        if (!online) return Result.failure(IllegalStateException("Network offline"))
        val seq = ++nextSeq
        val taskId = "TSK-LAY-$seq"
        val task = TaskEntity(
            taskId = taskId,
            operation = "browser.layout_check",
            selectedDevice = target,
            executionLocation = "cloud-workspace",
            state = "succeeded",
            evidenceSummary = "360px 12px->0px; 390px 0px; 1440px 0px (published=false)",
            lastEvent = "Verified isolated preview copy",
            expectedNextStep = "Awaiting manual publish approval",
            costEstimate = "bounded",
            updatedUtc = System.currentTimeMillis(),
        )
        sampleTasks.add(0, task)
        sampleArtifacts.add(
            0,
            RemoteArtifactItem(
                artifactId = "ART-LAY-$seq",
                taskId = taskId,
                mediaClass = "SHARED",
                mimeType = "application/json",
                sizeBytes = 512L,
                audience = "owner",
                revision = "r-$seq",
                summaryJson = """{"before_360_overflow_px":12,"after_max_overflow_px":0,"published":false}""",
                available = true,
            ),
        )
        takeoverState = RemoteTakeoverState(
            taskId = taskId,
            sessionId = "BR-MOCK-$seq",
            state = "automated",
            originUrl = "http://127.0.0.1:4173/overflow.html",
            snapshotSuspended = false,
            generation = takeoverGen,
            actionToken = "act-mock-g$takeoverGen",
        )
        return Result.success(task)
    }

    override suspend fun fetchTasks(): Result<List<TaskEntity>> = Result.success(sampleTasks.toList())

    override suspend fun fetchArtifacts(taskId: String): Result<List<RemoteArtifactItem>> =
        Result.success(if (taskId.isBlank()) sampleArtifacts.toList() else sampleArtifacts.filter { it.taskId == taskId })

    override suspend fun pauseTakeover(taskId: String, originUrl: String): Result<RemoteTakeoverState> {
        takeoverGen += 1
        val st = RemoteTakeoverState(
            taskId = taskId,
            sessionId = "BR-MOCK",
            state = "takeover_paused",
            originUrl = originUrl.ifBlank { "http://127.0.0.1:4173/login" },
            snapshotSuspended = true,
            generation = takeoverGen,
            actionToken = "",
        )
        takeoverState = st
        return Result.success(st)
    }

    override suspend fun resumeTakeover(taskId: String, originUrl: String): Result<RemoteTakeoverState> {
        takeoverGen += 1
        val st = RemoteTakeoverState(
            taskId = taskId,
            sessionId = "BR-MOCK",
            state = "resumed",
            originUrl = originUrl.ifBlank { takeoverState?.originUrl.orEmpty() },
            snapshotSuspended = false,
            generation = takeoverGen,
            actionToken = "act-mock-g$takeoverGen",
        )
        takeoverState = st
        return Result.success(st)
    }

    override suspend fun stopTakeover(taskId: String): Result<RemoteTakeoverState> {
        takeoverGen += 1
        val st = RemoteTakeoverState(
            taskId = taskId,
            sessionId = "BR-MOCK",
            state = "stopped",
            originUrl = "",
            snapshotSuspended = true,
            generation = takeoverGen,
            actionToken = "",
        )
        takeoverState = st
        val idx = sampleTasks.indexOfFirst { it.taskId == taskId }
        if (idx >= 0) {
            sampleTasks[idx] = sampleTasks[idx].copy(state = "cancelled", lastEvent = "owner_takeover_stop")
        }
        return Result.success(st)
    }

    private var liveSession: RemoteLiveSession? = null

    override suspend fun startLiveSession(
        micPermitted: Boolean,
        cameraRequested: Boolean,
        requestedCameraMode: String,
        cameraPermitted: Boolean,
        dualCameraSupported: Boolean,
    ): Result<RemoteLiveSession> {
        if (!online) return Result.failure(IllegalStateException("Network offline"))
        val denied = cameraRequested && !cameraPermitted
        val feed = when {
            !cameraRequested || requestedCameraMode == "off" || denied -> "off"
            requestedCameraMode == "dual" && !dualCameraSupported -> "front"
            else -> requestedCameraMode
        }
        val sess = RemoteLiveSession(
            sessionId = "LV-MOCK-${++nextSeq}",
            state = "active",
            candidateModel = "gemini-live-duplex-1",
            storeDisabled = true,
            ephemeralToken = "live-mock-g1",
            turnGeneration = 1L,
            micMuted = true,
            micActive = false,
            cameraFeed = feed,
            cameraActive = feed != "off",
            cameraDeniedNotice = if (denied) "Camera permission denied — audio remains active with camera off" else "",
            flipControlOffered = requestedCameraMode == "dual" && !dualCameraSupported,
            sampledVideoFps = if (feed != "off") 1 else 0,
            echoCancellation = true,
            offerTextOption = !micPermitted,
        )
        liveSession = sess
        return Result.success(sess)
    }

    override suspend fun submitLiveTurn(
        sessionId: String,
        turnGeneration: Long,
        transcript: String,
    ): Result<RemoteLiveTurnResult> {
        val cur = liveSession ?: return Result.failure(NoSuchElementException(sessionId))
        if (cur.state == "closed") return Result.failure(IllegalStateException("LIVE_SESSION_CLOSED"))
        if (turnGeneration != cur.turnGeneration) return Result.failure(IllegalStateException("STALE_TURN_GENERATION"))
        val isStop = transcript.contains("stop friday", ignoreCase = true)
        val nextGen = if (isStop) cur.turnGeneration + 1L else cur.turnGeneration
        val updated = cur.copy(
            turnGeneration = nextGen,
            activeTarget = if (transcript.contains("BeUnwrapd", ignoreCase = true)) "BeUnwrapd" else cur.activeTarget.ifBlank { "Presentation" },
        )
        liveSession = updated
        return Result.success(
            RemoteLiveTurnResult(
                session = updated,
                accepted = true,
                turnGeneration = nextGen,
                stopCommandHit = isStop,
                correctedTarget = updated.activeTarget,
                intent = if (isStop) "hard_stop" else "status_query",
                replyText = if (isStop) "Playback stopped cleanly." else "Haan Ajay, ${updated.activeTarget} status check kar liya.",
            )
        )
    }

    override suspend fun interruptLiveSession(
        sessionId: String,
        reason: String,
        target: String,
    ): Result<RemoteLiveSession> {
        val cur = liveSession ?: return Result.failure(NoSuchElementException(sessionId))
        if (cur.state == "closed") return Result.failure(IllegalStateException("LIVE_SESSION_CLOSED"))
        val updated = cur.copy(
            turnGeneration = cur.turnGeneration + 1L,
            activeTarget = target.ifBlank { cur.activeTarget },
        )
        liveSession = updated
        return Result.success(updated)
    }

    override suspend fun dropLiveSession(sessionId: String): Result<RemoteLiveSession> {
        val cur = liveSession ?: return Result.failure(NoSuchElementException(sessionId))
        val updated = cur.copy(state = "reconnecting", offerTextOption = true)
        liveSession = updated
        return Result.success(updated)
    }

    override suspend fun reconnectLiveSession(sessionId: String, micPermitted: Boolean): Result<RemoteLiveSession> {
        val cur = liveSession ?: return Result.failure(NoSuchElementException(sessionId))
        if (cur.state == "closed") return Result.failure(IllegalStateException("LIVE_SESSION_CLOSED"))
        val updated = cur.copy(state = "active", turnGeneration = cur.turnGeneration + 1L, micActive = micPermitted && !cur.micMuted)
        liveSession = updated
        return Result.success(updated)
    }

    override suspend fun endLiveSession(sessionId: String): Result<RemoteLiveSession> {
        val cur = liveSession ?: return Result.failure(NoSuchElementException(sessionId))
        val updated = cur.copy(
            state = "closed",
            turnGeneration = cur.turnGeneration + 1L,
            micMuted = true,
            micActive = false,
            cameraFeed = "off",
            cameraActive = false,
            ephemeralToken = "",
        )
        liveSession = updated
        return Result.success(updated)
    }

    private var activeMockCall: RemoteCallInvite? = null

    override suspend fun setAlertPreferences(callSubscribed: Boolean, allowCriticalOverride: Boolean): Result<Unit> =
        Result.success(Unit)

    override suspend fun sendAlertSignal(
        dedupKey: String,
        source: String,
        severity: String,
        summary: String,
    ): Result<RemoteSignalOutcome> {
        if (!online) return Result.failure(IllegalStateException("Network offline"))
        if (severity.equals("low", ignoreCase = true)) {
            return Result.success(
                RemoteSignalOutcome(
                    incidentId = "INC-LOW-${++nextSeq}",
                    severity = "low",
                    state = "resolved",
                    chatMessageSent = true,
                    shouldStartCall = false,
                )
            )
        }
        val cid = "CAL-MOCK-${++nextSeq}"
        val inv = RemoteCallInvite(
            callId = cid,
            incidentId = "INC-CRIT-$nextSeq",
            reason = summary,
            state = "offered",
            expiresUtc = System.currentTimeMillis() + 35_000L,
            privacySafeTitle = "FRIDAY Priority Call",
        )
        activeMockCall = inv
        return Result.success(
            RemoteSignalOutcome(
                incidentId = inv.incidentId,
                severity = "critical",
                state = "escalated",
                chatMessageSent = false,
                shouldStartCall = true,
                callInvite = inv,
            )
        )
    }

    override suspend fun createCallInvite(reason: String, ttlSeconds: Long, incidentId: String): Result<RemoteCallInvite> {
        val cid = "CAL-MOCK-${++nextSeq}"
        val inv = RemoteCallInvite(
            callId = cid,
            incidentId = incidentId.ifBlank { "INC-MOCK-$nextSeq" },
            reason = reason,
            state = "offered",
            expiresUtc = System.currentTimeMillis() + ttlSeconds * 1000L,
        )
        activeMockCall = inv
        return Result.success(inv)
    }

    override suspend fun acceptCallInvite(callId: String, deviceId: String, videoConsent: Boolean): Result<RemoteCallInvite> {
        val cur = activeMockCall ?: return Result.failure(NoSuchElementException(callId))
        if (cur.state == "claimed") return Result.failure(IllegalStateException("CALL_ALREADY_CLAIMED"))
        if (System.currentTimeMillis() >= cur.expiresUtc) return Result.failure(IllegalStateException("INVITE_EXPIRED"))
        val updated = cur.copy(
            state = "claimed",
            claimedBy = deviceId,
            mediaTicket = "mtk-mock-${++nextSeq}",
            videoConsented = videoConsent,
            dismissDevices = listOf("laptop-companion"),
        )
        activeMockCall = updated
        return Result.success(updated)
    }

    override suspend fun declineCallInvite(callId: String, reason: String): Result<RemoteCallInvite> {
        val cur = activeMockCall ?: return Result.failure(NoSuchElementException(callId))
        val updated = cur.copy(state = "ended", mediaTicket = "", missedCardPosted = true)
        activeMockCall = updated
        return Result.success(updated)
    }

    private var mockCapabilityRevision = 1L

    override suspend fun endCallInvite(callId: String, reason: String): Result<RemoteCallInvite> {
        val cur = activeMockCall ?: return Result.failure(NoSuchElementException(callId))
        val updated = cur.copy(state = "ended", mediaTicket = "")
        activeMockCall = updated
        return Result.success(updated)
    }

    override suspend fun updateSelfCapabilities(
        revision: Long,
        mode: String,
        capabilities: List<String>,
    ): Result<DeviceEntity> {
        if (revision <= mockCapabilityRevision) {
            return Result.failure(IllegalStateException("STALE_REVISION"))
        }
        mockCapabilityRevision = revision
        val dev = DeviceEntity(
            deviceId = "android-cph2613",
            displayName = "OnePlus Phone",
            platform = "android",
            presenceStatus = "connected",
            mode = mode,
            accessRevision = revision,
            lastConfirmedCapability = capabilities.joinToString(", "),
            permissionOrigin = "Phone local recheck",
            remoteReady = mode == "remote_ready",
            lastSeenAgoLabel = "connected",
        )
        sampleDevices.removeAll { it.deviceId == dev.deviceId }
        sampleDevices.add(0, dev)
        return Result.success(dev)
    }
}
