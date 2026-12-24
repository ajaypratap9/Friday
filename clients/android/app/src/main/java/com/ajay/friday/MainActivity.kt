package com.ajay.friday

import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.ajay.friday.data.DecisionCardEntity
import com.ajay.friday.data.FridayDatabase
import com.ajay.friday.data.OutboxRepository
import com.ajay.friday.data.SystemClock
import com.ajay.friday.sync.DecisionGuard
import com.ajay.friday.sync.EventSync
import com.ajay.friday.sync.MockCoordinatorTransport
import com.ajay.friday.theme.CyanActive
import com.ajay.friday.theme.FridayTheme
import com.ajay.friday.theme.RedStop
import com.ajay.friday.theme.SlateSurface
import com.ajay.friday.theme.WarmWhite
import com.ajay.friday.ui.CallScreen
import com.ajay.friday.ui.ChatScreen
import com.ajay.friday.ui.DeviceScreen
import com.ajay.friday.ui.MemoryScreen
import com.ajay.friday.ui.SettingsScreen
import com.ajay.friday.ui.TasksScreen
import kotlinx.coroutines.launch

enum class FridayTab(val title: String) {
    CHAT("Chat"),
    TASKS("Tasks"),
    CALL("Call"),
    DEVICES("Devices"),
    MEMORY("Memory"),
    SETTINGS("Settings"),
}

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val db = FridayDatabase.openPersistent(applicationContext)
        setContent {
            FridayTheme {
                FridayAppShell(db = db)
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun FridayAppShell(db: FridayDatabase) {
    val scope = rememberCoroutineScope()
    val transport = remember { MockCoordinatorTransport(online = true) }
    val outboxRepo = remember(db) { OutboxRepository(db, SystemClock) }
    val eventSync = remember(db, transport) { EventSync(db, transport, SystemClock) }
    val decisionGuard = remember(db, transport) { DecisionGuard(db, transport, SystemClock) }

    var activeTab by remember { mutableStateOf(FridayTab.CHAT) }
    var selectedDevice by remember { mutableStateOf("cloud-worker-01") }
    var offlineMode by remember { mutableStateOf(false) }
    var conflictBanner by remember { mutableStateOf("") }

    val messages by db.messageDao().observeThreadMessages("thread-main").collectAsState(initial = emptyList())
    val outbox by db.outboxDao().observeAll().collectAsState(initial = emptyList())
    val tasks by db.taskDao().observeTasks().collectAsState(initial = emptyList())
    val devices by db.deviceDao().observeDevices().collectAsState(initial = emptyList())
    val decisions by db.decisionDao().observeAll().collectAsState(initial = emptyList())

    LaunchedEffect(Unit) {
        eventSync.syncOnce()
        db.deviceDao().upsertAll(transport.sampleDevices)
        db.taskDao().upsertAll(transport.sampleTasks)
        db.decisionDao().upsert(
            DecisionCardEntity(
                decisionId = "DEC-DEMO-1",
                taskId = "T17",
                resourceName = "BeUnwrapd Preview Branch",
                changeSummary = "Apply CSS max-width fix on isolated preview branch",
                destination = "cloud-worker-01 (no deploy)",
                actionDigest = "sha256-preview-r1",
                boundRevision = "demo-r1",
                expiresUtc = System.currentTimeMillis() + 300_000L,
            )
        )
    }

    Scaffold(
        topBar = {
            Surface(color = SlateSurface) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 12.dp, vertical = 8.dp),
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    FlowRow(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                    ) {
                        Text(
                            text = "FRIDAY • Personal Companion",
                            color = WarmWhite,
                            style = MaterialTheme.typography.titleMedium,
                        )
                        Button(
                            onClick = { activeTab = FridayTab.CALL },
                            colors = ButtonDefaults.buttonColors(containerColor = RedStop, contentColor = WarmWhite),
                            modifier = Modifier
                                .defaultMinSize(minHeight = 40.dp)
                                .semantics { contentDescription = "Open Call and Emergency Stop screen" },
                        ) {
                            Text("Call / Stop")
                        }
                    }
                    val activeTask = tasks.firstOrNull()
                    if (activeTask != null) {
                        Text(
                            text = "Active Task: ${activeTask.taskId} • ${activeTask.state} (${activeTask.executionLocation})",
                            color = CyanActive,
                            style = MaterialTheme.typography.labelMedium,
                        )
                    }
                }
            }
        },
        bottomBar = {
            NavigationBar {
                FridayTab.entries.forEach { tab ->
                    NavigationBarItem(
                        selected = activeTab == tab,
                        onClick = { activeTab = tab },
                        icon = { Text(tab.title.take(2)) },
                        label = { Text(tab.title) },
                    )
                }
            }
        },
    ) { padding ->
        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(padding),
        ) {
            when (activeTab) {
                FridayTab.CHAT -> ChatScreen(
                    threadId = "thread-main",
                    activeDevice = selectedDevice,
                    availableDevices = devices.map { it.deviceId }.ifEmpty { listOf("cloud-worker-01", "linux-laptop-01") },
                    messages = messages,
                    outbox = outbox,
                    conflictBanner = conflictBanner,
                    simulatedMode = transport.isSimulated,
                    onSelectDevice = { selectedDevice = it },
                    onSendDraft = { text, transcript ->
                        scope.launch {
                            outboxRepo.enqueueMessage(
                                threadId = "thread-main",
                                targetDevice = selectedDevice,
                                body = text,
                                transcriptEnabled = transcript,
                            )
                            outboxRepo.flushPending(transport)
                            eventSync.syncOnce().onSuccess { res ->
                                conflictBanner = res.conflictNotes.joinToString("; ")
                            }
                        }
                    },
                    onOpenThreadOnLinux = {
                        selectedDevice = "linux-laptop-01"
                        activeTab = FridayTab.DEVICES
                    },
                )

                FridayTab.TASKS -> TasksScreen(
                    tasks = tasks,
                    decisions = decisions,
                    nowMs = System.currentTimeMillis(),
                    onCancelTask = { id ->
                        scope.launch {
                            transport.cancelTask(id, "owner_stop_button")
                            db.taskDao().updateState(id, "cancelled", "owner_stop_button", System.currentTimeMillis())
                        }
                    },
                    onDecisionAction = { card, approve ->
                        scope.launch {
                            decisionGuard.submitDecision(
                                decisionId = card.decisionId,
                                presentedDigest = card.actionDigest,
                                presentedRevision = card.boundRevision,
                                approve = approve,
                            )
                        }
                    },
                )

                FridayTab.CALL -> CallScreen(
                    criticalIncidentText = "Staging check pending review. All critical controls remain accessible.",
                    onEmergencyStop = {
                        scope.launch {
                            tasks.firstOrNull()?.let {
                                transport.cancelTask(it.taskId, "emergency_call_stop")
                                db.taskDao().updateState(it.taskId, "cancelled", "emergency_call_stop", System.currentTimeMillis())
                            }
                        }
                    },
                )

                FridayTab.DEVICES -> DeviceScreen(
                    devices = devices,
                    onRequestAccess = { conflictBanner = "Access request prepared for $it." },
                    onSwitchToCloud = {
                        selectedDevice = "cloud-worker-01"
                        activeTab = FridayTab.CHAT
                    },
                    onWaitForDevice = { conflictBanner = "Task kept waiting for $it." },
                    onRevokeDevice = { conflictBanner = "Revoke action requires owner confirmation on $it." },
                )

                FridayTab.MEMORY -> MemoryScreen()

                FridayTab.SETTINGS -> SettingsScreen(
                    offlineMode = offlineMode,
                    onToggleOffline = { isOff ->
                        offlineMode = isOff
                        transport.online = !isOff
                        if (!isOff) {
                            scope.launch {
                                outboxRepo.flushPending(transport)
                                eventSync.syncOnce()
                            }
                        }
                    },
                    onEmergencyPause = {
                        conflictBanner = "Global pause requested."
                    },
                )
            }
        }
    }
}
