package com.ajay.friday.sync

import android.content.Context
import com.ajay.friday.R
import com.ajay.friday.data.DeviceEntity
import com.ajay.friday.data.TaskEntity
import com.ajay.friday.data.UserScopes
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject
import java.io.BufferedInputStream
import java.io.BufferedReader
import java.io.File
import java.io.FileOutputStream
import java.io.InputStreamReader
import java.net.HttpURLConnection
import java.net.URL
import java.net.URLEncoder
import java.security.KeyStore
import java.security.MessageDigest
import java.security.cert.CertificateFactory
import java.security.cert.X509Certificate
import javax.net.ssl.HttpsURLConnection
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLSocketFactory
import javax.net.ssl.TrustManagerFactory
import javax.net.ssl.X509TrustManager

/**
 * Real HTTP/HTTPS transport to the Go `fridayd` coordinator using standard HttpURLConnection.
 * Trusts system CAs and the bundled local coordinator CA (`res/raw/friday_ca.crt`) cleanly.
 */
class HttpCoordinatorTransport(
    private val baseUrl: String,
    private val bearerToken: String = "",
    appContext: Context? = null,
) : CoordinatorTransport {
    private val customSslFactory: SSLSocketFactory? = appContext?.let { buildLocalCaSslFactory(it) }
    override val isSimulated: Boolean = false

    fun sslSocketFactoryOrNull(): SSLSocketFactory? = customSslFactory

    companion object {
        fun buildLocalCaSslFactory(context: Context): SSLSocketFactory? = runCatching {
            val cf = CertificateFactory.getInstance("X.509")
            val caCert = context.resources.openRawResource(R.raw.friday_ca).use { stream ->
                cf.generateCertificate(stream) as X509Certificate
            }
            val ks = KeyStore.getInstance(KeyStore.getDefaultType()).apply {
                load(null, null)
                setCertificateEntry("friday_local_ca", caCert)
            }
            val localTmf = TrustManagerFactory.getInstance(TrustManagerFactory.getDefaultAlgorithm()).apply { init(ks) }
            val sysTmf = TrustManagerFactory.getInstance(TrustManagerFactory.getDefaultAlgorithm()).apply { init(null as KeyStore?) }
            val localTm = localTmf.trustManagers.filterIsInstance<X509TrustManager>().first()
            val sysTm = sysTmf.trustManagers.filterIsInstance<X509TrustManager>().first()
            val combinedTm = object : X509TrustManager {
                override fun checkClientTrusted(chain: Array<X509Certificate>, authType: String) =
                    sysTm.checkClientTrusted(chain, authType)

                override fun checkServerTrusted(chain: Array<X509Certificate>, authType: String) {
                    try {
                        localTm.checkServerTrusted(chain, authType)
                    } catch (_: Exception) {
                        sysTm.checkServerTrusted(chain, authType)
                    }
                }

                override fun getAcceptedIssuers(): Array<X509Certificate> =
                    localTm.acceptedIssuers + sysTm.acceptedIssuers
            }
            SSLContext.getInstance("TLS").apply {
                init(null, arrayOf(combinedTm), null)
            }.socketFactory
        }.getOrNull()
    }

    override suspend fun postMessage(
        threadId: String,
        clientId: String,
        body: String,
        artifactId: String?,
        targetDevice: String,
    ): Result<RemoteMessage> = withContext(Dispatchers.IO) {
        runCatching {
            val payload = JSONObject().apply {
                put("thread_id", threadId)
                put("client_id", clientId)
                put("body", body)
                if (!artifactId.isNullOrBlank()) {
                    put("artifact_id", artifactId)
                }
            }
            val (code, text) = request("POST", "/v1/messages", payload.toString())
            if (code !in 200..299) {
                error("HTTP $code: $text")
            }
            parseRemoteMessage(JSONObject(text))
        }
    }

    override suspend fun fetchEvents(afterSeq: Long): Result<RemoteDeltaPage> = withContext(Dispatchers.IO) {
        runCatching {
            val (code, text) = request("GET", "/v1/events?after=$afterSeq", null)
            if (code !in 200..299) {
                error("HTTP $code: $text")
            }
            val root = JSONObject(text)
            val arr = root.optJSONArray("events") ?: JSONArray()
            val events = mutableListOf<RemoteSyncEvent>()
            for (i in 0 until arr.length()) {
                val ev = arr.getJSONObject(i)
                val kind = ev.getString("kind")
                val seq = ev.getLong("seq")
                val payloadObj = runCatching { JSONObject(ev.optString("payload", "{}")) }.getOrNull()
                when (kind) {
                    "message.created", "message.edited" -> {
                        val msg = payloadObj?.let { p ->
                            RemoteMessage(
                                messageId = p.optString("message_id", ev.optString("entity_id")),
                                threadId = p.optString("thread_id", ev.optString("thread_id")),
                                clientId = p.optString("client_id", ""),
                                senderDevice = p.optString("sender_device", "remote"),
                                body = p.optString("body", ""),
                                artifactId = p.optString("artifact_id").takeIf { it.isNotBlank() },
                                seq = seq,
                                version = p.optLong("version", 1L),
                                createdUtc = p.optLong("created_utc", ev.optLong("created_utc")),
                            )
                        }
                        events.add(RemoteSyncEvent(seq = seq, kind = kind, message = msg))
                    }
                    "message.deleted" -> {
                        events.add(
                            RemoteSyncEvent(
                                seq = seq,
                                kind = kind,
                                deletedMessageId = payloadObj?.optString("message_id") ?: ev.optString("entity_id"),
                                deletedUtc = payloadObj?.optLong("deleted_utc", ev.optLong("created_utc")),
                            )
                        )
                    }
                }
            }
            RemoteDeltaPage(
                after = root.optLong("after", afterSeq),
                cursor = root.optLong("cursor", afterSeq),
                snapshotRequired = root.optBoolean("snapshot_required", false),
                events = events,
            )
        }
    }

    override suspend fun fetchSnapshot(): Result<RemoteSnapshot> = withContext(Dispatchers.IO) {
        runCatching {
            val (code, text) = request("GET", "/v1/snapshot", null)
            if (code !in 200..299) {
                error("HTTP $code: $text")
            }
            val root = JSONObject(text)
            val threads = mutableListOf<RemoteThreadItem>()
            val threadArr = root.optJSONArray("threads") ?: JSONArray()
            for (i in 0 until threadArr.length()) {
                val t = threadArr.getJSONObject(i)
                threads.add(
                    RemoteThreadItem(
                        threadId = t.getString("thread_id"),
                        title = t.optString("title", "Chat"),
                        project = t.optString("project", ""),
                        updatedUtc = t.optLong("updated_utc", 0L),
                    )
                )
            }
            val msgs = mutableListOf<RemoteMessage>()
            val msgArr = root.optJSONArray("messages") ?: JSONArray()
            for (i in 0 until msgArr.length()) {
                msgs.add(parseRemoteMessage(msgArr.getJSONObject(i)))
            }
            val devs = mutableListOf<DeviceEntity>()
            val devArr = root.optJSONArray("devices") ?: JSONArray()
            for (i in 0 until devArr.length()) {
                devs.add(parseDevice(devArr.getJSONObject(i)))
            }
            RemoteSnapshot(
                cursor = root.optLong("cursor", 0L),
                threads = threads,
                messages = msgs,
                tasks = emptyList<TaskEntity>(),
                devices = devs,
            )
        }
    }

    override suspend fun submitDecisionApproval(
        decisionId: String,
        actionDigest: String,
        boundRevision: String,
        approved: Boolean,
    ): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching {
            val payload = JSONObject().apply {
                put("decision_id", decisionId)
                put("action_digest", actionDigest)
                put("bound_revision", boundRevision)
                put("approved", approved)
                put("ttl_seconds", 300)
            }
            val (code, text) = request("POST", "/v1/decisions", payload.toString())
            if (code !in 200..299) error("HTTP $code: $text")
        }
    }

    override suspend fun cancelTask(taskId: String, reason: String): Result<String> = withContext(Dispatchers.IO) {
        runCatching {
            val payload = JSONObject().apply { put("reason", reason) }
            val (code, text) = request("POST", "/v1/tasks/$taskId/cancel", payload.toString())
            if (code !in 200..299) error("HTTP $code: $text")
            JSONObject(text).optString("state", "cancelled")
        }
    }

    override suspend fun login(username: String, password: String): Result<RemoteAuthSession> = withContext(Dispatchers.IO) {
        runCatching {
            val payload = JSONObject().apply {
                put("username", username.trim())
                put("password", password)
            }
            val (code, text) = request("POST", "/v1/auth/login", payload.toString(), includeAuth = false)
            if (code !in 200..299) {
                val msg = runCatching { JSONObject(text).optString("message", "HTTP $code") }.getOrDefault("HTTP $code")
                error(msg)
            }
            val obj = JSONObject(text)
            val role = obj.optString("role", "admin")
            RemoteAuthSession(
                owner = obj.getString("owner"),
                displayName = obj.optString("display_name", obj.getString("owner")),
                username = obj.optString("username", obj.getString("owner")),
                role = role,
                accessToken = obj.getString("access_token"),
                scopes = parseUserScopes(obj.optJSONObject("scopes"), role),
            )
        }
    }

    override suspend fun fetchDevices(): Result<List<DeviceEntity>> = withContext(Dispatchers.IO) {
        runCatching {
            val (code, text) = request("GET", "/v1/devices", null)
            if (code !in 200..299) error("HTTP $code: $text")
            val arr = JSONObject(text).optJSONArray("devices") ?: JSONArray()
            val out = mutableListOf<DeviceEntity>()
            for (i in 0 until arr.length()) {
                out.add(parseDevice(arr.getJSONObject(i)))
            }
            out
        }
    }

    override suspend fun fetchModelRoles(): Result<List<RemoteModelRole>> = withContext(Dispatchers.IO) {
        runCatching {
            val (code, text) = request("GET", "/v1/models/status", null)
            if (code !in 200..299) error("HTTP $code: $text")
            val arr = JSONObject(text).optJSONArray("roles") ?: JSONArray()
            val out = mutableListOf<RemoteModelRole>()
            for (i in 0 until arr.length()) {
                val r = arr.getJSONObject(i)
                out.add(
                    RemoteModelRole(
                        role = r.getString("role"),
                        account = r.optString("account", ""),
                        project = r.optString("project", ""),
                        model = r.optString("model", ""),
                        circuitOpen = r.optBoolean("circuit_open", false),
                        disabledReason = r.optString("disabled_reason", ""),
                    )
                )
            }
            out
        }
    }

    override suspend fun routeModelMessage(
        requestId: String,
        prompt: String,
        purpose: String,
        providerGrant: Boolean,
    ): Result<RemoteModelReply> = withContext(Dispatchers.IO) {
        runCatching {
            val payload = JSONObject().apply {
                put("request_id", requestId)
                put("purpose", purpose)
                put("modality", "text")
                put("sensitivity", "SHARED")
                put("provider_grant", providerGrant)
                put("prompt", prompt)
            }
            val (code, text) = request("POST", "/v1/models/route", payload.toString())
            if (code !in 200..299) error("HTTP $code: $text")
            val obj = JSONObject(text)
            RemoteModelReply(
                requestId = obj.optString("request_id", requestId),
                role = obj.optString("role", "chat"),
                account = obj.optString("account", ""),
                model = obj.optString("model", ""),
                visibleText = obj.optString("visible_text", ""),
                fallbackUsed = obj.optBoolean("fallback_used", false),
                simulated = obj.optBoolean("simulated", false),
                localOnlyHeld = obj.optBoolean("local_only_held", false),
                errorCode = obj.optString("error_code", ""),
            )
        }
    }

    override suspend fun searchMemory(query: String): Result<RemoteMemorySearch> = withContext(Dispatchers.IO) {
        runCatching {
            val encoded = URLEncoder.encode(query.trim(), "UTF-8")
            val (code, text) = request("GET", "/v1/memory?query=$encoded", null)
            if (code !in 200..299) error("HTTP $code: $text")
            val root = JSONObject(text)
            val arr = root.optJSONArray("hits") ?: JSONArray()
            val hits = mutableListOf<RemoteMemoryItem>()
            for (i in 0 until arr.length()) {
                val h = arr.getJSONObject(i)
                val rec = h.getJSONObject("record")
                val whyArr = h.optJSONArray("why_appeared") ?: JSONArray()
                val why = mutableListOf<String>()
                for (j in 0 until whyArr.length()) why.add(whyArr.optString(j))
                hits.add(parseMemoryRecord(rec, why))
            }
            RemoteMemorySearch(
                hits = hits,
                abstained = root.optBoolean("abstained", false),
                replyText = root.optString("reply_text", ""),
            )
        }
    }

    override suspend fun writeMemory(
        recordType: String,
        project: String,
        sensitivity: String,
        contentText: String,
        sourceRef: String,
        aliases: List<String>,
    ): Result<RemoteMemoryItem> = withContext(Dispatchers.IO) {
        runCatching {
            val payload = JSONObject().apply {
                put("record_type", recordType)
                put("project", project)
                put("sensitivity", sensitivity)
                put("content_text", contentText)
                put("source_ref", sourceRef)
                put("aliases", JSONArray(aliases))
            }
            val (code, text) = request("POST", "/v1/memory", payload.toString())
            if (code !in 200..299) error("HTTP $code: $text")
            val rec = JSONObject(text).getJSONObject("record")
            parseMemoryRecord(rec, emptyList())
        }
    }

    override suspend fun pinMemory(memoryId: String, pinned: Boolean): Result<RemoteMemoryItem> = withContext(Dispatchers.IO) {
        runCatching {
            val payload = JSONObject().apply { put("pinned", pinned) }
            val (code, text) = request("PATCH", "/v1/memory/$memoryId", payload.toString())
            if (code !in 200..299) error("HTTP $code: $text")
            parseMemoryRecord(JSONObject(text), emptyList())
        }
    }

    override suspend fun editMemory(
        memoryId: String,
        expectedVersion: Long,
        contentText: String,
    ): Result<RemoteMemoryItem> = withContext(Dispatchers.IO) {
        runCatching {
            val payload = JSONObject().apply {
                put("expected_version", expectedVersion)
                put("content_text", contentText)
            }
            val (code, text) = request("PATCH", "/v1/memory/$memoryId", payload.toString())
            if (code !in 200..299) error("HTTP $code: $text")
            parseMemoryRecord(JSONObject(text), emptyList())
        }
    }

    override suspend fun forgetMemory(memoryId: String, expectedVersion: Long): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching {
            val (code, text) = request("DELETE", "/v1/memory/$memoryId?expected_version=$expectedVersion", null)
            if (code !in 200..299) error("HTTP $code: $text")
        }
    }

    override suspend fun exportMemory(): Result<String> = withContext(Dispatchers.IO) {
        runCatching {
            val (code, text) = request("GET", "/v1/memory/export", null)
            if (code !in 200..299) error("HTTP $code: $text")
            val obj = JSONObject(text)
            obj.optString("backup_retention_note", "Export ready (${obj.optJSONArray("active_records")?.length() ?: 0} items)")
        }
    }

    override suspend fun fetchReminders(): Result<List<RemoteReminderItem>> = withContext(Dispatchers.IO) {
        runCatching {
            val (code, text) = request("GET", "/v1/reminders", null)
            if (code !in 200..299) error("HTTP $code: $text")
            val arr = JSONObject(text).optJSONArray("reminders") ?: JSONArray()
            val out = mutableListOf<RemoteReminderItem>()
            for (i in 0 until arr.length()) {
                val r = arr.getJSONObject(i)
                out.add(
                    RemoteReminderItem(
                        scheduleId = r.getString("schedule_id"),
                        title = r.getString("title"),
                        localTime = r.getString("local_time"),
                        ianaZone = r.optString("iana_zone", "Asia/Kolkata"),
                        nextOccurrenceId = r.optString("next_occurrence_id", ""),
                        state = r.optString("state", "active"),
                        version = r.optLong("version", 1L),
                    )
                )
            }
            out
        }
    }

    override suspend fun createReminder(title: String, localTime: String, leadMinutes: Int): Result<String> = withContext(Dispatchers.IO) {
        runCatching {
            val payload = JSONObject().apply {
                put("title", title)
                put("local_time", localTime)
                put("iana_zone", "Asia/Kolkata")
                put("lead_minutes", leadMinutes)
            }
            val (code, text) = request("POST", "/v1/reminders", payload.toString())
            if (code !in 200..299) error("HTTP $code: $text")
            JSONObject(text).optString("reply_text", "Reminder saved")
        }
    }

    override suspend fun shiftReminder(targetHint: String, newLocalTime: String): Result<String> = withContext(Dispatchers.IO) {
        runCatching {
            val payload = JSONObject().apply {
                put("target_hint", targetHint)
                put("new_local_time", newLocalTime)
            }
            val (code, text) = request("POST", "/v1/reminders/shift", payload.toString())
            if (code !in 200..299) error("HTTP $code: $text")
            JSONObject(text).optString("reply_text", "Updated")
        }
    }

    override suspend fun createBrowserLayoutTask(project: String, target: String): Result<TaskEntity> = withContext(Dispatchers.IO) {
        runCatching {
            val payload = JSONObject().apply {
                put("operation", "browser.layout_check")
                put("target", target)
                put("project", project)
                put("revision", "r-${System.currentTimeMillis() / 1000}")
                put(
                    "payload",
                    JSONObject().apply {
                        put("widths_px", JSONArray(listOf(360, 390, 1440)))
                        put("publish", false)
                    },
                )
            }
            val (code, text) = request(
                "POST",
                "/v1/tasks",
                payload.toString(),
                extraHeaders = mapOf("Idempotency-Key" to "layout-${System.nanoTime()}"),
            )
            if (code !in 200..299) error("HTTP $code: $text")
            val obj = JSONObject(text)
            val state = obj.optString("state", "queued")
            val reason = obj.optString("reason", "")
            TaskEntity(
                taskId = obj.getString("task_id"),
                operation = "browser.layout_check",
                selectedDevice = target,
                executionLocation = "cloud-workspace",
                state = state,
                evidenceSummary = reason.ifBlank { "Queued for 360/390/1440px preview check" },
                lastEvent = reason.ifBlank { state },
                expectedNextStep = "Isolated fix copy only (publish=false)",
                costEstimate = "bounded",
                updatedUtc = System.currentTimeMillis(),
            )
        }
    }

    override suspend fun fetchTasks(): Result<List<TaskEntity>> = withContext(Dispatchers.IO) {
        runCatching {
            val (code, text) = request("GET", "/v1/tasks?limit=25", null)
            if (code !in 200..299) error("HTTP $code: $text")
            val arr = JSONObject(text).optJSONArray("tasks") ?: JSONArray()
            val out = mutableListOf<TaskEntity>()
            for (i in 0 until arr.length()) {
                val t = arr.getJSONObject(i)
                val reason = t.optString("reason", "")
                val state = t.optString("state", "queued")
                val steps = t.optJSONArray("steps")
                val stepReceipt = if (steps != null && steps.length() > 0) steps.getJSONObject(0).optString("receipt", "") else ""
                out.add(
                    TaskEntity(
                        taskId = t.getString("task_id"),
                        operation = t.optString("operation", ""),
                        selectedDevice = t.optString("target", "cloud-worker"),
                        executionLocation = if (t.optString("target", "").startsWith("cloud-worker")) "cloud-workspace" else "paired-device",
                        state = state,
                        evidenceSummary = stepReceipt.ifBlank { reason.ifBlank { t.optString("project", "workspace") } },
                        lastEvent = reason.ifBlank { state },
                        expectedNextStep = t.optString("revision", ""),
                        costEstimate = "bounded",
                        updatedUtc = t.optLong("updated_utc", System.currentTimeMillis()),
                    )
                )
            }
            out
        }
    }

    override suspend fun fetchArtifacts(taskId: String): Result<List<RemoteArtifactItem>> = withContext(Dispatchers.IO) {
        runCatching {
            val query = if (taskId.isBlank()) "" else "?task_id=${URLEncoder.encode(taskId, "UTF-8")}"
            val (code, text) = request("GET", "/v1/artifacts$query", null)
            if (code !in 200..299) error("HTTP $code: $text")
            val arr = JSONObject(text).optJSONArray("artifacts") ?: JSONArray()
            val out = mutableListOf<RemoteArtifactItem>()
            for (i in 0 until arr.length()) {
                val a = arr.getJSONObject(i)
                out.add(
                    RemoteArtifactItem(
                        artifactId = a.getString("artifact_id"),
                        taskId = a.optString("task_id", ""),
                        mediaClass = a.optString("media_class", "SHARED"),
                        mimeType = a.optString("mime_type", "application/json"),
                        sizeBytes = a.optLong("size_bytes", 0L),
                        audience = a.optString("audience", "owner"),
                        revision = a.optString("revision", ""),
                        summaryJson = a.optString("summary_json", "{}"),
                        available = a.optBoolean("available", false),
                    )
                )
            }
            out
        }
    }

    override suspend fun pauseTakeover(taskId: String, originUrl: String): Result<RemoteTakeoverState> =
        postTakeoverAction(taskId, "pause", originUrl)

    override suspend fun resumeTakeover(taskId: String, originUrl: String): Result<RemoteTakeoverState> =
        postTakeoverAction(taskId, "resume", originUrl)

    override suspend fun stopTakeover(taskId: String): Result<RemoteTakeoverState> =
        postTakeoverAction(taskId, "stop", "")

    override suspend fun startLiveSession(
        micPermitted: Boolean,
        cameraRequested: Boolean,
        requestedCameraMode: String,
        cameraPermitted: Boolean,
        dualCameraSupported: Boolean,
    ): Result<RemoteLiveSession> = withContext(Dispatchers.IO) {
        runCatching {
            val payload = JSONObject().apply {
                put("user_initiated", true)
                put("sensitivity", "PUBLIC_TEST")
                put("provider_grant", true)
                put("mic_permitted", micPermitted)
                put("camera_requested", cameraRequested)
                put("requested_camera_mode", requestedCameraMode)
                put("camera_permitted", cameraPermitted)
                put("dual_camera_supported", dualCameraSupported)
            }
            val (code, text) = request("POST", "/v1/live/sessions", payload.toString())
            if (code !in 200..299) error("HTTP $code: $text")
            parseLiveSession(JSONObject(text))
        }
    }

    override suspend fun submitLiveTurn(
        sessionId: String,
        turnGeneration: Long,
        transcript: String,
    ): Result<RemoteLiveTurnResult> = withContext(Dispatchers.IO) {
        runCatching {
            val payload = JSONObject().apply {
                put("turn_generation", turnGeneration)
                put("transcript", transcript)
            }
            val (code, text) = request("POST", "/v1/live/sessions/$sessionId/turn", payload.toString())
            if (code !in 200..299) error("HTTP $code: $text")
            val obj = JSONObject(text)
            RemoteLiveTurnResult(
                session = parseLiveSession(obj.getJSONObject("session")),
                accepted = obj.optBoolean("accepted", false),
                turnGeneration = obj.optLong("turn_generation", turnGeneration),
                stopCommandHit = obj.optBoolean("stop_command_hit", false),
                correctedTarget = obj.optString("corrected_target", ""),
                intent = obj.optString("intent", ""),
                replyText = obj.optString("reply_text", ""),
            )
        }
    }

    override suspend fun interruptLiveSession(
        sessionId: String,
        reason: String,
        target: String,
    ): Result<RemoteLiveSession> = withContext(Dispatchers.IO) {
        runCatching {
            val payload = JSONObject().apply {
                put("reason", reason)
                put("target", target)
            }
            val (code, text) = request("POST", "/v1/live/sessions/$sessionId/interrupt", payload.toString())
            if (code !in 200..299) error("HTTP $code: $text")
            parseLiveSession(JSONObject(text))
        }
    }

    override suspend fun dropLiveSession(sessionId: String): Result<RemoteLiveSession> = withContext(Dispatchers.IO) {
        runCatching {
            val (code, text) = request("POST", "/v1/live/sessions/$sessionId/drop", "{}")
            if (code !in 200..299) error("HTTP $code: $text")
            parseLiveSession(JSONObject(text))
        }
    }

    override suspend fun reconnectLiveSession(sessionId: String, micPermitted: Boolean): Result<RemoteLiveSession> =
        withContext(Dispatchers.IO) {
            runCatching {
                val payload = JSONObject().apply { put("mic_permitted", micPermitted) }
                val (code, text) = request("POST", "/v1/live/sessions/$sessionId/reconnect", payload.toString())
                if (code !in 200..299) error("HTTP $code: $text")
                parseLiveSession(JSONObject(text))
            }
        }

    override suspend fun endLiveSession(sessionId: String): Result<RemoteLiveSession> = withContext(Dispatchers.IO) {
        runCatching {
            val (code, text) = request("POST", "/v1/live/sessions/$sessionId/end", "{}")
            if (code !in 200..299) error("HTTP $code: $text")
            parseLiveSession(JSONObject(text))
        }
    }

    override suspend fun setAlertPreferences(callSubscribed: Boolean, allowCriticalOverride: Boolean): Result<Unit> =
        withContext(Dispatchers.IO) {
            runCatching {
                val payload = JSONObject().apply {
                    put("call_subscribed", callSubscribed)
                    put("allow_critical_override", allowCriticalOverride)
                    put("quiet_start_hour", 23)
                    put("quiet_end_hour", 7)
                    put("quiet_zone", "Asia/Kolkata")
                    put("cooldown_minutes", 30)
                }
                val (code, text) = request("PUT", "/v1/alerts/preferences", payload.toString())
                if (code !in 200..299) error("HTTP $code: $text")
            }
        }

    override suspend fun sendAlertSignal(
        dedupKey: String,
        source: String,
        severity: String,
        summary: String,
    ): Result<RemoteSignalOutcome> = withContext(Dispatchers.IO) {
        runCatching {
            val payload = JSONObject().apply {
                put("dedup_key", dedupKey)
                put("source", source)
                put("severity", severity)
                put("summary", summary)
            }
            val (code, text) = request("POST", "/v1/alerts/signals", payload.toString())
            if (code !in 200..299) error("HTTP $code: $text")
            val root = JSONObject(text)
            val out = root.getJSONObject("outcome")
            val inc = out.getJSONObject("incident")
            val invObj = root.optJSONObject("call_invite")
            RemoteSignalOutcome(
                incidentId = inc.getString("incident_id"),
                severity = inc.optString("severity", severity),
                state = inc.optString("state", "open"),
                chatMessageSent = out.optBoolean("chat_message_sent", false),
                shouldStartCall = out.optBoolean("should_start_call", false),
                suppressedReason = out.optString("suppressed_reason", ""),
                callInvite = invObj?.let { parseCallRecord(it) },
            )
        }
    }

    override suspend fun createCallInvite(reason: String, ttlSeconds: Long, incidentId: String): Result<RemoteCallInvite> =
        withContext(Dispatchers.IO) {
            runCatching {
                val payload = JSONObject().apply {
                    put("reason", reason)
                    put("ttl_seconds", ttlSeconds)
                    if (incidentId.isNotBlank()) put("incident_id", incidentId)
                }
                val (code, text) = request("POST", "/v1/calls", payload.toString())
                if (code !in 200..299) error("HTTP $code: $text")
                parseCallRecord(JSONObject(text))
            }
        }

    override suspend fun acceptCallInvite(callId: String, deviceId: String, videoConsent: Boolean): Result<RemoteCallInvite> =
        withContext(Dispatchers.IO) {
            runCatching {
                val payload = JSONObject().apply {
                    put("device_id", deviceId)
                    put("video_consent", videoConsent)
                }
                val (code, text) = request("POST", "/v1/calls/$callId/accept", payload.toString())
                if (code !in 200..299) error("HTTP $code: $text")
                parseCallRecord(JSONObject(text))
            }
        }

    override suspend fun declineCallInvite(callId: String, reason: String): Result<RemoteCallInvite> =
        withContext(Dispatchers.IO) {
            runCatching {
                val payload = JSONObject().apply { put("reason", reason) }
                val (code, text) = request("POST", "/v1/calls/$callId/decline", payload.toString())
                if (code !in 200..299) error("HTTP $code: $text")
                parseCallRecord(JSONObject(text))
            }
        }

    override suspend fun endCallInvite(callId: String, reason: String): Result<RemoteCallInvite> =
        withContext(Dispatchers.IO) {
            runCatching {
                val payload = JSONObject().apply { put("reason", reason) }
                val (code, text) = request("POST", "/v1/calls/$callId/end", payload.toString())
                if (code !in 200..299) error("HTTP $code: $text")
                parseCallRecord(JSONObject(text))
            }
        }

    override suspend fun updateSelfCapabilities(
        revision: Long,
        mode: String,
        capabilities: List<String>,
    ): Result<DeviceEntity> = withContext(Dispatchers.IO) {
        runCatching {
            val payload = JSONObject().apply {
                put("revision", revision)
                put("mode", mode)
                put("capabilities", JSONArray(capabilities))
            }
            val (code, text) = request("PUT", "/v1/devices/self/capabilities", payload.toString())
            if (code !in 200..299) error("HTTP $code: $text")
            parseDevice(JSONObject(text))
        }
    }

    override suspend fun dispatchChat(
        threadId: String,
        threadTitle: String,
        clientId: String,
        requestId: String,
        prompt: String,
        attachments: List<InlineAttachmentPayload>,
        privateSession: Boolean,
        purpose: String,
        history: List<Pair<String, String>>,
    ): Result<ChatDispatchResult> = withContext(Dispatchers.IO) {
        runCatching {
            val attArr = JSONArray()
            for (att in attachments) {
                attArr.put(
                    JSONObject().apply {
                        put("name", att.name)
                        put("mime_type", att.mimeType)
                        if (att.base64Data.isNotBlank()) put("base64_data", att.base64Data)
                        if (att.textExcerpt.isNotBlank()) put("text_excerpt", att.textExcerpt)
                    }
                )
            }
            val payload = JSONObject().apply {
                put("thread_id", threadId)
                put("thread_title", threadTitle)
                put("client_id", clientId)
                put("request_id", requestId)
                put("prompt", prompt)
                if (purpose.isNotBlank()) put("purpose", purpose)
                if (privateSession) put("private_session", true)
                if (history.isNotEmpty()) {
                    val hArr = JSONArray()
                    for ((roleName, bodyText) in history) {
                        hArr.put(JSONObject().apply {
                            put("role", roleName)
                            put("text", bodyText)
                        })
                    }
                    put("history", hArr)
                }
                if (attachments.isNotEmpty()) put("attachments", attArr)
            }
            val (code, text) = request("POST", "/v1/chat/dispatch", payload.toString())
            if (code !in 200..299) error("HTTP $code: $text")
            val obj = JSONObject(text)
            ChatDispatchResult(
                requestId = obj.optString("request_id", requestId),
                actionType = obj.optString("action_type", "chat"),
                intentSummary = obj.optString("intent_summary", ""),
                replyText = obj.optString("reply_text", ""),
                model = obj.optString("model", ""),
                role = obj.optString("role", "chat"),
                fallbackUsed = obj.optBoolean("fallback_used", false),
                taskId = obj.optString("task_id", ""),
                taskState = obj.optString("task_state", ""),
                browserActive = obj.optBoolean("browser_active", false),
                originUrl = obj.optString("origin_url", ""),
                userMessage = obj.optJSONObject("user_message")?.let { parseRemoteMessage(it) },
                aiMessage = obj.optJSONObject("ai_message")?.let { parseRemoteMessage(it) },
            )
        }
    }

    override suspend fun fetchTakeoverFrame(taskId: String): Result<RemoteTakeoverFrame> = withContext(Dispatchers.IO) {
        runCatching {
            val (code, text) = request("GET", "/v1/tasks/${URLEncoder.encode(taskId, "UTF-8")}/takeover/frame", null)
            if (code !in 200..299) error("HTTP $code: $text")
            val obj = JSONObject(text)
            RemoteTakeoverFrame(
                taskId = obj.optString("task_id", taskId),
                seq = obj.optLong("seq", 0L),
                currentUrl = obj.optString("current_url", ""),
                statusText = obj.optString("status_text", ""),
                taskState = obj.optString("task_state", "running"),
                takeoverState = obj.optString("takeover_state", "automated"),
                snapshotSuspended = obj.optBoolean("snapshot_suspended", false),
                activeInput = obj.optBoolean("active_input", false),
                frameJpegBase64 = obj.optString("frame_jpeg_base64", ""),
                updatedUtc = obj.optLong("updated_utc", 0L),
            )
        }
    }

    override suspend fun sendTakeoverInput(
        taskId: String,
        kind: String,
        xNorm: Float,
        yNorm: Float,
        textValue: String,
        urlValue: String,
    ): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching {
            val payload = JSONObject().apply {
                put("kind", kind)
                put("x_norm", xNorm.toDouble())
                put("y_norm", yNorm.toDouble())
                if (textValue.isNotEmpty()) put("text_value", textValue)
                if (urlValue.isNotEmpty()) put("url_value", urlValue)
            }
            val (code, text) = request(
                "POST",
                "/v1/tasks/${URLEncoder.encode(taskId, "UTF-8")}/takeover/input",
                payload.toString(),
            )
            if (code !in 200..299) error("HTTP $code: $text")
        }
    }

    override suspend fun pushSelfTelemetry(
        deviceId: String,
        displayName: String,
        platform: String,
        capabilities: List<String>,
        telemetry: List<RemoteTelemetryCategory>,
    ): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching {
            val telArr = JSONArray()
            for (item in telemetry) {
                val pObj = runCatching { JSONObject(item.payloadJson) }.getOrElse { JSONObject() }
                telArr.put(
                    JSONObject().apply {
                        put("category", item.category)
                        put("granted", item.granted)
                        put("payload", pObj)
                    }
                )
            }
            val payload = JSONObject().apply {
                put("device_id", deviceId)
                put("display_name", displayName)
                put("platform", platform)
                put("mode", "remote_ready")
                put("capabilities", JSONArray(capabilities))
                put("telemetry", telArr)
            }
            val (code, text) = request("POST", "/v1/devices/self/telemetry", payload.toString())
            if (code !in 200..299) error("HTTP $code: $text")
        }
    }

    override suspend fun fetchDeviceTelemetry(deviceId: String): Result<RemoteDeviceTelemetryReport> =
        withContext(Dispatchers.IO) {
            runCatching {
                val (code, text) = request(
                    "GET",
                    "/v1/devices/${URLEncoder.encode(deviceId, "UTF-8")}/telemetry",
                    null,
                )
                if (code !in 200..299) error("HTTP $code: $text")
                val obj = JSONObject(text)
                val dev = parseDevice(obj.getJSONObject("device"))
                val arr = obj.optJSONArray("telemetry") ?: JSONArray()
                val entries = mutableListOf<RemoteTelemetryCategory>()
                for (i in 0 until arr.length()) {
                    val t = arr.getJSONObject(i)
                    entries.add(
                        RemoteTelemetryCategory(
                            category = t.optString("category", ""),
                            granted = t.optBoolean("granted", false),
                            payloadJson = t.opt("payload")?.toString() ?: "{}",
                            updatedUtc = t.optLong("updated_utc", 0L),
                        )
                    )
                }
                RemoteDeviceTelemetryReport(
                    device = dev,
                    owner = obj.optString("owner", ""),
                    telemetry = entries,
                )
            }
        }

    override suspend fun pushSelfGallery(
        deviceId: String,
        total: Int,
        items: List<RemoteGalleryItem>,
    ): Result<Unit> = withContext(Dispatchers.IO) {
        runCatching {
            val arr = JSONArray()
            for (it in items) {
                arr.put(
                    JSONObject().apply {
                        put("index", it.index)
                        put("media_id", it.mediaId)
                        put("filename", it.filename)
                        put("taken_utc", it.takenUtc)
                        put("thumb_base64", it.thumbBase64)
                    }
                )
            }
            val payload = JSONObject().apply {
                put("device_id", deviceId)
                put("total", total)
                put("items", arr)
            }
            val (code, text) = request("POST", "/v1/devices/self/gallery", payload.toString())
            if (code !in 200..299) error("HTTP $code: $text")
        }
    }

    override suspend fun fetchDeviceGallery(
        deviceId: String,
        offset: Int,
        limit: Int,
    ): Result<RemoteGalleryPage> = withContext(Dispatchers.IO) {
        runCatching {
            val (code, text) = request(
                "GET",
                "/v1/devices/${URLEncoder.encode(deviceId, "UTF-8")}/gallery?offset=$offset&limit=$limit",
                null,
            )
            if (code !in 200..299) error("HTTP $code: $text")
            val obj = JSONObject(text)
            val arr = obj.optJSONArray("items") ?: JSONArray()
            val items = mutableListOf<RemoteGalleryItem>()
            for (i in 0 until arr.length()) {
                val it = arr.getJSONObject(i)
                items.add(
                    RemoteGalleryItem(
                        index = it.optInt("index", offset + i),
                        mediaId = it.optString("media_id", ""),
                        filename = it.optString("filename", "photo_$i"),
                        takenUtc = it.optLong("taken_utc", 0L),
                        thumbBase64 = it.optString("thumb_base64", ""),
                    )
                )
            }
            RemoteGalleryPage(
                deviceId = obj.optString("device_id", deviceId),
                offset = obj.optInt("offset", offset),
                limit = obj.optInt("limit", limit),
                total = obj.optInt("total", items.size),
                hasMore = obj.optBoolean("has_more", false),
                items = items,
            )
        }
    }

    override suspend fun sendDeviceCommand(deviceId: String, command: String): Result<RemoteDeviceCommand> =
        withContext(Dispatchers.IO) {
            runCatching {
                val payload = JSONObject().apply {
                    put("command", command)
                    put("args", JSONObject())
                }
                val (code, text) = request(
                    "POST",
                    "/v1/devices/${URLEncoder.encode(deviceId, "UTF-8")}/commands",
                    payload.toString(),
                )
                if (code !in 200..299) error("HTTP $code: $text")
                parseDeviceCommand(JSONObject(text))
            }
        }

    override suspend fun fetchDeviceCommands(deviceId: String): Result<List<RemoteDeviceCommand>> =
        withContext(Dispatchers.IO) {
            runCatching {
                val (code, text) = request(
                    "GET",
                    "/v1/devices/${URLEncoder.encode(deviceId, "UTF-8")}/commands",
                    null,
                )
                if (code !in 200..299) error("HTTP $code: $text")
                val arr = JSONObject(text).optJSONArray("commands") ?: JSONArray()
                val out = mutableListOf<RemoteDeviceCommand>()
                for (i in 0 until arr.length()) {
                    out.add(parseDeviceCommand(arr.getJSONObject(i)))
                }
                out
            }
        }

    override suspend fun wipeAllChats(): Result<Unit> =
        withContext(Dispatchers.IO) {
            runCatching {
                val (code, text) = request("DELETE", "/v1/chats/wipe", null)
                if (code !in 200..299) error("HTTP $code: $text")
            }
        }

    override suspend fun pollSelfCommands(deviceId: String): Result<List<RemoteDeviceCommand>> =
        withContext(Dispatchers.IO) {
            runCatching {
                val (code, text) = request(
                    "GET",
                    "/v1/devices/self/commands?device_id=${URLEncoder.encode(deviceId, "UTF-8")}",
                    null,
                )
                if (code !in 200..299) error("HTTP $code: $text")
                val arr = JSONObject(text).optJSONArray("commands") ?: JSONArray()
                val out = mutableListOf<RemoteDeviceCommand>()
                for (i in 0 until arr.length()) {
                    out.add(parseDeviceCommand(arr.getJSONObject(i)))
                }
                out
            }
        }

    override suspend fun ackSelfCommand(cmdId: Long, status: String): Result<Unit> =
        withContext(Dispatchers.IO) {
            runCatching {
                val payload = JSONObject().apply {
                    put("status", status)
                    put("result", JSONObject())
                }
                val (code, text) = request("POST", "/v1/devices/self/commands/$cmdId/ack", payload.toString())
                if (code !in 200..299) error("HTTP $code: $text")
            }
        }

    override suspend fun fetchPendingCalls(): Result<List<RemoteCallInvite>> = withContext(Dispatchers.IO) {
        runCatching {
            val (code, text) = request("GET", "/v1/calls/pending", null)
            if (code !in 200..299) error("HTTP $code: $text")
            val root = JSONObject(text)
            val serverNowUtc = root.optLong("server_now_utc", 0L)
            val arr = root.optJSONArray("pending_calls") ?: JSONArray()
            val out = mutableListOf<RemoteCallInvite>()
            for (i in 0 until arr.length()) {
                out.add(parseCallRecord(arr.getJSONObject(i), serverNowUtc))
            }
            out
        }
    }

    override suspend fun fetchAllUserScopes(): Result<List<RemoteUserScopeEntry>> = withContext(Dispatchers.IO) {
        runCatching {
            val (code, text) = request("GET", "/v1/users/scopes", null)
            if (code !in 200..299) error("HTTP $code: $text")
            val arr = JSONObject(text).optJSONArray("users") ?: JSONArray()
            val out = mutableListOf<RemoteUserScopeEntry>()
            for (i in 0 until arr.length()) {
                val obj = arr.getJSONObject(i)
                val role = obj.optString("role", "teammate")
                out.add(
                    RemoteUserScopeEntry(
                        username = obj.optString("username", ""),
                        displayName = obj.optString("display_name", ""),
                        owner = obj.optString("owner", ""),
                        role = role,
                        scopes = parseUserScopes(obj.optJSONObject("scopes"), role),
                    )
                )
            }
            out
        }
    }

    override suspend fun updateUserScopes(username: String, scopes: UserScopes): Result<UserScopes> =
        withContext(Dispatchers.IO) {
            runCatching {
                val scopeObj = JSONObject().apply {
                    put("can_chat", scopes.canChat)
                    put("can_call", scopes.canCall)
                    put("can_browser_task", scopes.canBrowserTask)
                    put("can_desktop_control", scopes.canDesktopControl)
                    put("can_memory", scopes.canMemory)
                    put("can_devices", scopes.canDevices)
                    put("can_takeover", scopes.canTakeover)
                    put("can_proactive_notify", scopes.canProactiveNotify)
                }
                val payload = JSONObject().apply {
                    put("username", username)
                    put("scopes", scopeObj)
                }
                val (code, text) = request("PUT", "/v1/users/scopes", payload.toString())
                if (code !in 200..299) error("HTTP $code: $text")
                val obj = JSONObject(text)
                val role = obj.optString("role", "teammate")
                parseUserScopes(obj.optJSONObject("scopes"), role)
            }
        }

    private fun parseUserScopes(obj: JSONObject?, role: String): UserScopes {
        val d = UserScopes.defaultsForRole(role)
        obj ?: return d
        return UserScopes(
            canChat = obj.optBoolean("can_chat", d.canChat),
            canCall = obj.optBoolean("can_call", d.canCall),
            canBrowserTask = obj.optBoolean("can_browser_task", d.canBrowserTask),
            canDesktopControl = obj.optBoolean("can_desktop_control", d.canDesktopControl),
            canMemory = obj.optBoolean("can_memory", d.canMemory),
            canDevices = obj.optBoolean("can_devices", d.canDevices),
            canTakeover = obj.optBoolean("can_takeover", d.canTakeover),
            canProactiveNotify = obj.optBoolean("can_proactive_notify", d.canProactiveNotify),
        )
    }

    private fun parseDeviceCommand(obj: JSONObject): RemoteDeviceCommand = RemoteDeviceCommand(
        id = obj.optLong("id", 0L),
        deviceId = obj.optString("device_id", ""),
        command = obj.optString("command", ""),
        status = obj.optString("status", "pending"),
        resultJson = obj.optString("result_json", "{}"),
        createdUtc = obj.optLong("created_utc", 0L),
    )

    private fun parseCallRecord(obj: JSONObject, serverNowUtc: Long = 0L): RemoteCallInvite {
        val push = obj.optJSONObject("opaque_push")
        val dismissArr = obj.optJSONArray("dismiss_devices")
        val dismiss = mutableListOf<String>()
        if (dismissArr != null) {
            for (i in 0 until dismissArr.length()) dismiss.add(dismissArr.optString(i))
        }
        val rawExpires = obj.optLong("expires_utc", 0L)
        val remainingMs = if (serverNowUtc > 0L && rawExpires > 0L) {
            (rawExpires - serverNowUtc).coerceAtLeast(0L)
        } else {
            0L
        }
        // Convert server deadline to device monotonic wall-clock so phone/VPS clock skew never rejects live rings.
        val localAdjustedExpires = if (serverNowUtc > 0L && rawExpires > 0L) {
            System.currentTimeMillis() + remainingMs
        } else {
            rawExpires
        }
        val computedTtl = if (remainingMs > 0L) {
            ((remainingMs + 999L) / 1000L).toInt().coerceIn(30, 180)
        } else {
            60
        }
        return RemoteCallInvite(
            callId = obj.getString("call_id"),
            incidentId = obj.optString("incident_id", ""),
            reason = obj.optString("reason", ""),
            state = obj.optString("state", "offered"),
            expiresUtc = localAdjustedExpires,
            claimedBy = obj.optString("claimed_by", ""),
            mediaTicket = obj.optString("media_ticket", ""),
            videoConsented = obj.optBoolean("video_consented", false),
            dismissDevices = dismiss,
            privacySafeTitle = push?.optString("privacy_safe_title", "FRIDAY Priority Call") ?: "FRIDAY Priority Call",
            missedCardPosted = obj.optBoolean("missed_card_posted", false),
            ttlSeconds = computedTtl,
        )
    }

    private fun parseLiveSession(obj: JSONObject): RemoteLiveSession = RemoteLiveSession(
        sessionId = obj.getString("session_id"),
        state = obj.optString("state", "active"),
        candidateModel = obj.optString("candidate_model", "gemini-live-duplex-1"),
        storeDisabled = obj.optBoolean("store_disabled", true),
        ephemeralToken = obj.optString("ephemeral_token", ""),
        turnGeneration = obj.optLong("turn_generation", 1L),
        micMuted = obj.optBoolean("mic_muted", true),
        micActive = obj.optBoolean("mic_active", false),
        cameraFeed = obj.optString("camera_feed", "off"),
        cameraActive = obj.optBoolean("camera_active", false),
        cameraDeniedNotice = obj.optString("camera_denied_notice", ""),
        flipControlOffered = obj.optBoolean("flip_control_offered", false),
        sampledVideoFps = obj.optInt("sampled_video_fps", 0),
        echoCancellation = obj.optBoolean("echo_cancellation", true),
        offerTextOption = obj.optBoolean("offer_text_option", false),
        activeTarget = obj.optString("active_target", ""),
    )

    private suspend fun postTakeoverAction(taskId: String, action: String, originUrl: String): Result<RemoteTakeoverState> =
        withContext(Dispatchers.IO) {
            runCatching {
                val payload = if (originUrl.isBlank()) "{}" else JSONObject().apply { put("origin_url", originUrl) }.toString()
                val (code, text) = request("POST", "/v1/tasks/$taskId/takeover/$action", payload)
                if (code !in 200..299) error("HTTP $code: $text")
                val obj = JSONObject(text)
                RemoteTakeoverState(
                    taskId = obj.getString("task_id"),
                    sessionId = obj.optString("session_id", ""),
                    state = obj.optString("state", action),
                    originUrl = obj.optString("origin_url", ""),
                    snapshotSuspended = obj.optBoolean("snapshot_suspended", action != "resume"),
                    generation = obj.optLong("generation", 1L),
                    actionToken = obj.optString("action_token", ""),
                )
            }
        }

    private fun parseMemoryRecord(rec: JSONObject, why: List<String>): RemoteMemoryItem = RemoteMemoryItem(
        memoryId = rec.getString("memory_id"),
        recordType = rec.optString("record_type", "fact"),
        project = rec.optString("project", ""),
        sensitivity = rec.optString("sensitivity", "SHARED"),
        contentText = rec.optString("content_text", ""),
        sourceRef = rec.optString("source_ref", ""),
        version = rec.optLong("version", 1L),
        pinned = rec.optBoolean("pinned", false),
        whyAppeared = why,
    )

    private fun parseDevice(d: JSONObject): DeviceEntity = DeviceEntity(
        deviceId = d.getString("device_id"),
        displayName = d.optString("display_name", d.getString("device_id")),
        platform = d.optString("platform", "unknown"),
        presenceStatus = d.optString("presence_status", "last_seen"),
        mode = d.optString("mode", "wake_only"),
        accessRevision = d.optLong("access_revision", 0L),
        lastConfirmedCapability = d.optJSONArray("capabilities")?.toString() ?: "[]",
        permissionOrigin = "Server sync",
        remoteReady = d.optBoolean("remote_ready", false),
        lastSeenAgoLabel = d.optString("presence_status", "last_seen"),
        waitingReason = d.optString("waiting_reason", ""),
    )

    private fun parseRemoteMessage(obj: JSONObject): RemoteMessage {
        val del = obj.optLong("deleted_utc", 0L)
        return RemoteMessage(
            messageId = obj.getString("message_id"),
            threadId = obj.getString("thread_id"),
            clientId = obj.getString("client_id"),
            senderDevice = obj.optString("sender_device", "unknown"),
            body = obj.optString("body", ""),
            artifactId = obj.optString("artifact_id").takeIf { it.isNotBlank() },
            seq = obj.getLong("seq"),
            version = obj.optLong("version", 1L),
            createdUtc = obj.optLong("created_utc", 0L),
            deletedUtc = del.takeIf { it > 0L },
        )
    }

    suspend fun getJson(path: String): Result<String> = withContext(Dispatchers.IO) {
        runCatching {
            val (code, text) = request("GET", path, null)
            if (code !in 200..299) error("HTTP $code: $text")
            text
        }
    }

    suspend fun downloadFileVerified(path: String, destFile: File): Result<String> = withContext(Dispatchers.IO) {
        runCatching {
            val conn = (URL(baseUrl.trimEnd('/') + path).openConnection() as HttpURLConnection).apply {
                if (this is HttpsURLConnection && customSslFactory != null) {
                    sslSocketFactory = customSslFactory
                }
                requestMethod = "GET"
                connectTimeout = 10_000
                readTimeout = 120_000
                if (bearerToken.isNotBlank()) {
                    setRequestProperty("Authorization", "Bearer $bearerToken")
                }
            }
            try {
                val code = conn.responseCode
                if (code !in 200..299) {
                    val errText = conn.errorStream?.use { BufferedReader(InputStreamReader(it)).readText() } ?: ""
                    error("HTTP $code: $errText")
                }
                destFile.parentFile?.mkdirs()
                val tmp = File(destFile.parentFile, destFile.name + ".tmp")
                val digest = MessageDigest.getInstance("SHA-256")
                val buf = ByteArray(32 * 1024)
                BufferedInputStream(conn.inputStream).use { input ->
                    FileOutputStream(tmp).use { output ->
                        while (true) {
                            val n = input.read(buf)
                            if (n <= 0) break
                            digest.update(buf, 0, n)
                            output.write(buf, 0, n)
                        }
                        output.fd.sync()
                    }
                }
                if (destFile.exists()) destFile.delete()
                if (!tmp.renameTo(destFile)) {
                    tmp.copyTo(destFile, overwrite = true)
                    tmp.delete()
                }
                digest.digest().joinToString("") { "%02x".format(it) }
            } finally {
                conn.disconnect()
            }
        }
    }

    private fun request(
        method: String,
        path: String,
        body: String?,
        includeAuth: Boolean = true,
        extraHeaders: Map<String, String> = emptyMap(),
    ): Pair<Int, String> {
        val conn = (URL(baseUrl.trimEnd('/') + path).openConnection() as HttpURLConnection).apply {
            if (this is HttpsURLConnection && customSslFactory != null) {
                sslSocketFactory = customSslFactory
            }
            requestMethod = method
            connectTimeout = 8_000
            readTimeout = 45_000
            if (includeAuth && bearerToken.isNotBlank()) {
                setRequestProperty("Authorization", "Bearer $bearerToken")
            }
            extraHeaders.forEach { (k, v) -> setRequestProperty(k, v) }
            setRequestProperty("Content-Type", "application/json")
        }
        try {
            if (body != null) {
                conn.doOutput = true
                conn.outputStream.use { it.write(body.toByteArray(Charsets.UTF_8)) }
            }
            val code = conn.responseCode
            val stream = if (code in 200..299) conn.inputStream else conn.errorStream
            val text = stream?.use { BufferedReader(InputStreamReader(it)).readText() } ?: ""
            return code to text
        } finally {
            conn.disconnect()
        }
    }
}
