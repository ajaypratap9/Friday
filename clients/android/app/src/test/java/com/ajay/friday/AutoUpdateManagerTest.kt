package com.ajay.friday

import androidx.test.core.app.ApplicationProvider
import com.ajay.friday.data.SessionStore
import com.ajay.friday.update.AutoUpdateManager
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner

@RunWith(RobolectricTestRunner::class)
class AutoUpdateManagerTest {
    @Test
    fun sessionStoreMigratesStaleLocalUrlToProductionVpsUrl() {
        val ctx = ApplicationProvider.getApplicationContext<android.content.Context>()
        SessionStore.clearAllForTests(ctx)
        assertEquals("https://43.204.217.190:18443", SessionStore.DEFAULT_COORDINATOR_URL)

        SessionStore.updateCoordinatorUrl(ctx, "https://192.168.1.13:18443")
        assertEquals("https://43.204.217.190:18443", SessionStore.loadCoordinatorUrl(ctx))

        SessionStore.updateCoordinatorUrl(ctx, "http://127.0.0.1:18080")
        assertEquals("https://43.204.217.190:18443", SessionStore.loadCoordinatorUrl(ctx))
    }

    @Test
    fun runtimeOtaLoadsSafeDefaultsWithoutNetwork() {
        val ctx = ApplicationProvider.getApplicationContext<android.content.Context>()
        val cfg = AutoUpdateManager.loadRuntimeConfig(ctx)
        assertTrue(cfg.version >= 1L)
        assertEquals("How can I help you?", cfg.assistantGreeting)
    }
}
