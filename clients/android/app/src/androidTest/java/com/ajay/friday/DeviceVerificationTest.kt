package com.ajay.friday

import android.app.Notification
import android.app.NotificationManager
import android.content.Context
import android.service.notification.StatusBarNotification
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
import com.ajay.friday.call.CameraChooser
import com.ajay.friday.call.CameraFeedMode
import com.ajay.friday.call.CameraHardwareCaps
import com.ajay.friday.data.DeliveryStage
import com.ajay.friday.data.FridayDatabase
import com.ajay.friday.data.NotificationHelper
import com.ajay.friday.data.OutboxRepository
import com.ajay.friday.data.SessionStore
import com.ajay.friday.data.SystemClock
import com.ajay.friday.devices.CapabilityRegistry
import com.ajay.friday.devices.ContactActions
import com.ajay.friday.devices.ContactCandidate
import com.ajay.friday.devices.ContactResolution
import com.ajay.friday.devices.MicAnswerCheckResult
import com.ajay.friday.devices.NetworkActions
import com.ajay.friday.devices.NotificationFilter
import com.ajay.friday.devices.RawDeviceNotification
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
            // Clear only active auth token so repeat logins never wipe the one-time welcome flag.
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

    private fun testToken(): String = if (BuildConfig.IS_TEAMMATE_APP) "adb-team-verify-tok" else "adb-verify-tok"
    private fun testUser(): String = if (BuildConfig.IS_TEAMMATE_APP) "teammate" else "ajay"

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
        var active: StatusBarNotification? = null
        val deadline = System.currentTimeMillis() + 2_000L
        while (System.currentTimeMillis() < deadline) {
            active = nm.activeNotifications.firstOrNull { it.id == NotificationHelper.TEST_NOTIFICATION_ID }
            if (active != null) break
            Thread.sleep(50L)
        }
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
            bearerToken = testToken(),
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
    fun realDeviceSyncsLiveAiAndEnforcesRoleBoundaries() = runTest {
        val transport = HttpCoordinatorTransport(
            baseUrl = "http://127.0.0.1:18080",
            bearerToken = testToken(),
        )
        if (BuildConfig.IS_TEAMMATE_APP) {
            assertTrue("Teammate must be forbidden from /v1/devices", transport.fetchDevices().isFailure)
            assertTrue("Teammate must be forbidden from /v1/models/status", transport.fetchModelRoles().isFailure)
            assertTrue("Teammate must be forbidden from /v1/memory", transport.writeMemory("fact", "Test", "SHARED", "x", "phone").isFailure)
            assertTrue("Teammate must be forbidden from /v1/tasks", transport.createBrowserLayoutTask().isFailure)
            assertTrue("Teammate must be forbidden from /v1/artifacts", transport.fetchArtifacts().isFailure)
            assertTrue("Teammate must be forbidden from /v1/live/sessions", transport.startLiveSession().isFailure)
            assertTrue("Teammate must be forbidden from /v1/alerts/signals", transport.sendAlertSignal("t1", "phone", "low", "x").isFailure)
            assertTrue("Teammate must be forbidden from /v1/calls", transport.createCallInvite("x").isFailure)
            assertTrue(
                "Teammate must be forbidden from PUT /v1/devices/self/capabilities",
                transport.updateSelfCapabilities(2L, "remote_ready", listOf("mic:revoked")).isFailure,
            )
        } else {
            val roles = transport.fetchModelRoles().getOrThrow()
            assertEquals(4, roles.size)
            assertTrue(roles.any { it.role == "chat" && it.model == "gemini-3.5-flash-lite" })
            assertTrue(roles.any { it.role == "plan" && it.model == "gemini-helium" })
            assertTrue(roles.any { it.role == "fallback" && it.model == "openai/gpt-oss-20b" })

            // Phase 8 live memory write, alias search (Unfoldd -> BeUnwrapd), forget & reminder shift on OnePlus -> fridayd.
            val written = transport.writeMemory(
                recordType = "episode",
                project = "BeUnwrapd",
                sensitivity = "SHARED",
                contentText = "BeUnwrapd phase 8 device check passed",
                sourceRef = "android:cph2613",
                aliases = listOf("Unfoldd"),
            ).getOrThrow()
            val searched = transport.searchMemory("Unfoldd").getOrThrow()
            assertTrue(searched.hits.any { it.memoryId == written.memoryId })
            transport.forgetMemory(written.memoryId, written.version).getOrThrow()
            val afterForget = transport.searchMemory("BeUnwrapd phase 8").getOrThrow()
            assertTrue(afterForget.abstained || afterForget.hits.none { it.memoryId == written.memoryId })

            // Phase 9 browser task creation (waiting_device/NO_WORKER) + live takeover pause/resume/stop on OnePlus -> fridayd.
            val layoutTask = transport.createBrowserLayoutTask().getOrThrow()
            assertEquals("browser.layout_check", layoutTask.operation)
            val allTasks = transport.fetchTasks().getOrThrow()
            assertTrue(allTasks.any { it.taskId == layoutTask.taskId })
            val paused = transport.pauseTakeover(layoutTask.taskId, "http://127.0.0.1:4173/login").getOrThrow()
            assertTrue(paused.snapshotSuspended)
            val resumed = transport.resumeTakeover(layoutTask.taskId).getOrThrow()
            assertFalse(resumed.snapshotSuspended)
            val stopped = transport.stopTakeover(layoutTask.taskId).getOrThrow()
            assertEquals("stopped", stopped.state)

            // Phase 10 live speech/video controls over ADB reverse + physical hardware fallback guard.
            val liveSess = transport.startLiveSession(
                micPermitted = true,
                cameraRequested = true,
                requestedCameraMode = "dual",
                cameraPermitted = false,
                dualCameraSupported = false,
            ).getOrThrow()
            assertTrue("Live sessions MUST enforce store=false", liveSess.storeDisabled)
            assertTrue(liveSess.micActive)
            assertFalse(liveSess.cameraActive)

            val turn1 = transport.submitLiveTurn(liveSess.sessionId, 1L, "Ajay check Presentation status").getOrThrow()
            assertEquals("Presentation", turn1.correctedTarget)
            val pivoted = transport.interruptLiveSession(liveSess.sessionId, "barge_in", "BeUnwrapd").getOrThrow()
            assertEquals(2L, pivoted.turnGeneration)
            assertTrue(
                "Stale turn gen 1 must fail closed on fridayd",
                transport.submitLiveTurn(liveSess.sessionId, 1L, "stale turn").isFailure,
            )

            transport.dropLiveSession(liveSess.sessionId).getOrThrow()
            val closed = transport.endLiveSession(liveSess.sessionId).getOrThrow()
            assertEquals("closed", closed.state)
            assertFalse(closed.micActive)
            assertTrue(
                "Late reconnect after hangup must NOT restart mic",
                transport.reconnectLiveSession(liveSess.sessionId, true).isFailure,
            )

            val dualFallback = CameraChooser.select(
                CameraFeedMode.DUAL_COMPOSITE,
                CameraHardwareCaps(hasFront = true, hasRear = true, supportsConcurrentDual = false, cameraPermitted = true),
            )
            assertEquals(CameraFeedMode.FRONT, dualFallback.activeMode)
            assertTrue(dualFallback.flipControlOffered)

            // Phase 11 priority alerts, 2-signal escalation, atomic call claim & CallStyle privacy notification on OnePlus.
            val ctx = ApplicationProvider.getApplicationContext<Context>()
            transport.setAlertPreferences(callSubscribed = true, allowCriticalOverride = true).getOrThrow()
            val lowSig = transport.sendAlertSignal("adb-build-${System.nanoTime()}", "ci", "low", "APK check finished").getOrThrow()
            assertTrue(lowSig.chatMessageSent)
            assertFalse(lowSig.shouldStartCall)

            val critKey = "adb-crit-${System.nanoTime()}"
            val c1 = transport.sendAlertSignal(critKey, "probe", "critical", "Checkout 503").getOrThrow()
            assertFalse("First health check must wait for second confirmation", c1.shouldStartCall)
            val c2 = transport.sendAlertSignal(critKey, "probe", "critical", "Checkout 503").getOrThrow()
            assertTrue("Second health check triggers call invite", c2.shouldStartCall)
            val invite = c2.callInvite!!
            assertEquals("FRIDAY Priority Call", invite.privacySafeTitle)

            val callNotif = NotificationHelper.postIncomingCallInviteNotification(ctx, invite.callId, invite.privacySafeTitle).getOrThrow()
            assertEquals(Notification.VISIBILITY_PRIVATE, callNotif.visibility)
            assertEquals(Notification.CATEGORY_CALL, callNotif.category)
            NotificationHelper.cancelCallInviteNotification(ctx)

            val winner = transport.acceptCallInvite(invite.callId, "oneplus-cph2613", videoConsent = false).getOrThrow()
            assertTrue(winner.mediaTicket.startsWith("mtk-"))
            assertFalse("Video must stay off until separate consent", winner.videoConsented)
            assertTrue(
                "Simultaneous second accept must fail cleanly (409)",
                transport.acceptCallInvite(invite.callId, "linux-laptop").isFailure,
            )
            transport.endCallInvite(invite.callId, "adb_test_done").getOrThrow()

            // Phase 12 Android capabilities, contact disambiguation, OTP exclusion & hotspot truth check on CPH2613.
            val reg = CapabilityRegistry()
            val caps = reg.recheckAll(ctx)
            assertTrue(caps.isNotEmpty())
            val micRevokedCheck = NetworkActions.checkMicBeforeAnswer(micGranted = false, isForegroundVisible = true)
            assertTrue(micRevokedCheck is MicAnswerCheckResult.Limited)
            val contactsRes = ContactActions().resolveDraftContact(
                "Rahul",
                listOf(
                    ContactCandidate("1", "Rahul Verma (Work)", "+91-98xxx-111", "content://contacts/1"),
                    ContactCandidate("2", "Rahul Verma (Personal)", "+91-98xxx-222", "content://contacts/2"),
                ),
            )
            assertTrue(contactsRes is ContactResolution.NeedsDisambiguation)
            val otpBlocked = NotificationFilter().filterNotification(
                RawDeviceNotification("com.whatsapp", "Bank", "OTP 812904 for INR 5000 debit"),
            )
            assertFalse(otpBlocked.allowed)
            val buds = NetworkActions.requestBluetoothAudioConnect("Owner Buds", bluetoothConnectGranted = true, supportsDirectProfileApi = false)
            assertTrue(buds.openSystemPicker && buds.unsupportedProfile)
            val localHs = NetworkActions.evaluateHotspotState(localOnlyHotspotActive = true, internetTetherActive = false, carrierProvisioned = false)
            assertFalse(localHs.hasInternetSharing)
        }

        val reply = transport.routeModelMessage(
            requestId = "adb-live-ai-${System.nanoTime()}",
            prompt = "Who are you? Reply in one crisp English sentence.",
            purpose = if (BuildConfig.IS_TEAMMATE_APP) "complex_plan" else "simple_qa",
            providerGrant = true,
        ).getOrThrow()
        assertFalse("Expected live non-simulated AI reply", reply.simulated)
        assertTrue("Expected non-empty Gemini reply", reply.visibleText.isNotBlank())
        if (BuildConfig.IS_TEAMMATE_APP) {
            assertEquals("chat", reply.role)
        }
    }

    @Test
    fun realDeviceLoginUiSidebarAndChatFlow() {
        val expectedBadge = if (BuildConfig.IS_TEAMMATE_APP) "Team Member" else "Admin Account"
        composeRule.onNodeWithText(expectedBadge).assertIsDisplayed()
        composeRule.onNodeWithContentDescription("Login username").performTextInput(testUser())
        composeRule.onNodeWithContentDescription("Login password").performTextInput(testToken())
        composeRule.onNodeWithContentDescription("Sign In").performClick()

        if (BuildConfig.IS_TEAMMATE_APP) {
            composeRule.waitUntil(timeoutMillis = 10_000) {
                val welcomeShown = composeRule.onAllNodesWithText(
                    "I am FRIDAY, Ajay's personal assistant. If you have access to me, it means you are very special to Ajay."
                ).fetchSemanticsNodes().isNotEmpty()
                val regularGreetingShown = composeRule.onAllNodesWithText("Hii").fetchSemanticsNodes().isNotEmpty()
                welcomeShown || regularGreetingShown
            }
            composeRule.onAllNodesWithText("Call").fetchSemanticsNodes().let { assertTrue(it.isEmpty()) }
        } else {
            composeRule.waitUntil(timeoutMillis = 10_000) {
                composeRule.onAllNodesWithText("Hii Sir").fetchSemanticsNodes().isNotEmpty()
            }
            composeRule.onNodeWithText("How can I help you?").assertIsDisplayed()
            composeRule.onNodeWithContentDescription("Open Call and Emergency Stop screen")
                .assertIsDisplayed()
                .assertHasClickAction()
        }

        composeRule.onAllNodesWithText("FRIDAY").onFirst().assertIsDisplayed()
        composeRule.onNodeWithContentDescription("Attach file").assertIsDisplayed().assertHasClickAction()
        composeRule.onNodeWithContentDescription("Send message to outbox").assertIsDisplayed()

        composeRule.onNodeWithContentDescription("Open sidebar").performClick()
        composeRule.waitForIdle()
        composeRule.onNodeWithText("New Chat").assertIsDisplayed()
        composeRule.onNodeWithText("Recent Chats").assertIsDisplayed()
        if (BuildConfig.IS_TEAMMATE_APP) {
            composeRule.onAllNodesWithText("Tasks").fetchSemanticsNodes().let { assertTrue(it.isEmpty()) }
            composeRule.onAllNodesWithText("Devices").fetchSemanticsNodes().let { assertTrue(it.isEmpty()) }
            composeRule.onAllNodesWithText("Memory").fetchSemanticsNodes().let { assertTrue(it.isEmpty()) }
            composeRule.onAllNodesWithText("Settings").fetchSemanticsNodes().let { assertTrue(it.isEmpty()) }
        } else {
            composeRule.onNodeWithText("Tasks").assertIsDisplayed()
            composeRule.onNodeWithText("Devices").assertIsDisplayed()
            composeRule.onNodeWithText("Memory").assertIsDisplayed()
            composeRule.onNodeWithText("Settings").assertIsDisplayed()
        }
    }
}
