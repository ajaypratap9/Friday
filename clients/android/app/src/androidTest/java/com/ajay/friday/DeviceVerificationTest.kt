package com.ajay.friday

import android.app.Notification
import android.app.NotificationManager
import android.content.Context
import androidx.compose.ui.test.assertHasClickAction
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.room.Room
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.ajay.friday.data.DeliveryStage
import com.ajay.friday.data.FridayDatabase
import com.ajay.friday.data.NotificationHelper
import com.ajay.friday.data.OutboxRepository
import com.ajay.friday.data.SessionStore
import com.ajay.friday.data.SystemClock
import com.ajay.friday.sync.EventSync
import com.ajay.friday.sync.HttpCoordinatorTransport
import kotlinx.coroutines.test.runTest
import org.junit.AfterClass
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.BeforeClass
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File

@RunWith(AndroidJUnit4::class)
class DeviceVerificationTest {
    companion object {
        @BeforeClass
        @JvmStatic
        fun resetSessionBeforeSuite() {
            SessionStore.clear(ApplicationProvider.getApplicationContext())
        }

        @AfterClass
        @JvmStatic
        fun clearTestSessionAfterSuite() {
            SessionStore.clear(ApplicationProvider.getApplicationContext())
        }
    }

    @get:Rule
    val composeRule = createAndroidComposeRule<MainActivity>()

    @Test
    fun realDeviceOrdinaryNotificationPostsPrivately() {
        val ctx = ApplicationProvider.getApplicationContext<Context>()
        val postRes = NotificationHelper.postOrdinaryTestNotification(
            context = ctx,
            title = "FRIDAY Device Check",
            body = "Ordinary notification verified on physical handset.",
        )
        assertTrue("Notification failed: ${postRes.exceptionOrNull()}", postRes.isSuccess)

        val nm = ctx.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
        val active = nm.activeNotifications.firstOrNull { it.id == NotificationHelper.TEST_NOTIFICATION_ID }
        assertNotNull("Expected active notification ${NotificationHelper.TEST_NOTIFICATION_ID}", active)
        assertEquals(NotificationHelper.CHANNEL_ID, active!!.notification.channelId)
        assertEquals(Notification.VISIBILITY_PRIVATE, active.notification.visibility)
        nm.cancel(NotificationHelper.TEST_NOTIFICATION_ID)
    }

    @Test
    fun realDeviceRoomPersistenceAndLiveAdbReverseSyncWithFridayd() = runTest {
        val ctx = ApplicationProvider.getApplicationContext<Context>()
        val dbFile = File(ctx.filesDir, "device-sync-${System.nanoTime()}.db")
        val transport = HttpCoordinatorTransport(
            baseUrl = "http://127.0.0.1:18080",
            bearerToken = "adb-verify-tok",
        )

        try {
            val db1 = Room.databaseBuilder(ctx, FridayDatabase::class.java, dbFile.absolutePath)
                .allowMainThreadQueries()
                .build()
            val outbox1 = OutboxRepository(db1, SystemClock)
            val draft = outbox1.enqueueMessage(
                threadId = "thread-adb-live",
                targetDevice = "cloud-worker",
                body = "Synthetic message from physical OnePlus handset",
            )
            db1.close()

            val db2 = Room.databaseBuilder(ctx, FridayDatabase::class.java, dbFile.absolutePath)
                .allowMainThreadQueries()
                .build()
            try {
                val outbox2 = OutboxRepository(db2, SystemClock)
                val first = outbox2.flushPending(transport)
                assertEquals(1, first.acceptedCount)
                assertEquals(0, first.pendingRemaining)

                val second = outbox2.flushPending(transport)
                assertEquals(0, second.acceptedCount)

                val syncOutcome = EventSync(db2, transport, SystemClock).syncOnce().getOrThrow()
                assertTrue(syncOutcome.newCursor > 0L)

                val synced = db2.messageDao().listActiveOnce().firstOrNull { it.clientId == draft.clientId }
                assertNotNull("Expected synced message in on-device Room DB", synced)
                assertEquals(DeliveryStage.SERVER_ACCEPTED.name, synced!!.deliveryStage)
            } finally {
                db2.close()
            }
        } finally {
            dbFile.delete()
        }
    }

    @Test
    fun realDeviceSyncsLiveAiRolesAndInferenceWithoutKeysOnPhone() = runTest {
        val transport = HttpCoordinatorTransport(
            baseUrl = "http://127.0.0.1:18080",
            bearerToken = "adb-verify-tok",
        )
        val roles = transport.fetchModelRoles().getOrThrow()
        assertEquals(4, roles.size)
        assertTrue(roles.any { it.role == "chat" && it.model == "gemini-3.5-flash-lite" })
        assertTrue(roles.any { it.role == "plan" && it.model == "gemini-helium" })
        assertTrue(roles.any { it.role == "fallback" && it.model == "openai/gpt-oss-20b" })

        val reply = transport.routeModelMessage(
            requestId = "adb-live-ai-${System.nanoTime()}",
            prompt = "Ajay ko Hinglish me 1 short sentence me hello bolo.",
            purpose = "simple_qa",
            providerGrant = true,
        ).getOrThrow()
        assertFalse("Expected live non-simulated AI reply", reply.simulated)
        assertTrue("Expected non-empty Gemini reply", reply.visibleText.isNotBlank())
    }

    @Test
    fun realDeviceAdminLoginUiSidebarAndEmptyChatFlow() {
        composeRule.onNodeWithText("Admin Account").assertIsDisplayed()
        composeRule.onNodeWithContentDescription("Admin username").performTextInput("ajay")
        composeRule.onNodeWithContentDescription("Admin password").performTextInput("adb-verify-tok")
        composeRule.onNodeWithContentDescription("Sign In").performClick()

        composeRule.waitUntil(timeoutMillis = 10_000) {
            composeRule.onAllNodesWithText("Hii Sir").fetchSemanticsNodes().isNotEmpty()
        }
        composeRule.onAllNodesWithText("FRIDAY").onFirst().assertIsDisplayed()
        composeRule.onNodeWithText("Hii Sir").assertIsDisplayed()
        composeRule.onNodeWithText("How can I help you?").assertIsDisplayed()
        composeRule.onNodeWithContentDescription("Attach file").assertIsDisplayed().assertHasClickAction()
        composeRule.onNodeWithContentDescription("Send message to outbox").assertIsDisplayed()
        composeRule.onNodeWithContentDescription("Open Call and Emergency Stop screen")
            .assertIsDisplayed()
            .assertHasClickAction()

        composeRule.onNodeWithContentDescription("Open sidebar").performClick()
        composeRule.waitForIdle()
        composeRule.onNodeWithText("New Chat").assertIsDisplayed()
        composeRule.onNodeWithText("Tasks").assertIsDisplayed()
        composeRule.onNodeWithText("Devices").assertIsDisplayed()
        composeRule.onNodeWithText("Memory").assertIsDisplayed()
        composeRule.onNodeWithText("Settings").assertIsDisplayed()
        composeRule.onNodeWithText("Recent Chats").assertIsDisplayed()
    }
}
