package com.ajay.friday.update

import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.PackageInstaller
import android.os.Build
import android.util.Log
import com.ajay.friday.BuildConfig
import com.ajay.friday.data.AdminSession
import com.ajay.friday.sync.HttpCoordinatorTransport
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import org.json.JSONObject
import java.io.File
import java.io.FileInputStream
import java.util.concurrent.ConcurrentHashMap

data class RuntimeOtaConfig(
    val version: Long = 1L,
    val assistantGreeting: String = "How can I help you?",
    val teammateGreeting: String = "I am FRIDAY, Ajay's personal assistant. If you have access to me, it means you are very special to Ajay.",
    val bannerText: String = "",
    val lastCommitSha: String = "",
)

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
                }
            }
            PackageInstaller.STATUS_SUCCESS -> {
                Log.i("FridayOTA", "Silent APK update succeeded: $msg")
                File(context.cacheDir, "friday_ota_update.apk").delete()
            }
            else -> {
                Log.w("FridayOTA", "PackageInstaller status=$status msg=$msg")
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

    private val updateMutex = Mutex()
    private val failedAttempts = ConcurrentHashMap<String, Int>()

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

    suspend fun checkAndApplyUpdates(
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

            // 2. Automated APK OTA check + SHA-256 verified silent install
            val flavor = if (BuildConfig.IS_TEAMMATE_APP) "teammate" else "admin"
            transport.getJson("/v1/updates/apk/latest?flavor=$flavor").onSuccess { raw ->
                runCatching {
                    val obj = JSONObject(raw)
                    if (!obj.optBoolean("available", false)) return@runCatching
                    val remoteCode = obj.optInt("version_code", 0)
                    val remoteSha = obj.optString("sha256", "").lowercase().trim()
                    val downloadPath = obj.optString("download_path", "/v1/updates/apk/download/$flavor")
                    if (remoteCode <= BuildConfig.VERSION_CODE || remoteSha.length < 32) {
                        return@runCatching
                    }
                    val prefs = appCtx.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
                    if (prefs.getString(KEY_INSTALLED_SHA, "") == remoteSha) {
                        return@runCatching
                    }
                    if ((failedAttempts[remoteSha] ?: 0) >= 2) {
                        return@runCatching
                    }
                    if (!appCtx.packageManager.canRequestPackageInstalls()) {
                        Log.i(TAG, "Update v$remoteCode available; awaiting unknown-sources install permission")
                        return@runCatching
                    }

                    val apkFile = File(appCtx.cacheDir, "friday_ota_update.apk")
                    val dlRes = transport.downloadFileVerified(downloadPath, apkFile)
                    val actualSha = dlRes.getOrNull()?.lowercase().orEmpty()
                    if (actualSha != remoteSha || !apkFile.exists()) {
                        apkFile.delete()
                        failedAttempts[remoteSha] = (failedAttempts[remoteSha] ?: 0) + 1
                        Log.w(TAG, "OTA SHA-256 mismatch: expected=$remoteSha actual=$actualSha")
                        return@runCatching
                    }

                    prefs.edit().putString(KEY_INSTALLED_SHA, remoteSha).apply()
                    installApkSilently(appCtx, apkFile, remoteCode)
                }.onFailure { err ->
                    Log.w(TAG, "APK update check failed: ${err.message}")
                }
            }
        }
    }

    private fun installApkSilently(context: Context, apkFile: File, versionCode: Int) {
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
