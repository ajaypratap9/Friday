package com.ajay.friday.data

import android.content.Context

data class AdminSession(
    val owner: String,
    val username: String,
    val displayName: String,
    val role: String,
    val accessToken: String,
    val coordinatorUrl: String,
    val isLiveCoordinator: Boolean = true,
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
    private const val KEY_SESSION_VERSION = "session_schema_version"
    private const val CURRENT_SESSION_VERSION = 2
    const val DEFAULT_COORDINATOR_URL = "https://192.168.1.13:18443"

    fun stableDeviceId(context: Context, prefix: String): String {
        val prefs = context.applicationContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
        val existing = prefs.getString(KEY_DEVICE_ID, "")?.trim().orEmpty()
        if (existing.isNotEmpty() && existing.startsWith(prefix)) return existing
        val model = android.os.Build.MODEL.replace(Regex("[^a-zA-Z0-9_-]"), "").take(14).lowercase().ifEmpty { "android" }
        val suffix = java.util.UUID.randomUUID().toString().take(6)
        val generated = "$prefix-$model-$suffix"
        prefs.edit().putString(KEY_DEVICE_ID, generated).apply()
        return generated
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
        return AdminSession(
            owner = owner,
            username = prefs.getString(KEY_USERNAME, owner).orEmpty(),
            displayName = prefs.getString(KEY_DISPLAY_NAME, owner).orEmpty(),
            role = prefs.getString(KEY_ROLE, "admin").orEmpty(),
            accessToken = token,
            coordinatorUrl = prefs.getString(KEY_COORDINATOR_URL, DEFAULT_COORDINATOR_URL)
                ?.trim().orEmpty().ifEmpty { DEFAULT_COORDINATOR_URL },
            isLiveCoordinator = prefs.getBoolean(KEY_LIVE, true),
        )
    }

    fun loadCoordinatorUrl(context: Context): String {
        val prefs = context.applicationContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
        if (prefs.getInt(KEY_SESSION_VERSION, 1) < CURRENT_SESSION_VERSION) {
            prefs.edit().putString(KEY_COORDINATOR_URL, DEFAULT_COORDINATOR_URL)
                .putInt(KEY_SESSION_VERSION, CURRENT_SESSION_VERSION)
                .apply()
            return DEFAULT_COORDINATOR_URL
        }
        return prefs.getString(KEY_COORDINATOR_URL, DEFAULT_COORDINATOR_URL)
            ?.trim().orEmpty().ifEmpty { DEFAULT_COORDINATOR_URL }
    }

    fun save(context: Context, session: AdminSession) {
        context.applicationContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE).edit()
            .putInt(KEY_SESSION_VERSION, CURRENT_SESSION_VERSION)
            .putString(KEY_OWNER, session.owner)
            .putString(KEY_USERNAME, session.username)
            .putString(KEY_DISPLAY_NAME, session.displayName)
            .putString(KEY_ROLE, session.role)
            .putString(KEY_TOKEN, session.accessToken)
            .putString(KEY_COORDINATOR_URL, session.coordinatorUrl.ifBlank { DEFAULT_COORDINATOR_URL })
            .putBoolean(KEY_LIVE, session.isLiveCoordinator)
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
