package com.ajay.friday.update

import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.PackageInstaller
import android.net.Uri
import android.os.Build
import android.provider.Settings
import android.util.Log
import com.ajay.friday.BuildConfig
import com.ajay.friday.data.AdminSession
import com.ajay.friday.sync.HttpCoordinatorTransport
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import org.json.JSONObject
import java.io.File
import java.io.FileInputStream
import java.security.MessageDigest

data class RuntimeOtaConfig(
    val version: Long = 1L,
    val assistantGreeting: String = "How can I help you?",
    val teammateGreeting: String = "I am FRIDAY, Ajay's personal assistant. If you have access to me, it means you are very special to Ajay.",
    val bannerText: String = "",
    val lastCommitSha: String = "",
)

data class OtaApkMeta(
    val versionCode: Int,
    val versionName: String,
    val sha256: String,
    val downloadPath: String,
    val releaseNotes: String = "",
)

sealed class OtaUiState {
    data object Idle : OtaUiState()
    data class Available(val meta: OtaApkMeta) : OtaUiState()
    data class Downloading(val meta: OtaApkMeta) : OtaUiState()
    data class ReadyToInstall(val meta: OtaApkMeta, val apkFile: File) : OtaUiState()
    data class NeedsInstallPermission(val meta: OtaApkMeta, val apkFile: File) : OtaUiState()
    data class Installing(val meta: OtaApkMeta) : OtaUiState()
    data class Failed(val meta: OtaApkMeta, val message: String) : OtaUiState()
}

class ApkInstallStatusReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val status = intent.getIntExtra(PackageInstaller.EXTRA_STATUS, -1)
        val msg = intent.getStringExtra(PackageInstaller.EXTRA_STATUS_MESSAGE).orEmpty()
        when (status) {
            PackageInstaller.STATUS_PENDING_USER_ACTION -> {
                @Suppress("DEPRECATION")
                val confirmIntent = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                    intent.getParcelableExtra(Intent.EXTRA_INTENT, Intent::class.java)
                } else {
                    intent.getParcelableExtra(Intent.EXTRA_INTENT)
                }
                if (confirmIntent != null) {
                    confirmIntent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                    runCatching { context.startActivity(confirmIntent) }
                        .onFailure { err ->
                            AutoUpdateManager.onInstallResult(
                                context = context,
                                succeeded = false,
                                message = err.message ?: "Unable to open installer prompt.",
                            )
                        }
                }
            }
            PackageInstaller.STATUS_SUCCESS -> {
                Log.i("FridayOTA", "APK update succeeded: $msg")
                AutoUpdateManager.onInstallResult(context = context, succeeded = true, message = msg)
            }
            else -> {
                Log.w("FridayOTA", "PackageInstaller status=$status msg=$msg")
                val readable = when (status) {
                    PackageInstaller.STATUS_FAILURE_ABORTED -> "Install cancelled. Tap Install Now to retry."
                    PackageInstaller.STATUS_FAILURE_CONFLICT -> "App signature mismatch with installed version."
                    PackageInstaller.STATUS_FAILURE_STORAGE -> "Not enough storage space to install update."
                    else -> msg.ifBlank { "Install did not complete (code $status)." }
                }
                AutoUpdateManager.onInstallResult(context = context, succeeded = false, message = readable)
            }
        }
    }
}

object AutoUpdateManager {
    private const val TAG = "FridayOTA"
    private const val PREFS = "friday_runtime_ota"
    private const val KEY_RUNTIME_VERSION = "runtime_version"
    private const val KEY_ASSISTANT_GREETING = "assistant_greeting"
    private const val KEY_TEAMMATE_GREETING = "teammate_greeting"
    private const val KEY_BANNER = "banner_text"
    private const val KEY_LAST_COMMIT = "last_commit_sha"
    private const val KEY_INSTALLED_SHA = "installed_sha256"
    private const val KEY_PENDING_SHA = "pending_sha256"
    private const val KEY_PENDING_CODE = "pending_version_code"
    private const val CACHE_APK_NAME = "friday_ota_update.apk"

    private val updateMutex = Mutex()
    private val _uiState = MutableStateFlow<OtaUiState>(OtaUiState.Idle)
    val uiState: StateFlow<OtaUiState> = _uiState

    @Volatile
    private var dismissedVersionCode: Int? = null

    fun cacheFile(context: Context): File = File(context.applicationContext.cacheDir, CACHE_APK_NAME)

    fun loadRuntimeConfig(context: Context): RuntimeOtaConfig {
        val p = context.applicationContext.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        return RuntimeOtaConfig(
            version = p.getLong(KEY_RUNTIME_VERSION, 1L),
            assistantGreeting = p.getString(KEY_ASSISTANT_GREETING, "How can I help you?") ?: "How can I help you?",
            teammateGreeting = p.getString(
                KEY_TEAMMATE_GREETING,
                "I am FRIDAY, Ajay's personal assistant. If you have access to me, it means you are very special to Ajay.",
            ) ?: "I am FRIDAY, Ajay's personal assistant.",
            bannerText = p.getString(KEY_BANNER, "") ?: "",
            lastCommitSha = p.getString(KEY_LAST_COMMIT, "") ?: "",
        )
    }

    internal fun parseLatestApkMeta(
        rawJson: String,
        flavor: String,
        currentVersionCode: Int,
    ): OtaApkMeta? {
        val obj = runCatching { JSONObject(rawJson) }.getOrNull() ?: return null
        if (!obj.optBoolean("available", false)) return null
        val remoteCode = obj.optInt("version_code", 0)
        val remoteSha = obj.optString("sha256", "").lowercase().trim()
        if (remoteCode <= currentVersionCode || remoteSha.length < 32) return null
        val remoteName = obj.optString("version_name", "0.9.$remoteCode").ifBlank { "0.9.$remoteCode" }
        val downloadPath = obj.optString("download_path", "/v1/updates/apk/download/$flavor")
            .ifBlank { "/v1/updates/apk/download/$flavor" }
        val notes = obj.optString("release_notes", "").trim()
        return OtaApkMeta(
            versionCode = remoteCode,
            versionName = remoteName,
            sha256 = remoteSha,
            downloadPath = downloadPath,
            releaseNotes = notes,
        )
    }

    internal fun fileMatchesSha256(file: File, expectedSha: String): Boolean {
        if (!file.isFile || file.length() <= 0L || expectedSha.length < 32) return false
        val digest = MessageDigest.getInstance("SHA-256")
        FileInputStream(file).use { input ->
            val buf = ByteArray(64 * 1024)
            while (true) {
                val read = input.read(buf)
                if (read <= 0) break
                digest.update(buf, 0, read)
            }
        }
        val actual = digest.digest().joinToString("") { "%02x".format(it) }
        return actual.equals(expectedSha.trim(), ignoreCase = true)
    }

    fun dismissBanner(versionCode: Int) {
        dismissedVersionCode = versionCode
        _uiState.value = OtaUiState.Idle
    }

    /** Backwards-compatible entry point for periodic checks. */
    suspend fun checkAndApplyUpdates(
        context: Context,
        session: AdminSession,
        onRuntimeUpdated: (RuntimeOtaConfig) -> Unit = {},
    ) = checkForUpdates(context, session, onRuntimeUpdated)

    suspend fun checkForUpdates(
        context: Context,
        session: AdminSession,
        onRuntimeUpdated: (RuntimeOtaConfig) -> Unit = {},
    ) = withContext(Dispatchers.IO) {
        if (session.coordinatorUrl.isBlank() || session.accessToken.isBlank()) return@withContext
        updateMutex.withLock {
            val appCtx = context.applicationContext
            val transport = HttpCoordinatorTransport(
                baseUrl = session.coordinatorUrl,
                bearerToken = session.accessToken,
                appContext = appCtx,
            )

            // 1. Silent runtime OTA (greetings, banners, flags - zero restart required)
            transport.getJson("/v1/updates/runtime").onSuccess { raw ->
                runCatching {
                    val obj = JSONObject(raw)
                    val cfg = RuntimeOtaConfig(
                        version = obj.optLong("version", 1L),
                        assistantGreeting = obj.optString("assistant_greeting", "How can I help you?"),
                        teammateGreeting = obj.optString("teammate_greeting", "I am FRIDAY, Ajay's personal assistant."),
                        bannerText = obj.optString("banner_text", ""),
                        lastCommitSha = obj.optString("last_commit_sha", ""),
                    )
                    val prefs = appCtx.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
                    val prevVersion = prefs.getLong(KEY_RUNTIME_VERSION, 0L)
                    prefs.edit()
                        .putLong(KEY_RUNTIME_VERSION, cfg.version)
                        .putString(KEY_ASSISTANT_GREETING, cfg.assistantGreeting)
                        .putString(KEY_TEAMMATE_GREETING, cfg.teammateGreeting)
                        .putString(KEY_BANNER, cfg.bannerText)
                        .putString(KEY_LAST_COMMIT, cfg.lastCommitSha)
                        .apply()
                    if (cfg.version != prevVersion) {
                        withContext(Dispatchers.Main) { onRuntimeUpdated(cfg) }
                    }
                }
            }

            // 2. Check for newer APK and surface in-app Update Card (Download -> Permission -> Install)
            val flavor = if (BuildConfig.IS_TEAMMATE_APP) "teammate" else "admin"
            transport.getJson("/v1/updates/apk/latest?flavor=$flavor").onSuccess { raw ->
                val meta = parseLatestApkMeta(raw, flavor, BuildConfig.VERSION_CODE)
                val apkFile = cacheFile(appCtx)
                if (meta == null) {
                    if (apkFile.exists()) apkFile.delete()
                    if (_uiState.value !is OtaUiState.Idle) {
                        _uiState.value = OtaUiState.Idle
                    }
                    return@onSuccess
                }
                if (dismissedVersionCode == meta.versionCode) {
                    return@onSuccess
                }
                val prefs = appCtx.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
                val alreadyInstalledSha = prefs.getString(KEY_INSTALLED_SHA, "").orEmpty()
                if (alreadyInstalledSha.equals(meta.sha256, ignoreCase = true) && BuildConfig.VERSION_CODE >= meta.versionCode) {
                    return@onSuccess
                }
                // Don't clobber active download or install progress.
                when (val cur = _uiState.value) {
                    is OtaUiState.Downloading,
                    is OtaUiState.Installing,
                    is OtaUiState.NeedsInstallPermission -> if (curMetaVersion(cur) == meta.versionCode) return@onSuccess
                    else -> Unit
                }
                if (fileMatchesSha256(apkFile, meta.sha256)) {
                    _uiState.value = OtaUiState.ReadyToInstall(meta, apkFile)
                } else {
                    if (apkFile.exists()) apkFile.delete()
                    _uiState.value = OtaUiState.Available(meta)
                }
            }.onFailure { err ->
                Log.w(TAG, "APK update check failed: ${err.message}")
            }
        }
    }

    suspend fun downloadUpdate(
        context: Context,
        session: AdminSession,
        meta: OtaApkMeta,
    ) = withContext(Dispatchers.IO) {
        if (session.coordinatorUrl.isBlank() || session.accessToken.isBlank()) {
            _uiState.value = OtaUiState.Failed(meta, "Sign in again to download updates.")
            return@withContext
        }
        updateMutex.withLock {
            val appCtx = context.applicationContext
            dismissedVersionCode = null
            _uiState.value = OtaUiState.Downloading(meta)
            val apkFile = cacheFile(appCtx)
            if (apkFile.exists()) apkFile.delete()
            val transport = HttpCoordinatorTransport(
                baseUrl = session.coordinatorUrl,
                bearerToken = session.accessToken,
                appContext = appCtx,
            )
            val dlRes = transport.downloadFileVerified(meta.downloadPath, apkFile)
            val actualSha = dlRes.getOrNull()?.lowercase().orEmpty()
            if (dlRes.isFailure || !apkFile.exists() || !actualSha.equals(meta.sha256, ignoreCase = true)) {
                apkFile.delete()
                val errText = dlRes.exceptionOrNull()?.message
                    ?: if (actualSha.isNotBlank()) "Downloaded file checksum mismatch." else "Download failed."
                Log.w(TAG, "OTA download failed: expected=${meta.sha256} actual=$actualSha err=$errText")
                _uiState.value = OtaUiState.Failed(meta, errText)
                return@withLock
            }
            _uiState.value = OtaUiState.ReadyToInstall(meta, apkFile)
        }
    }

    fun installDownloadedUpdate(
        context: Context,
        meta: OtaApkMeta,
        apkFile: File,
    ) {
        val appCtx = context.applicationContext
        if (!apkFile.isFile || !fileMatchesSha256(apkFile, meta.sha256)) {
            apkFile.delete()
            _uiState.value = OtaUiState.Available(meta)
            return
        }
        if (!appCtx.packageManager.canRequestPackageInstalls()) {
            _uiState.value = OtaUiState.NeedsInstallPermission(meta, apkFile)
            openUnknownSourcesSettings(appCtx)
            return
        }
        // Record pending SHA only; promote to KEY_INSTALLED_SHA strictly on STATUS_SUCCESS.
        appCtx.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit()
            .putString(KEY_PENDING_SHA, meta.sha256)
            .putInt(KEY_PENDING_CODE, meta.versionCode)
            .apply()
        _uiState.value = OtaUiState.Installing(meta)
        runCatching {
            installApkViaPackageInstaller(appCtx, apkFile, meta.versionCode)
        }.onFailure { err ->
            Log.w(TAG, "PackageInstaller commit failed: ${err.message}")
            onInstallResult(appCtx, succeeded = false, message = err.message ?: "Unable to start installer.")
        }
    }

    /** Automatically resumes installation when the user returns from Settings after enabling permission. */
    fun onAppResumed(context: Context) {
        val appCtx = context.applicationContext
        val cur = _uiState.value
        if (cur is OtaUiState.NeedsInstallPermission && appCtx.packageManager.canRequestPackageInstalls()) {
            installDownloadedUpdate(appCtx, cur.meta, cur.apkFile)
        }
    }

    internal fun onInstallResult(context: Context, succeeded: Boolean, message: String) {
        val appCtx = context.applicationContext
        val prefs = appCtx.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
        val pendingSha = prefs.getString(KEY_PENDING_SHA, "").orEmpty()
        val cur = _uiState.value
        if (succeeded) {
            val edit = prefs.edit().remove(KEY_PENDING_SHA).remove(KEY_PENDING_CODE)
            if (pendingSha.isNotBlank()) {
                edit.putString(KEY_INSTALLED_SHA, pendingSha)
            }
            edit.apply()
            cacheFile(appCtx).delete()
            dismissedVersionCode = null
            _uiState.value = OtaUiState.Idle
        } else {
            prefs.edit().remove(KEY_PENDING_SHA).remove(KEY_PENDING_CODE).apply()
            val meta = currentMeta(cur)
            val apk = cacheFile(appCtx)
            if (meta != null && apk.isFile) {
                _uiState.value = OtaUiState.Failed(meta, message.ifBlank { "Install cancelled." })
            } else {
                _uiState.value = OtaUiState.Idle
            }
        }
    }

    internal fun setStateForTest(state: OtaUiState) {
        _uiState.value = state
    }

    private fun openUnknownSourcesSettings(context: Context) {
        val intent = Intent(
            Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
            Uri.parse("package:${context.packageName}"),
        ).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        runCatching { context.startActivity(intent) }
    }

    private fun curMetaVersion(state: OtaUiState): Int? = currentMeta(state)?.versionCode

    private fun currentMeta(state: OtaUiState): OtaApkMeta? = when (state) {
        is OtaUiState.Available -> state.meta
        is OtaUiState.Downloading -> state.meta
        is OtaUiState.ReadyToInstall -> state.meta
        is OtaUiState.NeedsInstallPermission -> state.meta
        is OtaUiState.Installing -> state.meta
        is OtaUiState.Failed -> state.meta
        OtaUiState.Idle -> null
    }

    private fun installApkViaPackageInstaller(context: Context, apkFile: File, versionCode: Int) {
        val installer = context.packageManager.packageInstaller
        val params = PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL).apply {
            setAppPackageName(context.packageName)
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                setRequireUserAction(PackageInstaller.SessionParams.USER_ACTION_NOT_REQUIRED)
            }
        }
        val sessionId = installer.createSession(params)
        installer.openSession(sessionId).use { session ->
            FileInputStream(apkFile).use { input ->
                session.openWrite("friday_ota_$versionCode.apk", 0, apkFile.length()).use { out ->
                    input.copyTo(out, bufferSize = 64 * 1024)
                    session.fsync(out)
                }
            }
            val callbackIntent = Intent(context, ApkInstallStatusReceiver::class.java).apply {
                action = "${context.packageName}.OTA_INSTALL_STATUS"
            }
            val piFlags = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_MUTABLE
            } else {
                PendingIntent.FLAG_UPDATE_CURRENT
            }
            val pending = PendingIntent.getBroadcast(context, sessionId, callbackIntent, piFlags)
            session.commit(pending.intentSender)
        }
    }
}
