package com.ajay.friday

import android.content.Context
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.test.assertHasClickAction
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.unit.Density
import androidx.room.Room
import androidx.sqlite.db.SupportSQLiteDatabase
import androidx.sqlite.db.SupportSQLiteOpenHelper
import androidx.sqlite.db.framework.FrameworkSQLiteOpenHelperFactory
import androidx.test.core.app.ApplicationProvider
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performSemanticsAction
import androidx.compose.ui.unit.dp
import com.ajay.friday.call.CallLifecycleState
import com.ajay.friday.call.CameraChooser
import com.ajay.friday.call.CameraFeedMode
import com.ajay.friday.call.CameraHardwareCaps
import com.ajay.friday.call.IncomingCallCoordinator
import com.ajay.friday.call.LocalCallAudioController
import com.ajay.friday.call.TelecomCallState
import com.ajay.friday.devices.CapabilityRegistry
import com.ajay.friday.devices.ContactActions
import com.ajay.friday.devices.ContactCandidate
import com.ajay.friday.devices.ContactResolution
import com.ajay.friday.devices.ExecutionGateResult
import com.ajay.friday.devices.MicAnswerCheckResult
import com.ajay.friday.devices.NetworkActions
import com.ajay.friday.devices.NotificationFilter
import com.ajay.friday.devices.RawDeviceNotification
import com.ajay.friday.push.OpaqueInviteProcessor
import com.ajay.friday.push.OpaquePushInvite
import com.ajay.friday.data.AdminSession
import com.ajay.friday.data.DecisionCardEntity
import com.ajay.friday.data.DeliveryStage
import com.ajay.friday.data.FakeClock
import com.ajay.friday.data.FridayDatabase
import com.ajay.friday.data.MessageEntity
import com.ajay.friday.data.OutboxRepository
import com.ajay.friday.data.SessionStore
import com.ajay.friday.data.TaskEntity
import com.ajay.friday.sync.CoordinatorTransport
import com.ajay.friday.sync.DecisionGuard
import com.ajay.friday.sync.DecisionOutcome
import com.ajay.friday.sync.EventSync
import com.ajay.friday.sync.MockCoordinatorTransport
import com.ajay.friday.sync.RemoteDeltaPage
import com.ajay.friday.sync.RemoteMessage
import com.ajay.friday.sync.RemoteSnapshot
import com.ajay.friday.sync.RemoteSyncEvent
import com.ajay.friday.theme.FridayTheme
import com.ajay.friday.ui.CallScreen
import com.ajay.friday.ui.TasksScreen
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import java.io.File

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35])
class Phase7AcceptanceTest {
    @get:Rule
    val composeRule = createComposeRule()

    private fun openTempRoom(name: String): Pair<FridayDatabase, File> {
        val ctx = ApplicationProvider.getApplicationContext<Context>()
        val dbFile = File(ctx.filesDir, "test-$name-${System.nanoTime()}.db")
        val db = Room.databaseBuilder(ctx, FridayDatabase::class.java, dbFile.absolutePath)
            .allowMainThreadQueries()
            .build()
        return db to dbFile
    }

    @Test
    fun p07_01_airplaneModeSendRestartAndReconnectSendsOneMessage() = runTest {
        val (db1, dbFile) = openTempRoom("p07-01")
        try {
            val clock = FakeClock(1_766_590_000_000L)
            val transport = MockCoordinatorTransport(online = false)
            val outbox1 = OutboxRepository(db1, clock)

            val draft = outbox1.enqueueMessage(
                threadId = "thread-main",
                targetDevice = "cloud-worker-01",
                body = "BeUnwrapd layout check karo",
            )
            val offlineFlush = outbox1.flushPending(transport)
            assertEquals(0, offlineFlush.acceptedCount)
            assertEquals(1, offlineFlush.pendingRemaining)
            db1.close()

            val ctx = ApplicationProvider.getApplicationContext<Context>()
            val db2 = Room.databaseBuilder(ctx, FridayDatabase::class.java, dbFile.absolutePath)
                .allowMainThreadQueries()
                .build()
            try {
                val persisted = db2.outboxDao().listAllOnce()
                assertEquals(1, persisted.size)
                assertEquals(draft.clientId, persisted[0].clientId)
                assertEquals(DeliveryStage.QUEUED_LOCAL.name, persisted[0].stage)

                transport.online = true
                val outbox2 = OutboxRepository(db2, clock)
                val firstReconnect = outbox2.flushPending(transport)
                val secondReconnect = outbox2.flushPending(transport)

                assertEquals(1, firstReconnect.acceptedCount)
                assertEquals(0, secondReconnect.acceptedCount)

                val snap = transport.fetchSnapshot().getOrThrow()
                assertEquals(1, snap.messages.size)
                assertEquals(draft.clientId, snap.messages[0].clientId)

                val storedOutbox = db2.outboxDao().listAllOnce().single()
                assertEquals(DeliveryStage.SERVER_ACCEPTED.name, storedOutbox.stage)
            } finally {
                db2.close()
            }
        } finally {
            dbFile.delete()
        }
    }

    @Test
    fun p07_02_deletionSurvivesResyncWhenOfflineEditArrives() = runTest {
        val (db, dbFile) = openTempRoom("p07-02")
        try {
            val clock = FakeClock(1_766_590_000_000L)
            db.messageDao().upsertAll(
                listOf(
                    MessageEntity(
                        messageId = "MSG-100",
                        threadId = "thread-main",
                        clientId = "c-100",
                        senderDevice = "linux-1",
                        body = "Original text",
                        seq = 1L,
                        version = 1L,
                        createdUtc = 1_000L,
                    )
                )
            )

            val fakeTransport = object : CoordinatorTransport {
                override val isSimulated = true
                override suspend fun postMessage(
                    threadId: String,
                    clientId: String,
                    body: String,
                    artifactId: String?,
                    targetDevice: String,
                ) = Result.failure<RemoteMessage>(UnsupportedOperationException())

                override suspend fun fetchEvents(afterSeq: Long): Result<RemoteDeltaPage> = Result.success(
                    RemoteDeltaPage(
                        after = afterSeq,
                        cursor = 3L,
                        snapshotRequired = false,
                        events = listOf(
                            RemoteSyncEvent(seq = 2L, kind = "message.deleted", deletedMessageId = "MSG-100", deletedUtc = 2_000L),
                            RemoteSyncEvent(
                                seq = 3L,
                                kind = "message.edited",
                                message = RemoteMessage(
                                    messageId = "MSG-100",
                                    threadId = "thread-main",
                                    clientId = "c-100",
                                    senderDevice = "offline-client",
                                    body = "Stale offline edit must not revive",
                                    seq = 3L,
                                    version = 2L,
                                    createdUtc = 1_000L,
                                ),
                            ),
                        ),
                    )
                )

                override suspend fun fetchSnapshot() = Result.failure<RemoteSnapshot>(UnsupportedOperationException())

                override suspend fun submitDecisionApproval(
                    decisionId: String,
                    actionDigest: String,
                    boundRevision: String,
                    approved: Boolean,
                ) = Result.success(Unit)

                override suspend fun cancelTask(taskId: String, reason: String) = Result.success("cancelled")
            }

            val sync = EventSync(db, fakeTransport, clock)
            val outcome = sync.syncOnce().getOrThrow()
            assertEquals(3L, outcome.newCursor)
            assertTrue(db.messageDao().listActiveOnce().isEmpty())
            assertTrue(outcome.conflictNotes.any { it.contains("MSG-100") })
        } finally {
            db.close()
            dbFile.delete()
        }
    }

    @Test
    fun p07_03_staleDecisionCardApproveAfterExpiryTakesNoActionAndExplains() = runTest {
        val (db, dbFile) = openTempRoom("p07-03")
        try {
            val clock = FakeClock(10_000L)
            var remoteApprovals = 0
            val transport = object : CoordinatorTransport {
                override val isSimulated = true
                override suspend fun postMessage(
                    threadId: String,
                    clientId: String,
                    body: String,
                    artifactId: String?,
                    targetDevice: String,
                ) = Result.failure<RemoteMessage>(UnsupportedOperationException())

                override suspend fun fetchEvents(afterSeq: Long) = Result.failure<RemoteDeltaPage>(UnsupportedOperationException())
                override suspend fun fetchSnapshot() = Result.failure<RemoteSnapshot>(UnsupportedOperationException())

                override suspend fun submitDecisionApproval(
                    decisionId: String,
                    actionDigest: String,
                    boundRevision: String,
                    approved: Boolean,
                ): Result<Unit> {
                    remoteApprovals++
                    return Result.success(Unit)
                }

                override suspend fun cancelTask(taskId: String, reason: String) = Result.success("cancelled")
            }

            val card = DecisionCardEntity(
                decisionId = "DEC-EXP-1",
                taskId = "T17",
                resourceName = "Staging Restart",
                changeSummary = "Restart staging container",
                destination = "staging-worker",
                actionDigest = "dig-1",
                boundRevision = "rev-1",
                expiresUtc = 12_000L,
            )
            db.decisionDao().upsert(card)

            clock.advanceMs(5_000L)
            val guard = DecisionGuard(db, transport, clock)
            val res = guard.submitDecision("DEC-EXP-1", "dig-1", "rev-1", approve = true)

            assertTrue(res is DecisionOutcome.RejectedStaleOrExpired)
            assertEquals(0, remoteApprovals)
            val updated = db.decisionDao().findById("DEC-EXP-1")!!
            assertFalse(updated.consumed)
            assertTrue(updated.statusExplanation.contains("expired", ignoreCase = true))
        } finally {
            db.close()
            dbFile.delete()
        }
    }

    @Test
    fun p07_04_largeTextScaleKeepsIncidentAndStopButtonsReachable() {
        var showCall by mutableStateOf(false)
        val sampleTask = TaskEntity(
            taskId = "T17",
            operation = "project.preview",
            selectedDevice = "cloud-worker-01",
            executionLocation = "Cloud Workspace",
            state = "running",
            evidenceSummary = "Checking 360px overflow",
            lastEvent = "step.claimed",
            expectedNextStep = "Verify screenshot",
            costEstimate = "Mock $0.00",
            updatedUtc = 1_000L,
        )
        composeRule.setContent {
            CompositionLocalProvider(LocalDensity provides Density(density = 1f, fontScale = 2.0f)) {
                FridayTheme {
                    if (!showCall) {
                        TasksScreen(
                            tasks = listOf(sampleTask),
                            decisions = emptyList(),
                            nowMs = 1_000L,
                            onCancelTask = {},
                            onDecisionAction = { _, _ -> },
                        )
                    } else {
                        CallScreen(
                            criticalIncidentText = "Critical production error detected on checkout API.",
                            onEmergencyStop = {},
                        )
                    }
                }
            }
        }
        composeRule.onNodeWithContentDescription("Tasks and browser workspace list")
            .performScrollToNode(hasContentDescription("Stop or cancel task T17"))
        composeRule.onNodeWithContentDescription("Stop or cancel task T17")
            .assertIsDisplayed()
            .assertHasClickAction()

        showCall = true
        composeRule.waitForIdle()
        composeRule.onNodeWithText("[CRITICAL INCIDENT CARD]").performScrollTo().assertIsDisplayed()
        composeRule.onNodeWithContentDescription("Emergency Stop and Hang Up")
            .assertIsDisplayed()
            .assertHasClickAction()
    }

    @Test
    fun roomMigration1To2PreservesStoredHistory() {
        val ctx = ApplicationProvider.getApplicationContext<Context>()
        val dbFile = File(ctx.filesDir, "mig-${System.nanoTime()}.db")
        try {
            val helper = FrameworkSQLiteOpenHelperFactory().create(
                SupportSQLiteOpenHelper.Configuration.builder(ctx)
                    .name(dbFile.absolutePath)
                    .callback(object : SupportSQLiteOpenHelper.Callback(1) {
                        override fun onCreate(db: SupportSQLiteDatabase) {
                            db.execSQL("CREATE TABLE IF NOT EXISTS outbox_messages (clientId TEXT NOT NULL PRIMARY KEY, threadId TEXT NOT NULL, targetDevice TEXT NOT NULL, body TEXT NOT NULL, attachmentRef TEXT, transcriptEnabled INTEGER NOT NULL, stage TEXT NOT NULL, serverMessageId TEXT, serverSeq INTEGER NOT NULL, attempts INTEGER NOT NULL, lastError TEXT, createdUtc INTEGER NOT NULL, updatedUtc INTEGER NOT NULL)")
                            db.execSQL("CREATE TABLE IF NOT EXISTS messages (messageId TEXT NOT NULL PRIMARY KEY, threadId TEXT NOT NULL, clientId TEXT NOT NULL, senderDevice TEXT NOT NULL, body TEXT NOT NULL, artifactId TEXT, seq INTEGER NOT NULL, version INTEGER NOT NULL, createdUtc INTEGER NOT NULL, deletedUtc INTEGER, deliveryStage TEXT NOT NULL)")
                            db.execSQL("CREATE TABLE IF NOT EXISTS tasks (taskId TEXT NOT NULL PRIMARY KEY, operation TEXT NOT NULL, selectedDevice TEXT NOT NULL, executionLocation TEXT NOT NULL, state TEXT NOT NULL, evidenceSummary TEXT NOT NULL, lastEvent TEXT NOT NULL, expectedNextStep TEXT NOT NULL, costEstimate TEXT NOT NULL, updatedUtc INTEGER NOT NULL)")
                            db.execSQL("CREATE TABLE IF NOT EXISTS devices (deviceId TEXT NOT NULL PRIMARY KEY, displayName TEXT NOT NULL, platform TEXT NOT NULL, presenceStatus TEXT NOT NULL, mode TEXT NOT NULL, accessRevision INTEGER NOT NULL, lastConfirmedCapability TEXT NOT NULL, permissionOrigin TEXT NOT NULL, remoteReady INTEGER NOT NULL, lastSeenAgoLabel TEXT NOT NULL, waitingReason TEXT NOT NULL)")
                            db.execSQL("CREATE TABLE IF NOT EXISTS decision_cards (decisionId TEXT NOT NULL PRIMARY KEY, taskId TEXT NOT NULL, resourceName TEXT NOT NULL, changeSummary TEXT NOT NULL, destination TEXT NOT NULL, actionDigest TEXT NOT NULL, expiresUtc INTEGER NOT NULL, consumed INTEGER NOT NULL, statusExplanation TEXT NOT NULL)")
                            db.execSQL("CREATE TABLE IF NOT EXISTS sync_cursor (id INTEGER NOT NULL PRIMARY KEY, lastSeq INTEGER NOT NULL, lastSnapshotUtc INTEGER NOT NULL, conflictSummary TEXT NOT NULL)")
                            db.execSQL("INSERT INTO messages VALUES ('M1','thread-main','c1','phone','Preserved history',NULL,1,1,100,NULL,'SERVER_ACCEPTED')")
                        }

                        override fun onUpgrade(db: SupportSQLiteDatabase, oldVersion: Int, newVersion: Int) {}
                    })
                    .build()
            )
            val v1Db = helper.writableDatabase
            FridayDatabase.MIGRATION_1_2.migrate(v1Db)
            v1Db.query("SELECT body, conflictNote FROM messages WHERE messageId='M1'").use { cursor ->
                assertTrue(cursor.moveToFirst())
                assertEquals("Preserved history", cursor.getString(0))
            }
            FridayDatabase.MIGRATION_2_3.migrate(v1Db)
            v1Db.query("SELECT name FROM sqlite_master WHERE type='table' AND name='chat_threads'").use { t ->
                assertTrue(t.moveToFirst())
            }
            v1Db.close()
        } finally {
            dbFile.delete()
        }
    }

    @Test
    fun museChatEmptyStateAndSidebarOptionsRenderCleanly() {
        val (db, dbFile) = openTempRoom("muse-ui")
        try {
            val session = AdminSession(
                owner = "ajay",
                username = "ajay",
                displayName = "Ajay Pratap Singh",
                role = "admin",
                accessToken = "unit-test-tok",
                coordinatorUrl = "http://127.0.0.1:18080",
                isLiveCoordinator = false,
            )
            composeRule.setContent {
                FridayTheme {
                    FridayAdminShell(db = db, session = session, onSignOut = {})
                }
            }
            composeRule.onAllNodesWithText("FRIDAY").onFirst().assertIsDisplayed()
            composeRule.onNodeWithText("Hii Sir").assertIsDisplayed()
            composeRule.onNodeWithText("How can I help you?").assertIsDisplayed()
            composeRule.onNodeWithContentDescription("Attach file").assertIsDisplayed().assertHasClickAction()
            composeRule.onNodeWithContentDescription("Send message to outbox").assertIsDisplayed()
            composeRule.onNodeWithContentDescription("Open Call and Emergency Stop screen").assertIsDisplayed().assertHasClickAction()

            composeRule.onNodeWithContentDescription("Open sidebar").performClick()
            composeRule.waitForIdle()
            composeRule.onNodeWithText("New Chat").assertIsDisplayed()
            composeRule.onNodeWithText("Tasks").assertIsDisplayed()
            composeRule.onNodeWithText("Devices").assertIsDisplayed()
            composeRule.onNodeWithText("Memory").assertIsDisplayed()
            composeRule.onNodeWithText("Settings").assertIsDisplayed()
            composeRule.onNodeWithText("Recent Chats").assertIsDisplayed()
            composeRule.onNodeWithText("Ajay Pratap Singh").assertIsDisplayed()
        } finally {
            db.close()
            dbFile.delete()
        }
    }

    @Test
    fun teammateModeHidesAdminScreensAndShowsOneTimeGreeting() {
        val ctx = ApplicationProvider.getApplicationContext<Context>()
        SessionStore.clearAllForTests(ctx)
        val (db, dbFile) = openTempRoom("teammate-ui")
        try {
            val session = AdminSession(
                owner = "team:rahul",
                username = "rahul",
                displayName = "Rahul Team",
                role = "teammate",
                accessToken = "team-unit-tok",
                coordinatorUrl = "http://127.0.0.1:18080",
                isLiveCoordinator = false,
            )
            composeRule.setContent {
                FridayTheme {
                    FridayAdminShell(db = db, session = session, isTeammateMode = true, onSignOut = {})
                }
            }
            composeRule.waitUntil(timeoutMillis = 3_000) {
                runCatching {
                    composeRule.onNodeWithText(
                        "I am FRIDAY, Ajay's personal assistant. If you have access to me, it means you are very special to Ajay."
                    ).assertIsDisplayed()
                    true
                }.getOrDefault(false)
            }
            composeRule.onNodeWithContentDescription("Open Call and Emergency Stop screen").assertIsDisplayed().assertHasClickAction()

            composeRule.onNodeWithContentDescription("Open sidebar").performClick()
            composeRule.waitUntil(timeoutMillis = 3_000) {
                runCatching {
                    composeRule.onNodeWithText("New Chat").getUnclippedBoundsInRoot().left >= 0.dp
                }.getOrDefault(false)
            }
            composeRule.onNodeWithText("New Chat").assertIsDisplayed()
            composeRule.onNodeWithText("Recent Chats").assertIsDisplayed()
            composeRule.onAllNodesWithText("Tasks").fetchSemanticsNodes().let { assertTrue(it.isEmpty()) }
            composeRule.onAllNodesWithText("Devices").fetchSemanticsNodes().let { assertTrue(it.isEmpty()) }
            composeRule.onAllNodesWithText("Memory").fetchSemanticsNodes().let { assertTrue(it.isEmpty()) }
            composeRule.onAllNodesWithText("Settings").fetchSemanticsNodes().let { assertTrue(it.isEmpty()) }

            composeRule.onNodeWithText("New Chat").performSemanticsAction(SemanticsActions.OnClick)
            composeRule.waitUntil(timeoutMillis = 3_000) {
                runCatching {
                    composeRule.onNodeWithText("Hii").assertIsDisplayed()
                    true
                }.getOrDefault(false)
            }
            composeRule.onNodeWithText("Hii").assertIsDisplayed()
        } finally {
            SessionStore.clearAllForTests(ctx)
            db.close()
            dbFile.delete()
        }
    }

    @Test
    fun teammateSubsequentLoginsDoNotCreateSecondWelcomeChat() {
        val ctx = ApplicationProvider.getApplicationContext<Context>()
        SessionStore.clearAllForTests(ctx)
        val (db, dbFile) = openTempRoom("teammate-relogin")
        var mountShell by mutableStateOf(true)
        try {
            var authKey by mutableStateOf("tok-1")
            composeRule.setContent {
                FridayTheme {
                    if (mountShell) {
                        val session = AdminSession(
                            owner = "team:rahul",
                            username = "rahul",
                            displayName = "Rahul Team",
                            role = "teammate",
                            accessToken = authKey,
                            coordinatorUrl = "http://127.0.0.1:18080",
                            isLiveCoordinator = false,
                        )
                        FridayAdminShell(db = db, session = session, isTeammateMode = true, onSignOut = {})
                    }
                }
            }
            composeRule.waitUntil(timeoutMillis = 3_000) {
                runCatching {
                    composeRule.onNodeWithText(
                        "I am FRIDAY, Ajay's personal assistant. If you have access to me, it means you are very special to Ajay."
                    ).assertIsDisplayed()
                    true
                }.getOrDefault(false)
            }
            // Simulate sign-out & second login: SessionStore.clear MUST preserve one-time welcome flag.
            SessionStore.clear(ctx)
            assertTrue(SessionStore.hasShownTeammateWelcome(ctx))
            authKey = "tok-2"
            composeRule.waitForIdle()
            kotlinx.coroutines.runBlocking {
                val threads = db.threadDao().listThreadsOnce()
                assertEquals("Must create exactly one welcome thread ever across logins", 1, threads.size)
            }
            // Unmount Compose so Room Flow coroutines cancel cleanly before closing the SQLite pool.
            mountShell = false
            composeRule.waitForIdle()
            Thread.sleep(100)
        } finally {
            SessionStore.clearAllForTests(ctx)
            db.close()
            dbFile.delete()
        }
    }

    @Test
    fun phase8MemoryEditorShowsFactsWhyAndReminderShift() {
        val (db, dbFile) = openTempRoom("phase8-ui")
        try {
            val session = AdminSession(
                owner = "ajay",
                username = "ajay",
                displayName = "Ajay Pratap Singh",
                role = "admin",
                accessToken = "p8-test-tok",
                coordinatorUrl = "http://127.0.0.1:18080",
                isLiveCoordinator = false,
            )
            composeRule.setContent {
                FridayTheme {
                    FridayAdminShell(db = db, session = session, isTeammateMode = false, onSignOut = {})
                }
            }
            composeRule.onNodeWithContentDescription("Open sidebar").performClick()
            composeRule.waitUntil(timeoutMillis = 3_000) {
                runCatching {
                    composeRule.onNodeWithText("Memory").getUnclippedBoundsInRoot().left >= 0.dp
                }.getOrDefault(false)
            }
            composeRule.onNodeWithText("Memory").performSemanticsAction(SemanticsActions.OnClick)
            composeRule.waitUntil(timeoutMillis = 3_000) {
                runCatching {
                    composeRule.onNodeWithText("Memory Overview").assertIsDisplayed()
                    true
                }.getOrDefault(false)
            }
            composeRule.onNodeWithContentDescription("Memory list")
                .performScrollToNode(hasText("Call owner Ajay • Default concise Hinglish replies"))
            composeRule.onNodeWithText("Call owner Ajay • Default concise Hinglish replies").assertIsDisplayed()
            composeRule.onNodeWithContentDescription("Memory list")
                .performScrollToNode(hasText("Presentation"))
            composeRule.onNodeWithText("Presentation").assertIsDisplayed()
            composeRule.onNodeWithContentDescription("Memory list")
                .performScrollToNode(hasContentDescription("Export memory and backup policy"))
            composeRule.onNodeWithContentDescription("Export memory and backup policy").performClick()
            composeRule.waitUntil(timeoutMillis = 3_000) {
                runCatching {
                    composeRule.onNodeWithContentDescription("Memory list")
                        .performScrollToNode(hasText("Exported 2 items", substring = true))
                    composeRule.onNodeWithText("Exported 2 items", substring = true).assertIsDisplayed()
                    true
                }.getOrDefault(false)
            }
        } finally {
            db.close()
            dbFile.delete()
        }
    }

    @Test
    fun phase9LayoutCheckAndLiveTakeoverControlsWork() {
        val (db, dbFile) = openTempRoom("phase9-ui")
        try {
            val session = AdminSession(
                owner = "ajay",
                username = "ajay",
                displayName = "Ajay Pratap Singh",
                role = "admin",
                accessToken = "p9-test-tok",
                coordinatorUrl = "http://127.0.0.1:18080",
                isLiveCoordinator = false,
            )
            composeRule.setContent {
                FridayTheme {
                    FridayAdminShell(db = db, session = session, isTeammateMode = false, onSignOut = {})
                }
            }
            composeRule.onNodeWithContentDescription("Open sidebar").performClick()
            composeRule.waitUntil(timeoutMillis = 3_000) {
                runCatching {
                    composeRule.onNodeWithText("Tasks").getUnclippedBoundsInRoot().left >= 0.dp
                }.getOrDefault(false)
            }
            composeRule.onNodeWithText("Tasks").performSemanticsAction(SemanticsActions.OnClick)
            composeRule.waitUntil(timeoutMillis = 3_000) {
                runCatching {
                    composeRule.onNodeWithText("Cloud Workspace").assertIsDisplayed()
                    true
                }.getOrDefault(false)
            }

            composeRule.onNodeWithContentDescription("Tasks and browser workspace list")
                .performScrollToNode(hasContentDescription("Run 360px checkout layout check"))
            composeRule.onNodeWithContentDescription("Run 360px checkout layout check").performClick()
            composeRule.waitUntil(timeoutMillis = 3_000) {
                runCatching {
                    composeRule.onNodeWithContentDescription("Tasks and browser workspace list")
                        .performScrollToNode(hasText("Publish: Disabled", substring = true))
                    composeRule.onNodeWithText("Publish: Disabled", substring = true).assertIsDisplayed()
                    composeRule.onNodeWithContentDescription("Tasks and browser workspace list")
                        .performScrollToNode(hasContentDescription("Pause browser for manual takeover"))
                    composeRule.onNodeWithContentDescription("Pause browser for manual takeover").assertIsDisplayed()
                    true
                }.getOrDefault(false)
            }

            composeRule.onNodeWithContentDescription("Pause browser for manual takeover").performClick()
            composeRule.waitUntil(timeoutMillis = 3_000) {
                runCatching {
                    composeRule.onNodeWithContentDescription("Tasks and browser workspace list")
                        .performScrollToNode(hasText("Paused (Safe)"))
                    composeRule.onNodeWithText("Paused (Safe)").assertIsDisplayed()
                    composeRule.onNodeWithText("Snapshots suspended", substring = true).assertIsDisplayed()
                    true
                }.getOrDefault(false)
            }

            composeRule.onNodeWithContentDescription("Tasks and browser workspace list")
                .performScrollToNode(hasContentDescription("Resume browser automation"))
            composeRule.onNodeWithContentDescription("Resume browser automation").performClick()
            composeRule.waitUntil(timeoutMillis = 3_000) {
                runCatching {
                    composeRule.onNodeWithContentDescription("Tasks and browser workspace list")
                        .performScrollToNode(hasText("Automation active", substring = true))
                    composeRule.onNodeWithText("Automation active", substring = true).assertIsDisplayed()
                    true
                }.getOrDefault(false)
            }

            composeRule.onNodeWithContentDescription("Tasks and browser workspace list")
                .performScrollToNode(hasContentDescription("Stop browser session"))
            composeRule.onNodeWithContentDescription("Stop browser session").performClick()
            composeRule.waitUntil(timeoutMillis = 3_000) {
                runCatching {
                    composeRule.onNodeWithContentDescription("Tasks and browser workspace list")
                        .performScrollToNode(hasText("Stopped"))
                    composeRule.onNodeWithText("Stopped").assertIsDisplayed()
                    true
                }.getOrDefault(false)
            }
        } finally {
            db.close()
            dbFile.delete()
        }
    }

    @Test
    fun phase10AudioControllerAndCameraChooserMeetP10AcceptanceCases() {
        // P10-01: Interrupt and change target -> stale reply rejected, buffer cleared.
        val ctrl = LocalCallAudioController()
        val s1 = ctrl.startCall(sessionId = "LV-TEST-1", micPermitted = true, startMuted = false)
        assertEquals(1L, s1.turnGeneration)
        assertTrue(s1.micActive)
        assertTrue(ctrl.enqueueReply(turnGen = 1L, target = "Presentation", replyText = "Checking Presentation"))
        val pivoted = ctrl.interruptAndPivot("BeUnwrapd")
        assertEquals(2L, pivoted.turnGeneration)
        assertEquals(0, pivoted.queuedReplyChunks)
        assertFalse(pivoted.playbackActive)
        assertFalse("Stale turn gen 1 must be rejected", ctrl.enqueueReply(turnGen = 1L, target = "Presentation", replyText = "stale"))

        // P10-02: Camera denied -> audio stays active with camera off.
        val deniedCam = CameraChooser.select(
            CameraFeedMode.FRONT,
            CameraHardwareCaps(hasFront = true, hasRear = true, supportsConcurrentDual = false, cameraPermitted = false),
        )
        assertEquals(CameraFeedMode.OFF, deniedCam.activeMode)
        assertTrue(deniedCam.permissionDenied)
        assertEquals(0, deniedCam.sampledFps)

        // P10-03: Dual unavailable -> single front + flip control at 1 FPS without crash.
        val dualFallback = CameraChooser.select(
            CameraFeedMode.DUAL_COMPOSITE,
            CameraHardwareCaps(hasFront = true, hasRear = true, supportsConcurrentDual = false, cameraPermitted = true),
        )
        assertEquals(CameraFeedMode.FRONT, dualFallback.activeMode)
        assertTrue(dualFallback.flipControlOffered)
        assertTrue(dualFallback.dualFallbackUsed)
        assertEquals(1, dualFallback.sampledFps)
        val flipped = CameraChooser.flip(
            dualFallback.activeMode,
            CameraHardwareCaps(hasFront = true, hasRear = true, supportsConcurrentDual = false, cameraPermitted = true),
        )
        assertEquals(CameraFeedMode.REAR, flipped.activeMode)

        // P10-04: Hang up during reconnect -> no late microphone restart.
        val dropping = ctrl.onTransportDropped()
        assertEquals(CallLifecycleState.RECONNECTING, dropping.lifecycle)
        assertTrue(dropping.offerTextFallback)
        val hungUp = ctrl.hangUp()
        assertEquals(CallLifecycleState.CLOSED, hungUp.lifecycle)
        assertFalse(hungUp.micActive)
        assertFalse("Late reconnect must NOT restart mic", ctrl.onLateReconnect(micPermitted = true))
        assertFalse(ctrl.snapshot.micActive)
    }

    @Test
    fun phase10LiveCallUiStartsMutedInteractsPivotsAndEndsCleanly() {
        val (db, dbFile) = openTempRoom("phase10-ui")
        var mountShell by mutableStateOf(true)
        try {
            val session = AdminSession(
                owner = "ajay",
                username = "ajay",
                displayName = "Ajay Pratap Singh",
                role = "admin",
                accessToken = "p10-test-tok",
                coordinatorUrl = "http://127.0.0.1:18080",
                isLiveCoordinator = false,
            )
            composeRule.setContent {
                FridayTheme {
                    if (mountShell) {
                        FridayAdminShell(db = db, session = session, isTeammateMode = false, onSignOut = {})
                    }
                }
            }

            composeRule.onNodeWithContentDescription("Open Call and Emergency Stop screen").performClick()
            composeRule.waitUntil(timeoutMillis = 3_000) {
                runCatching {
                    composeRule.onNodeWithText("FRIDAY Live Call").assertIsDisplayed()
                    true
                }.getOrDefault(false)
            }
            composeRule.onNodeWithText("Ready (Muted Default)").assertIsDisplayed()

            composeRule.onNodeWithContentDescription("Start live voice call").performClick()
            composeRule.waitUntil(timeoutMillis = 5_000) {
                runCatching {
                    composeRule.onNodeWithText("Live • Gen 1").assertIsDisplayed()
                    true
                }.getOrDefault(false)
            }
            composeRule.onNodeWithText("Mic: Muted").assertIsDisplayed()

            composeRule.onNodeWithContentDescription("Toggle call microphone").performClick()
            composeRule.waitUntil(timeoutMillis = 5_000) {
                runCatching {
                    composeRule.onNodeWithText("Mic: Live").assertIsDisplayed()
                    true
                }.getOrDefault(false)
            }

            // Video camera request with denied Robolectric permission keeps voice audio live.
            composeRule.onNodeWithContentDescription("Toggle call camera").performClick()
            composeRule.waitUntil(timeoutMillis = 5_000) {
                runCatching {
                    composeRule.onNodeWithText("Camera denied — voice audio active with camera off")
                        .performScrollTo()
                        .assertIsDisplayed()
                    composeRule.onNodeWithText("Mic: Live").assertIsDisplayed()
                    true
                }.getOrDefault(false)
            }

            composeRule.onNodeWithContentDescription("Emergency Stop and Hang Up").performClick()
            composeRule.waitUntil(timeoutMillis = 8_000) {
                runCatching {
                    composeRule.onNodeWithText("Hii Sir").assertIsDisplayed()
                    true
                }.getOrDefault(false)
            }
            mountShell = false
            composeRule.waitForIdle()
            Thread.sleep(100)
        } finally {
            db.close()
            dbFile.delete()
        }
    }

    @Test
    fun phase11IncomingCallPriorityInviteAtomicClaimAndExpiredPushGuard() {
        val ctx = ApplicationProvider.getApplicationContext<Context>()
        val coordinator = IncomingCallCoordinator()

        // P11-01: Low event emits one chat item and leaves Telecom idle.
        val lowSnap = coordinator.recordLowEventChatNotice("Build finished")
        assertEquals(TelecomCallState.IDLE, lowSnap.telecomState)
        assertEquals(1, lowSnap.chatFeedItems.size)

        // P11-04: Delayed push arriving past expiresUtc produces ZERO ringing and saves missed card.
        val staleInvite = OpaquePushInvite(
            callId = "CAL-STALE-11",
            expiresUtc = 10_000L,
            ttlSeconds = 35,
        )
        val staleOutcome = OpaqueInviteProcessor.receivePushInvite(
            context = ctx,
            invite = staleInvite,
            nowMs = 45_000L,
            ownerCallEnabled = true,
            postSystemNotification = true,
        )
        assertTrue(staleOutcome.expiredRejected)
        assertTrue(staleOutcome.phantomRingPrevented)
        assertFalse(staleOutcome.ringingPosted)
        assertTrue(staleOutcome.inboxFallbackCard != null)

        // P11-03: Losing race to sibling device dismisses ringing cleanly and releases audio focus.
        val freshInvite = OpaquePushInvite(callId = "CAL-LIVE-11", expiresUtc = 90_000L)
        val offered = coordinator.onIncomingInviteOffered(freshInvite, nowMs = 60_000L)
        assertEquals(TelecomCallState.OFFERED_RINGING, offered.telecomState)
        val dismissed = coordinator.onAnswerLostToSiblingDevice("Claimed by oneplus-phone")
        assertEquals(TelecomCallState.CONFLICT_DISMISSED, dismissed.telecomState)
        assertFalse(dismissed.audioFocusHeld)
    }

    @Test
    fun phase11CallScreenIncomingInviteAnswerVideoConsentAndDeclineWork() {
        val ctx = ApplicationProvider.getApplicationContext<Context>()
        val coord = IncomingCallCoordinator()
        val invite = OpaquePushInvite(
            callId = "CALL-P11-UI",
            expiresUtc = System.currentTimeMillis() + 35_000L,
            ttlSeconds = 35,
            privacySafeTitle = "FRIDAY Priority Call",
        )
        var snapshot by mutableStateOf(coord.onIncomingInviteOffered(invite, System.currentTimeMillis()))

        composeRule.setContent {
            FridayTheme {
                com.ajay.friday.ui.CallScreen(
                    criticalIncidentText = "Confirmed production checkout incident",
                    incomingSnapshot = snapshot,
                    onAnswerIncomingInvite = {
                        snapshot = coord.onAnswerAccepted(
                            claimedBy = "android-cph2613",
                            mediaTicket = "ticket-p11",
                        )
                    },
                    onEnableSeparateVideo = {
                        snapshot = coord.grantSeparateVideoConsent()
                    },
                    onDeclineIncomingInvite = {
                        snapshot = coord.onDeclinedOrMissed(
                            reason = "declined",
                            facts = "Declined",
                            nextAction = "Review",
                            nowMs = System.currentTimeMillis(),
                        )
                    },
                    onEmergencyStop = {},
                )
            }
        }

        composeRule.onNodeWithText("FRIDAY Priority Call").performScrollTo().assertIsDisplayed()
        composeRule.onNodeWithContentDescription("Answer incoming priority call")
            .performScrollTo()
            .performClick()
        composeRule.waitUntil(timeoutMillis = 3_000) {
            runCatching {
                composeRule.onNodeWithText("Video: Off (separate consent)", substring = true)
                    .performScrollTo()
                    .assertIsDisplayed()
                true
            }.getOrDefault(false)
        }

        composeRule.onNodeWithContentDescription("Grant separate video consent")
            .performScrollTo()
            .performClick()
        composeRule.waitUntil(timeoutMillis = 3_000) {
            runCatching {
                composeRule.onNodeWithText("Video: Enabled", substring = true)
                    .performScrollTo()
                    .assertIsDisplayed()
                true
            }.getOrDefault(false)
        }
    }

    @Test
    fun phase12CapabilitiesRevocationDisambiguationPickerAndLocalHotspot() {
        val ctx = ApplicationProvider.getApplicationContext<Context>()
        val reg = CapabilityRegistry()
        reg.recheckAll(
            context = ctx,
            notificationListenerEnabled = true,
            permissionsOverride = mapOf(
                android.Manifest.permission.RECORD_AUDIO to true,
                android.Manifest.permission.BLUETOOTH_CONNECT to true,
            ),
        )
        assertTrue(reg.coarseCapabilitiesForVps().contains("mic:granted"))

        // Reproducible drill: revoke mic locally + stale request expiry must fail closed.
        reg.recheckAll(
            context = ctx,
            notificationListenerEnabled = true,
            permissionsOverride = mapOf(android.Manifest.permission.RECORD_AUDIO to false),
        )
        val deniedMic = reg.checkBeforeExecute("mic", isForegroundVisible = true, requestExpiresUtc = 50_000L, nowMs = 10_000L)
        assertTrue(deniedMic is ExecutionGateResult.Denied && deniedMic.code == "PERMISSION_REVOKED_LOCALLY")
        val expiredReq = reg.checkBeforeExecute("bluetooth_audio", isForegroundVisible = true, requestExpiresUtc = 5_000L, nowMs = 10_000L)
        assertTrue(expiredReq is ExecutionGateResult.Denied && expiredReq.code == "REQUEST_EXPIRED")

        // P12-01: Revoked mic limitation explained honestly with zero background capture.
        val micLimited = NetworkActions.checkMicBeforeAnswer(micGranted = false, isForegroundVisible = true)
        assertTrue(micLimited is MicAnswerCheckResult.Limited && micLimited.code == "MIC_PERMISSION_REVOKED")

        // P12-02: Duplicate contacts sharing a name require local disambiguation.
        val contacts = ContactActions()
        val res = contacts.resolveDraftContact(
            "Rahul",
            listOf(
                ContactCandidate("1", "Rahul Verma (Work)", "+91-98xxx-111", "content://contacts/1"),
                ContactCandidate("2", "Rahul Verma (Personal)", "+91-98xxx-222", "content://contacts/2"),
            ),
        )
        assertTrue(res is ContactResolution.NeedsDisambiguation && res.candidates.size == 2)

        // Notification privacy filter rejects OTP & banking messages, allows clean allowlisted chat.
        val notifFilter = NotificationFilter()
        val otpBlocked = notifFilter.filterNotification(RawDeviceNotification("com.whatsapp", "Verify", "Your OTP is 482910"))
        assertFalse(otpBlocked.allowed)
        assertEquals("SENSITIVE_OTP_OR_FINANCIAL_EXCLUDED", otpBlocked.blockedReason)
        val allowedMsg = notifFilter.filterNotification(RawDeviceNotification("com.whatsapp", "Team", "Meet at 4 PM"))
        assertTrue(allowedMsg.allowed)

        // P12-03: Unsupported BT audio profile opens system picker instead of claiming connected.
        val earbuds = NetworkActions.requestBluetoothAudioConnect("Owner Buds", bluetoothConnectGranted = true, supportsDirectProfileApi = false, sdkInt = 35)
        assertFalse(earbuds.directConnected)
        assertTrue(earbuds.openSystemPicker && earbuds.unsupportedProfile)

        // P12-04: Local-only hotspot NEVER falsely claims Internet sharing.
        val localHs = NetworkActions.evaluateHotspotState(localOnlyHotspotActive = true, internetTetherActive = false, carrierProvisioned = false, sdkInt = 35)
        assertEquals("local_only", localHs.status)
        assertFalse(localHs.hasInternetSharing)

        // Wi-Fi toggle warns when it is the active management connection.
        val wifiWarn = NetworkActions.requestWifiSettingsPanel(isActiveManagementRoute = true, sdkInt = 35)
        assertTrue(wifiWarn.requiresSystemPanel && wifiWarn.warnManagementDrop)
    }

    @Test
    fun phase12DeviceScreenUtilityControlsAndSyncWork() {
        val (db, dbFile) = openTempRoom("phase12-ui")
        try {
            val session = AdminSession(
                owner = "ajay",
                username = "ajay",
                displayName = "Ajay Pratap Singh",
                role = "admin",
                accessToken = "p12-test-tok",
                coordinatorUrl = "http://127.0.0.1:18080",
                isLiveCoordinator = false,
            )
            composeRule.setContent {
                FridayTheme {
                    FridayAdminShell(db = db, session = session, isTeammateMode = false, onSignOut = {})
                }
            }

            composeRule.onNodeWithContentDescription("Open sidebar").performClick()
            composeRule.waitUntil(timeoutMillis = 3_000) {
                runCatching {
                    composeRule.onNodeWithText("Devices").getUnclippedBoundsInRoot().left >= 0.dp
                }.getOrDefault(false)
            }
            composeRule.onNodeWithText("Devices").performSemanticsAction(SemanticsActions.OnClick)
            composeRule.waitUntil(timeoutMillis = 3_000) {
                runCatching {
                    composeRule.onNodeWithText("Connected Devices").assertIsDisplayed()
                    true
                }.getOrDefault(false)
            }
            composeRule.onNodeWithContentDescription("Devices and utility controls list")
                .performScrollToNode(hasText("Permissions & Utilities"))
            composeRule.onNodeWithText("Permissions & Utilities").assertIsDisplayed()

            composeRule.onNodeWithContentDescription("Devices and utility controls list")
                .performScrollToNode(hasContentDescription("Recheck and sync capabilities"))
            composeRule.onNodeWithContentDescription("Recheck and sync capabilities").performClick()
            composeRule.waitUntil(timeoutMillis = 3_000) {
                runCatching {
                    composeRule.onNodeWithContentDescription("Devices and utility controls list")
                        .performScrollToNode(hasText("Synced v2 capabilities", substring = true))
                    composeRule.onNodeWithText("Synced v2 capabilities", substring = true).assertIsDisplayed()
                    true
                }.getOrDefault(false)
            }

            composeRule.onNodeWithContentDescription("Devices and utility controls list")
                .performScrollToNode(hasContentDescription("Draft contact with disambiguation"))
            composeRule.onNodeWithContentDescription("Draft contact with disambiguation").performClick()
            composeRule.waitUntil(timeoutMillis = 3_000) {
                runCatching {
                    composeRule.onNodeWithContentDescription("Devices and utility controls list")
                        .performScrollToNode(hasText("Rahul Verma (Work) (+91-98xxx-111)"))
                    composeRule.onNodeWithText("Rahul Verma (Work) (+91-98xxx-111)").assertIsDisplayed()
                    true
                }.getOrDefault(false)
            }

            composeRule.onNodeWithContentDescription("Devices and utility controls list")
                .performScrollToNode(hasContentDescription("Inspect hotspot and tethering status"))
            composeRule.onNodeWithContentDescription("Inspect hotspot and tethering status").performClick()
            composeRule.waitUntil(timeoutMillis = 3_000) {
                runCatching {
                    composeRule.onNodeWithContentDescription("Devices and utility controls list")
                        .performScrollToNode(hasText("no Internet sharing", substring = true))
                    composeRule.onNodeWithText("no Internet sharing", substring = true).assertIsDisplayed()
                    true
                }.getOrDefault(false)
            }
        } finally {
            db.close()
            dbFile.delete()
        }
    }

    @Test
    fun richMarkdownCodeFormulaBrowserTakeoverAndDeviceDetailRenderCleanly() {
        val sampleFrame = com.ajay.friday.sync.RemoteTakeoverFrame(
            taskId = "TSK-LIVE-1",
            seq = 2L,
            currentUrl = "https://www.youtube.com/watch?v=123",
            statusText = "Playing Marvel trailer",
            taskState = "running",
            takeoverState = "automated",
            snapshotSuspended = false,
            frameJpegBase64 = "",
        )
        var screenState by mutableStateOf(0)
        var takeoverTapped = false
        composeRule.setContent {
            FridayTheme {
                when (screenState) {
                    0 -> com.ajay.friday.ui.RichMarkdownContent(
                        markdown = "## Physics Formula\n\n\$\$E = mc^2\$\$\n\n```kotlin\nfun greet() = \"Hi\"\n```"
                    )
                    1 -> com.ajay.friday.ui.LiveBrowserScreen(
                        taskId = "TSK-LIVE-1",
                        frame = sampleFrame,
                        originUrl = sampleFrame.currentUrl,
                        isTeammateMode = true,
                        notice = "",
                        onBackToChat = {},
                        onPauseTakeover = { takeoverTapped = true },
                        onResumeTakeover = {},
                        onStopTakeover = {},
                        onTapNormalized = { _, _ -> },
                        onSendType = {},
                        onScrollDown = {},
                        onNavigateUrl = {},
                        onGoBackPage = {},
                    )
                    else -> com.ajay.friday.ui.LiveBrowserScreen(
                        taskId = "TSK-LIVE-1",
                        frame = sampleFrame,
                        originUrl = sampleFrame.currentUrl,
                        isTeammateMode = false,
                        notice = "",
                        onBackToChat = {},
                        onPauseTakeover = { takeoverTapped = true },
                        onResumeTakeover = {},
                        onStopTakeover = {},
                        onTapNormalized = { _, _ -> },
                        onSendType = {},
                        onScrollDown = {},
                        onNavigateUrl = {},
                        onGoBackPage = {},
                    )
                }
            }
        }
        composeRule.onNodeWithText("Physics Formula").assertIsDisplayed()
        composeRule.onNodeWithText("E = mc²").assertIsDisplayed()
        composeRule.onNodeWithText("KOTLIN").assertIsDisplayed()

        screenState = 1
        composeRule.waitForIdle()
        composeRule.onNodeWithText("Watch-only mode", substring = true).assertIsDisplayed()
        composeRule.onAllNodesWithText("Take Over").fetchSemanticsNodes().let { assertTrue(it.isEmpty()) }

        screenState = 2
        composeRule.waitForIdle()
        composeRule.onNodeWithText("Take Over").performClick()
        assertTrue(takeoverTapped)
    }

    @Test
    fun richMarkdownLinksTablesLoopingAvatarAndTabbedDeviceDetailWork() {
        val fakeDev = com.ajay.friday.data.DeviceEntity(
            deviceId = "dev-phone-1",
            displayName = "OnePlus CPH2613",
            platform = "android",
            presenceStatus = "connected",
            mode = "remote_ready",
            accessRevision = 2L,
            lastConfirmedCapability = "[\"notifications\",\"contacts\",\"gallery\",\"location\"]",
            permissionOrigin = "Server sync",
            remoteReady = true,
            lastSeenAgoLabel = "now",
        )
        val fakeReport = com.ajay.friday.sync.RemoteDeviceTelemetryReport(
            device = fakeDev,
            owner = "ajay",
            telemetry = listOf(
                com.ajay.friday.sync.RemoteTelemetryCategory(
                    category = "notifications",
                    granted = true,
                    payloadJson = """{"listener_enabled":true,"status":"Live","entries":[{"app":"WhatsApp","title":"Rahul","text":"Meeting at 5"}]}""",
                ),
                com.ajay.friday.sync.RemoteTelemetryCategory(
                    category = "contacts",
                    granted = true,
                    payloadJson = """{"count":1,"entries":[{"name":"Ajay Pratap","number":"+919999999999"}]}""",
                ),
                com.ajay.friday.sync.RemoteTelemetryCategory(
                    category = "location",
                    granted = true,
                    payloadJson = """{"lat":28.6139,"lon":77.2090,"provider":"gps","accuracy_m":12.0}""",
                ),
            ),
        )
        val sampleGallery = List(30) { idx ->
            com.ajay.friday.sync.RemoteGalleryItem(
                index = idx,
                mediaId = "m-$idx",
                filename = "IMG_$idx.jpg",
                thumbBase64 = "",
            )
        }
        val fakePage = com.ajay.friday.sync.RemoteGalleryPage(
            deviceId = "dev-phone-1",
            offset = 0,
            limit = 30,
            total = 45,
            hasMore = true,
            items = sampleGallery,
        )
        var screenMode by mutableStateOf(0)
        var loadMoreClicked = false

        composeRule.setContent {
            FridayTheme {
                when (screenMode) {
                    0 -> androidx.compose.foundation.layout.Column {
                        com.ajay.friday.ui.LoopingVideoAvatar()
                        com.ajay.friday.ui.RichMarkdownContent(
                            markdown = "## Summary [link]\n\nCheck [Marvel Trailer](https://youtube.com/watch?v=abc)\n\n| Item | State |\n| --- | --- |\n| Sync | Live |\n\n> Direct reply mode"
                        )
                    }
                    else -> com.ajay.friday.ui.DeviceDetailScreen(
                        device = fakeDev,
                        report = fakeReport,
                        galleryPage = fakePage,
                        galleryItems = sampleGallery,
                        isLoading = false,
                        errorText = "",
                        isActiveChatTarget = false,
                        onBack = {},
                        onRefresh = {},
                        onLoadMoreGallery = { loadMoreClicked = true },
                        onSendUtilityCommand = {},
                        onUseInChat = {},
                        onRevoke = {},
                    )
                }
            }
        }

        // Verify `[link]` placeholder stripped and clickable link label + table + blockquote render cleanly
        composeRule.onNodeWithText("Summary").assertIsDisplayed()
        composeRule.onNodeWithText("Marvel Trailer", substring = true).assertIsDisplayed()
        composeRule.onNodeWithText("Item").assertIsDisplayed()
        composeRule.onNodeWithText("Live").assertIsDisplayed()
        composeRule.onNodeWithText("Direct reply mode").assertIsDisplayed()

        // Switch to tabbed DeviceDetailScreen and verify all 5 tabs + 30-photo gallery Load More
        screenMode = 1
        composeRule.waitForIdle()
        composeRule.onNodeWithText("Controls").assertIsDisplayed()
        composeRule.onNodeWithText("Remote Utility Controls").assertIsDisplayed()

        composeRule.onNodeWithText("Notifications").performClick()
        composeRule.onNodeWithText("WhatsApp").assertIsDisplayed()

        composeRule.onNodeWithText("Contacts").performClick()
        composeRule.onNodeWithText("Ajay Pratap").assertIsDisplayed()

        composeRule.onNodeWithText("Gallery").performClick()
        composeRule.onNodeWithText("Recent Photos (30 of 45)").assertIsDisplayed()
        composeRule.onNodeWithContentDescription("Device gallery list")
            .performScrollToNode(hasText("Load More Photos (Next 30)"))
        composeRule.onNodeWithText("Load More Photos (Next 30)").performClick()
        assertTrue(loadMoreClicked)

        composeRule.onNodeWithText("Location").performClick()
        composeRule.onNodeWithText("Open in Maps").assertIsDisplayed()
    }

    @Test
    fun phase17BrowserZoomTapMappingDedupeMessageAndDeviceReplaceAll() {
        val mapped = com.ajay.friday.ui.mapZoomedTapToNormalized(
            tap = Offset(500f, 300f),
            containerSize = IntSize(1000, 600),
            zoomScale = 2f,
            panOffset = Offset(0f, 0f),
        )
        assertEquals(0.5f, mapped!!.first, 0.001f)
        assertEquals(0.5f, mapped.second, 0.001f)

        val rightQuarter = com.ajay.friday.ui.mapZoomedTapToNormalized(
            tap = Offset(1000f, 300f),
            containerSize = IntSize(1000, 600),
            zoomScale = 2f,
            panOffset = Offset.Zero,
        )
        assertEquals(0.75f, rightQuarter!!.first, 0.001f)

        kotlinx.coroutines.runBlocking {
            val (db, dbFile) = openTempRoom("phase17-dedupe")
            try {
                db.messageDao().upsertAll(
                    listOf(
                        MessageEntity(
                            messageId = "LOCAL-c1",
                            threadId = "th-1",
                            clientId = "c1",
                            senderDevice = "desktop-linux",
                            body = "hello",
                            seq = 1L,
                            createdUtc = 1L,
                        )
                    )
                )
                db.messageDao().deleteLocalPlaceholder("c1")
                db.messageDao().upsertAll(
                    listOf(
                        MessageEntity(
                            messageId = "MSG-srv-1",
                            threadId = "th-1",
                            clientId = "c1",
                            senderDevice = "desktop-linux",
                            body = "hello",
                            seq = 2L,
                            createdUtc = 1L,
                        )
                    )
                )
                val activeMsgs = db.messageDao().listActiveOnce()
                assertEquals(1, activeMsgs.size)
                assertEquals("MSG-srv-1", activeMsgs.first().messageId)

                val staleDev = com.ajay.friday.data.DeviceEntity(
                    deviceId = "stale-1",
                    displayName = "Stale",
                    platform = "android",
                    presenceStatus = "standby",
                    mode = "remote_ready",
                    accessRevision = 1L,
                    lastConfirmedCapability = "notifications",
                    permissionOrigin = "android",
                    remoteReady = true,
                    lastSeenAgoLabel = "10m ago",
                )
                val realDev = staleDev.copy(deviceId = "real-1", displayName = "Real", presenceStatus = "connected")
                db.deviceDao().upsertAll(listOf(staleDev, realDev))
                db.deviceDao().replaceAll(listOf(realDev))
                val devs = db.deviceDao().listDevicesOnce()
                assertEquals(1, devs.size)
                assertEquals("real-1", devs.first().deviceId)
            } finally {
                db.close()
                dbFile.delete()
            }
        }
    }

    @Test
    fun phase18HapticsAndSunflowerIncomingRingtoneChannelConfigured() {
        val ctx = ApplicationProvider.getApplicationContext<Context>()
        val nm = com.ajay.friday.data.NotificationHelper.ensureChannel(ctx)
        val ch = nm.getNotificationChannel(com.ajay.friday.data.NotificationHelper.CHANNEL_CALL_INVITES)
        assertTrue(ch != null)
        assertTrue(
            ch!!.sound.toString().contains("sunflower_spiderman") ||
                ch.sound.toString().contains(com.ajay.friday.R.raw.sunflower_spiderman.toString())
        )

        val dummyView = android.view.View(ctx)
        com.ajay.friday.ui.FridayHaptics.tap(dummyView)
        com.ajay.friday.ui.FridayHaptics.confirm(dummyView)
        com.ajay.friday.ui.FridayHaptics.toggle(dummyView)
        com.ajay.friday.ui.FridayHaptics.heavy(dummyView)
        com.ajay.friday.ui.FridayHaptics.warning(dummyView)

        com.ajay.friday.call.CallRingtoneController.startRinging(ctx)
        com.ajay.friday.call.CallRingtoneController.stopRinging(ctx)
    }

    @Test
    fun phase19PendingCallsServerClockSkewCompensationAndExpiry() {
        val httpServer = com.sun.net.httpserver.HttpServer.create(java.net.InetSocketAddress("127.0.0.1", 0), 0)
        val jsonBody = """
            {
              "server_now_utc": 1000000,
              "pending_calls": [
                {
                  "call_id": "CAL-SKEW-1",
                  "reason": "Ajay asking: Ready?",
                  "state": "offered",
                  "expires_utc": 1090000,
                  "opaque_push": {
                    "call_id": "CAL-SKEW-1",
                    "privacy_safe_title": "FRIDAY Priority Call",
                    "ttl_seconds": 90
                  }
                }
              ]
            }
        """.trimIndent().toByteArray(Charsets.UTF_8)
        httpServer.createContext("/v1/calls/pending") { exchange ->
            exchange.responseHeaders.add("Content-Type", "application/json")
            exchange.sendResponseHeaders(200, jsonBody.size.toLong())
            exchange.responseBody.use { it.write(jsonBody) }
        }
        httpServer.start()
        try {
            val baseUrl = "http://127.0.0.1:${httpServer.address.port}"
            val transport = com.ajay.friday.sync.HttpCoordinatorTransport(
                baseUrl = baseUrl,
                bearerToken = "test-tok",
            )
            val beforeMs = System.currentTimeMillis()
            val pending = kotlinx.coroutines.runBlocking { transport.fetchPendingCalls().getOrThrow() }
            assertEquals(1, pending.size)
            val inv = pending.first()
            assertEquals("CAL-SKEW-1", inv.callId)
            assertEquals(90, inv.ttlSeconds)
            // Even though raw expires_utc (1_090_000L) is far below local epoch time,
            // server_now_utc compensation yields ~now + 90_000ms so incoming ring never rejects.
            assertTrue(inv.expiresUtc >= beforeMs + 85_000L)

            val coord = IncomingCallCoordinator()
            val push = OpaquePushInvite(
                callId = inv.callId,
                expiresUtc = inv.expiresUtc,
                ttlSeconds = inv.ttlSeconds,
                privacySafeTitle = inv.privacySafeTitle,
            )
            val offered = coord.onIncomingInviteOffered(push, nowMs = beforeMs)
            assertEquals(TelecomCallState.OFFERED_RINGING, offered.telecomState)

            // Once adjusted expiry elapses cleanly, offer expires to EXPIRED_MISSED instead of sticking forever.
            val timedOut = coord.expireOfferedInviteIfElapsed(inv.expiresUtc + 1L)
            assertEquals(TelecomCallState.EXPIRED_MISSED, timedOut.telecomState)
            assertEquals(null, timedOut.activeInvite)
        } finally {
            httpServer.stop(0)
        }
    }
}
