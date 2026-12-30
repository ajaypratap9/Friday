package com.ajay.friday

import android.content.Context
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.test.core.app.ApplicationProvider
import com.ajay.friday.theme.FridayTheme
import com.ajay.friday.ui.InAppUpdateCard
import com.ajay.friday.update.AutoUpdateManager
import com.ajay.friday.update.OtaApkMeta
import com.ajay.friday.update.OtaUiState
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import java.io.File
import java.security.MessageDigest

@RunWith(RobolectricTestRunner::class)
class AutoUpdateManagerTest {
    @get:Rule
    val composeRule = createComposeRule()

    private fun sha256Of(bytes: ByteArray): String =
        MessageDigest.getInstance("SHA-256").digest(bytes).joinToString("") { "%02x".format(it) }

    @Test
    fun parseLatestMetaValidatesVersionAndChecksum() {
        val validSha = sha256Of("apk-bytes".toByteArray())
        val raw = """
            {"available":true,"version_code":12,"version_name":"0.9.12","sha256":"$validSha","download_path":"/v1/updates/apk/download/admin","release_notes":"OTA card"}
        """.trimIndent()

        val newer = AutoUpdateManager.parseLatestApkMeta(raw, "admin", currentVersionCode = 8)
        assertNotNull(newer)
        assertEquals(12, newer!!.versionCode)
        assertEquals("0.9.12", newer.versionName)
        assertEquals("OTA card", newer.releaseNotes)

        assertNull(AutoUpdateManager.parseLatestApkMeta(raw, "admin", currentVersionCode = 12))
        assertNull(AutoUpdateManager.parseLatestApkMeta("""{"available":false,"version_code":20,"sha256":"$validSha"}""", "admin", 8))
    }

    @Test
    fun installResultPromotesInstalledShaOnlyOnSuccess() {
        val ctx = ApplicationProvider.getApplicationContext<Context>()
        val cacheApk = AutoUpdateManager.cacheFile(ctx)
        cacheApk.parentFile?.mkdirs()
        val payload = "fake-apk-payload-bytes".toByteArray()
        cacheApk.writeBytes(payload)
        val sha = sha256Of(payload)
        assertTrue(AutoUpdateManager.fileMatchesSha256(cacheApk, sha))
        assertFalse(AutoUpdateManager.fileMatchesSha256(cacheApk, sha.reversed()))

        val meta = OtaApkMeta(
            versionCode = 15,
            versionName = "0.9.15",
            sha256 = sha,
            downloadPath = "/v1/updates/apk/download/admin",
        )
        val prefs = ctx.getSharedPreferences("friday_runtime_ota", Context.MODE_PRIVATE)
        prefs.edit().clear().putString("pending_sha256", sha).putInt("pending_version_code", 15).commit()
        AutoUpdateManager.setStateForTest(OtaUiState.Installing(meta))

        // Failure / user cancel must NOT mark SHA as installed and must keep APK cached for retry.
        AutoUpdateManager.onInstallResult(ctx, succeeded = false, message = "Install cancelled.")
        assertEquals("", prefs.getString("installed_sha256", ""))
        assertTrue(cacheApk.isFile)
        assertTrue(AutoUpdateManager.uiState.value is OtaUiState.Failed)

        // Success promotes SHA to installed, clears APK cache, and resets UI state to Idle.
        prefs.edit().putString("pending_sha256", sha).commit()
        AutoUpdateManager.setStateForTest(OtaUiState.Installing(meta))
        AutoUpdateManager.onInstallResult(ctx, succeeded = true, message = "ok")
        assertEquals(sha, prefs.getString("installed_sha256", ""))
        assertFalse(cacheApk.isFile)
        assertEquals(OtaUiState.Idle, AutoUpdateManager.uiState.value)
    }

    @Test
    fun inAppUpdateCardTransitionsDownloadInstallAndPermissionStates() {
        val meta = OtaApkMeta(
            versionCode = 20,
            versionName = "0.9.20",
            sha256 = sha256Of("demo".toByteArray()),
            downloadPath = "/v1/updates/apk/download/admin",
            releaseNotes = "Bug fixes",
        )
        val dummyFile = File.createTempFile("friday-test-", ".apk")
        try {
            var state by mutableStateOf<OtaUiState>(OtaUiState.Available(meta))
            composeRule.setContent {
                FridayTheme {
                    InAppUpdateCard(
                        state = state,
                        onDownload = {},
                        onInstall = { _, _ -> },
                        onDismiss = {},
                    )
                }
            }
            composeRule.onNodeWithText("Update available • v0.9.20").assertIsDisplayed()
            composeRule.onNodeWithText("Download").assertIsDisplayed()

            state = OtaUiState.ReadyToInstall(meta, dummyFile)
            composeRule.waitForIdle()
            composeRule.onNodeWithText("Ready to install • v0.9.20").assertIsDisplayed()
            composeRule.onNodeWithText("Install Now").assertIsDisplayed()

            state = OtaUiState.NeedsInstallPermission(meta, dummyFile)
            composeRule.waitForIdle()
            composeRule.onNodeWithText("Allow install permission").assertIsDisplayed()
            composeRule.onNodeWithText("Allow & Install").assertIsDisplayed()
        } finally {
            dummyFile.delete()
        }
    }
}
