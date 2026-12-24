package com.ajay.friday.sync

import com.ajay.friday.data.DeviceEntity
import com.ajay.friday.data.TaskEntity
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import org.json.JSONArray
import org.json.JSONObject
import java.io.BufferedReader
import java.io.InputStreamReader
import java.net.HttpURLConnection
import java.net.URL
import java.net.URLEncoder

/**
 * Real HTTP/HTTPS transport to the Go `fridayd` coordinator using standard HttpURLConnection.
 * Used with TLS in staging or `http://127.0.0.1:18080` over `adb reverse` in local USB debug tests.
 */
class HttpCoordinatorTransport(
    private val baseUrl: String,
    private val bearerToken: String = "",
) : CoordinatorTransport {
    override val isSimulated: Boolean = false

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
            RemoteAuthSession(
                owner = obj.getString("owner"),
                displayName = obj.optString("display_name", obj.getString("owner")),
                username = obj.optString("username", obj.getString("owner")),
                role = obj.optString("role", "admin"),
                accessToken = obj.getString("access_token"),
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

    private fun request(method: String, path: String, body: String?, includeAuth: Boolean = true): Pair<Int, String> {
        val conn = (URL(baseUrl.trimEnd('/') + path).openConnection() as HttpURLConnection).apply {
            requestMethod = method
            connectTimeout = 8_000
            readTimeout = 45_000
            if (includeAuth && bearerToken.isNotBlank()) {
                setRequestProperty("Authorization", "Bearer $bearerToken")
            }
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
