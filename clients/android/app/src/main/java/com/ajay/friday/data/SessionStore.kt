package com.ajay.friday.data

import android.content.Context

data class UserScopes(
    val canChat: Boolean = true,
    val canCall: Boolean = true,
    val canBrowserTask: Boolean = true,
    val canDesktopControl: Boolean = false,
    val canMemory: Boolean = false,
    val canDevices: Boolean = false,
    val canTakeover: Boolean = false,
    val canProactiveNotify: Boolean = true,
) {
    companion object {
        fun defaultsForRole(role: String): UserScopes = if (role == "admin") {
            UserScopes(
                canChat = true,
                canCall = true,
                canBrowserTask = true,
                canDesktopControl = true,
                canMemory = true,
                canDevices = true,
                canTakeover = true,
                canProactiveNotify = true,
            )
        } else {
            UserScopes(
                canChat = true,
                canCall = true,
                canBrowserTask = true,
                canDesktopControl = false,
                canMemory = false,
                canDevices = false,
                canTakeover = true,
                canProactiveNotify = true,
            )
        }
    }
}

data class AdminSession(
    val owner: String,
    val username: String,
    val displayName: String,
    val role: String,
    val accessToken: String,
    val coordinatorUrl: String,
    val isLiveCoordinator: Boolean = true,
    val scopes: UserScopes = UserScopes.defaultsForRole(role),
)

/**
 * Persists the logged-in admin session token (never AI provider keys) in app-private SharedPreferences.
 */
object SessionStore {
    private const val PREFS_NAME = "friday_admin_session"
    private const val ONBOARDING_PREFS_NAME = "friday_teammate_onboarding"
    private const val KEY_OWNER = "owner"
    private const val KEY_USERNAME = "username"
    private const val KEY_DISPLAY_NAME = "display_name"
    private const val KEY_ROLE = "role"
    private const val KEY_TOKEN = "access_token"
    private const val KEY_COORDINATOR_URL = "coordinator_url"
    private const val KEY_LIVE = "is_live_coordinator"
    private const val KEY_TEAMMATE_WELCOME_PREFIX = "teammate_welcome_"
    private const val KEY_TEAMMATE_WELCOME_ONCE = "teammate_welcome_shown_once"
    private const val KEY_DEVICE_ID = "local_device_id"
    private const val KEY_SCOPES_JSON = "scopes_json"
    private const val KEY_PRIVATE_SESSION = "private_session_enabled"
    private const val KEY_SESSION_VERSION = "session_schema_version"
    private const val CURRENT_SESSION_VERSION = 4
    const val DEFAULT_COORDINATOR_URL = "https://43.204.217.190:18443"

    fun stableDeviceId(context: Context, prefix: String): String {
        val prefs = context.applicationContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
        var existing = prefs.getString(KEY_DEVICE_ID, "")?.trim().orEmpty()
        while (existing.startsWith("team-team-")) {
            existing = existing.removePrefix("team-")
        }
        if (existing.isNotEmpty() && existing.startsWith(prefix)) {
            prefs.edit().putString(KEY_DEVICE_ID, existing).apply()
            return existing
        }
        val model = android.os.Build.MODEL.replace(Regex("[^a-zA-Z0-9_-]"), "").take(14).lowercase().ifEmpty { "android" }
        val suffix = java.util.UUID.randomUUID().toString().take(6)
        val generated = "$prefix-$model-$suffix"
        prefs.edit().putString(KEY_DEVICE_ID, generated).apply()
        return generated
    }

    fun loadPrivateSession(context: Context): Boolean =
        context.applicationContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
            .getBoolean(KEY_PRIVATE_SESSION, false)

    fun savePrivateSession(context: Context, enabled: Boolean) {
        context.applicationContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
            .edit().putBoolean(KEY_PRIVATE_SESSION, enabled).apply()
    }

    fun load(context: Context): AdminSession? {
        val prefs = context.applicationContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
        if (prefs.getInt(KEY_SESSION_VERSION, 1) < CURRENT_SESSION_VERSION) {
            clear(context)
            prefs.edit().putString(KEY_COORDINATOR_URL, DEFAULT_COORDINATOR_URL)
                .putInt(KEY_SESSION_VERSION, CURRENT_SESSION_VERSION)
                .apply()
            return null
        }
        val token = prefs.getString(KEY_TOKEN, "")?.trim().orEmpty()
        val owner = prefs.getString(KEY_OWNER, "")?.trim().orEmpty()
        if (owner.isEmpty() || token.isEmpty()) return null
        var loadedUrl = prefs.getString(KEY_COORDINATOR_URL, DEFAULT_COORDINATOR_URL)
            ?.trim().orEmpty().ifEmpty { DEFAULT_COORDINATOR_URL }
        if (loadedUrl.contains("127.0.0.1") || loadedUrl.contains("localhost") || loadedUrl.contains("192.168.1.13")) {
            loadedUrl = DEFAULT_COORDINATOR_URL
            prefs.edit().putString(KEY_COORDINATOR_URL, DEFAULT_COORDINATOR_URL).apply()
        }
        val role = prefs.getString(KEY_ROLE, "admin").orEmpty()
        return AdminSession(
            owner = owner,
            username = prefs.getString(KEY_USERNAME, owner).orEmpty(),
            displayName = prefs.getString(KEY_DISPLAY_NAME, owner).orEmpty(),
            role = role,
            accessToken = token,
            coordinatorUrl = loadedUrl,
            isLiveCoordinator = prefs.getBoolean(KEY_LIVE, true),
            scopes = decodeScopes(prefs.getString(KEY_SCOPES_JSON, ""), role),
        )
    }

    private fun decodeScopes(raw: String?, role: String): UserScopes {
        if (raw.isNullOrBlank()) return UserScopes.defaultsForRole(role)
        return runCatching {
            val obj = org.json.JSONObject(raw)
            val d = UserScopes.defaultsForRole(role)
            UserScopes(
                canChat = obj.optBoolean("can_chat", d.canChat),
                canCall = obj.optBoolean("can_call", d.canCall),
                canBrowserTask = obj.optBoolean("can_browser_task", d.canBrowserTask),
                canDesktopControl = obj.optBoolean("can_desktop_control", d.canDesktopControl),
                canMemory = obj.optBoolean("can_memory", d.canMemory),
                canDevices = obj.optBoolean("can_devices", d.canDevices),
                canTakeover = obj.optBoolean("can_takeover", d.canTakeover),
                canProactiveNotify = obj.optBoolean("can_proactive_notify", d.canProactiveNotify),
            )
        }.getOrDefault(UserScopes.defaultsForRole(role))
    }

    fun loadCoordinatorUrl(context: Context): String {
        val prefs = context.applicationContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
        if (prefs.getInt(KEY_SESSION_VERSION, 1) < CURRENT_SESSION_VERSION) {
            prefs.edit().putString(KEY_COORDINATOR_URL, DEFAULT_COORDINATOR_URL)
                .putInt(KEY_SESSION_VERSION, CURRENT_SESSION_VERSION)
                .apply()
            return DEFAULT_COORDINATOR_URL
        }
        var saved = prefs.getString(KEY_COORDINATOR_URL, DEFAULT_COORDINATOR_URL)
            ?.trim().orEmpty().ifEmpty { DEFAULT_COORDINATOR_URL }
        if (saved.contains("127.0.0.1") || saved.contains("localhost") || saved.contains("192.168.1.13")) {
            saved = DEFAULT_COORDINATOR_URL
            prefs.edit().putString(KEY_COORDINATOR_URL, DEFAULT_COORDINATOR_URL).apply()
        }
        return saved
    }

    fun save(context: Context, session: AdminSession) {
        val scopesJson = org.json.JSONObject().apply {
            put("can_chat", session.scopes.canChat)
            put("can_call", session.scopes.canCall)
            put("can_browser_task", session.scopes.canBrowserTask)
            put("can_desktop_control", session.scopes.canDesktopControl)
            put("can_memory", session.scopes.canMemory)
            put("can_devices", session.scopes.canDevices)
            put("can_takeover", session.scopes.canTakeover)
            put("can_proactive_notify", session.scopes.canProactiveNotify)
        }.toString()
        context.applicationContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE).edit()
            .putInt(KEY_SESSION_VERSION, CURRENT_SESSION_VERSION)
            .putString(KEY_OWNER, session.owner)
            .putString(KEY_USERNAME, session.username)
            .putString(KEY_DISPLAY_NAME, session.displayName)
            .putString(KEY_ROLE, session.role)
            .putString(KEY_TOKEN, session.accessToken)
            .putString(KEY_COORDINATOR_URL, session.coordinatorUrl.ifBlank { DEFAULT_COORDINATOR_URL })
            .putBoolean(KEY_LIVE, session.isLiveCoordinator)
            .putString(KEY_SCOPES_JSON, scopesJson)
            .apply()
    }

    fun updateCoordinatorUrl(context: Context, url: String) {
        context.applicationContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE).edit()
            .putString(KEY_COORDINATOR_URL, url.trim().ifEmpty { DEFAULT_COORDINATOR_URL })
            .apply()
    }

    fun clear(context: Context) {
        context.applicationContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE).edit()
            .remove(KEY_OWNER)
            .remove(KEY_USERNAME)
            .remove(KEY_DISPLAY_NAME)
            .remove(KEY_ROLE)
            .remove(KEY_TOKEN)
            .apply()
    }

    fun hasShownTeammateWelcome(context: Context): Boolean {
        val onboardingPrefs = context.applicationContext.getSharedPreferences(ONBOARDING_PREFS_NAME, Context.MODE_PRIVATE)
        if (onboardingPrefs.getBoolean(KEY_TEAMMATE_WELCOME_ONCE, false)) {
            return true
        }
        // Migrate legacy per-username flag cleanly so existing logins never re-create a welcome chat.
        val legacyPrefs = context.applicationContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
        val migrated = legacyPrefs.all.keys.any { it.startsWith(KEY_TEAMMATE_WELCOME_PREFIX) }
        if (migrated) {
            onboardingPrefs.edit().putBoolean(KEY_TEAMMATE_WELCOME_ONCE, true).commit()
        }
        return migrated
    }

    fun markTeammateWelcomeShown(context: Context) {
        context.applicationContext.getSharedPreferences(ONBOARDING_PREFS_NAME, Context.MODE_PRIVATE).edit()
            .putBoolean(KEY_TEAMMATE_WELCOME_ONCE, true)
            .commit()
    }

    fun consumeOneTimeChatWipeV092(context: Context): Boolean {
        val prefs = context.applicationContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
        if (prefs.getBoolean("chats_wiped_v092", false)) return false
        prefs.edit().putBoolean("chats_wiped_v092", true).apply()
        return true
    }

    fun clearAllForTests(context: Context) {
        context.applicationContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE).edit()
            .clear()
            .putInt(KEY_SESSION_VERSION, CURRENT_SESSION_VERSION)
            .commit()
        context.applicationContext.getSharedPreferences(ONBOARDING_PREFS_NAME, Context.MODE_PRIVATE).edit()
            .clear()
            .commit()
    }
}
