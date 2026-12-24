package com.ajay.friday

import android.Manifest
import android.graphics.Color as AndroidColor
import android.os.Build
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.slideOutHorizontally
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Call
import androidx.compose.material.icons.rounded.ChatBubbleOutline
import androidx.compose.material.icons.rounded.Devices
import androidx.compose.material.icons.rounded.Memory
import androidx.compose.material.icons.rounded.Settings
import androidx.compose.material.icons.rounded.TaskAlt
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.NavigationBarItemDefaults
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
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.ajay.friday.data.DecisionCardEntity
import com.ajay.friday.data.DeliveryStage
import com.ajay.friday.data.FridayDatabase
import com.ajay.friday.data.MessageEntity
import com.ajay.friday.data.NotificationHelper
import com.ajay.friday.data.OutboxRepository
import com.ajay.friday.data.SystemClock
import com.ajay.friday.sync.CoordinatorTransport
import com.ajay.friday.sync.DecisionGuard
import com.ajay.friday.sync.EventSync
import com.ajay.friday.sync.HttpCoordinatorTransport
import com.ajay.friday.sync.MockCoordinatorTransport
import com.ajay.friday.sync.RemoteModelRole
import com.ajay.friday.theme.CanvasOffWhite
import com.ajay.friday.theme.FridayTheme
import com.ajay.friday.theme.InkBlack
import com.ajay.friday.theme.InkMuted
import com.ajay.friday.theme.MarvelDarkRed
import com.ajay.friday.theme.MarvelRed
import com.ajay.friday.theme.MarvelSoftRed
import com.ajay.friday.theme.PureWhite
import com.ajay.friday.ui.CallScreen
import com.ajay.friday.ui.ChatScreen
import com.ajay.friday.ui.DeviceScreen
import com.ajay.friday.ui.MemoryScreen
import com.ajay.friday.ui.SettingsScreen
import com.ajay.friday.ui.TasksScreen
import kotlinx.coroutines.launch
import java.util.UUID

enum class FridayTab(val title: String, val icon: ImageVector) {
    CHAT("Chat", Icons.Rounded.ChatBubbleOutline),
    TASKS("Tasks", Icons.Rounded.TaskAlt),
    CALL("Call", Icons.Rounded.Call),
    DEVICES("Devices", Icons.Rounded.Devices),
    MEMORY("Memory", Icons.Rounded.Memory),
    SETTINGS("Settings", Icons.Rounded.Settings),
}

class MainActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge(
            statusBarStyle = SystemBarStyle.dark(AndroidColor.parseColor("#D91E2A")),
            navigationBarStyle = SystemBarStyle.light(AndroidColor.WHITE, AndroidColor.WHITE),
        )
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
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val mockTransport = remember { MockCoordinatorTransport(online = true) }
    val liveTransport = remember { HttpCoordinatorTransport("http://127.0.0.1:18080", "adb-verify-tok") }
    var useLiveServer by remember { mutableStateOf(false) }
    val activeTransport: CoordinatorTransport = if (useLiveServer) liveTransport else mockTransport

    val outboxRepo = remember(db) { OutboxRepository(db, SystemClock) }
    val eventSync = remember(db, activeTransport) { EventSync(db, activeTransport, SystemClock) }
    val decisionGuard = remember(db, activeTransport) { DecisionGuard(db, activeTransport, SystemClock) }

    var activeTab by remember { mutableStateOf(FridayTab.CHAT) }
    var selectedDevice by remember { mutableStateOf("cloud-worker-01") }
    var offlineMode by remember { mutableStateOf(false) }
    var aiAssistEnabled by remember { mutableStateOf(true) }
    var conflictBanner by remember { mutableStateOf("") }
    var notificationStatus by remember { mutableStateOf("") }
    var modelRoles by remember { mutableStateOf<List<RemoteModelRole>>(emptyList()) }

    val notificationPermLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.RequestPermission(),
    ) { granted ->
        if (granted) {
            val res = NotificationHelper.postOrdinaryTestNotification(
                context,
                "FRIDAY Test Notice",
                "Ordinary notification check passed on Android.",
            )
            notificationStatus = res.fold(
                onSuccess = { id -> "Notification posted (id=$id, visibility=PRIVATE)" },
                onFailure = { err -> "Notification blocked: ${err.message}" },
            )
        } else {
            notificationStatus = "POST_NOTIFICATIONS denied by user; inbox fallback remains active."
        }
    }

    val messages by db.messageDao().observeThreadMessages("thread-main").collectAsState(initial = emptyList())
    val outbox by db.outboxDao().observeAll().collectAsState(initial = emptyList())
    val tasks by db.taskDao().observeTasks().collectAsState(initial = emptyList())
    val devices by db.deviceDao().observeDevices().collectAsState(initial = emptyList())
    val decisions by db.decisionDao().observeAll().collectAsState(initial = emptyList())

    LaunchedEffect(Unit) {
        eventSync.syncOnce()
        db.deviceDao().upsertAll(mockTransport.sampleDevices)
        db.taskDao().upsertAll(mockTransport.sampleTasks)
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
        activeTransport.fetchModelRoles().onSuccess { modelRoles = it }
    }

    val pulseAlpha by rememberInfiniteTransition(label = "hdrPulse").animateFloat(
        initialValue = 0.5f,
        targetValue = 1.0f,
        animationSpec = infiniteRepeatable(tween(1100), RepeatMode.Reverse),
        label = "hdrAlpha",
    )

    Scaffold(
        containerColor = CanvasOffWhite,
        topBar = {
            Surface(color = MarvelRed, shadowElevation = 4.dp) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .statusBarsPadding()
                        .padding(horizontal = 14.dp, vertical = 10.dp),
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    FlowRow(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalArrangement = Arrangement.Center,
                    ) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Box(
                                modifier = Modifier
                                    .size(9.dp)
                                    .alpha(pulseAlpha)
                                    .clip(CircleShape)
                                    .background(PureWhite),
                            )
                            Spacer(Modifier.width(8.dp))
                            Text(
                                text = "FRIDAY • Personal Companion",
                                color = PureWhite,
                                style = MaterialTheme.typography.titleMedium,
                            )
                        }
                        Button(
                            onClick = { activeTab = FridayTab.CALL },
                            colors = ButtonDefaults.buttonColors(containerColor = PureWhite, contentColor = MarvelDarkRed),
                            shape = RoundedCornerShape(999.dp),
                            modifier = Modifier
                                .defaultMinSize(minHeight = 38.dp)
                                .semantics { contentDescription = "Open Call and Emergency Stop screen" },
                        ) {
                            Text("Call / Stop", style = MaterialTheme.typography.labelLarge)
                        }
                    }
                    val activeTask = tasks.firstOrNull()
                    if (activeTask != null) {
                        Text(
                            text = "Active: ${activeTask.taskId} • ${activeTask.state} (${activeTask.executionLocation})",
                            color = PureWhite.copy(alpha = 0.9f),
                            style = MaterialTheme.typography.labelMedium,
                        )
                    }
                }
            }
        },
        bottomBar = {
            Surface(color = PureWhite, shadowElevation = 6.dp) {
                NavigationBar(
                    containerColor = PureWhite,
                    modifier = Modifier.navigationBarsPadding(),
                ) {
                    FridayTab.entries.forEach { tab ->
                        NavigationBarItem(
                            selected = activeTab == tab,
                            onClick = { activeTab = tab },
                            icon = { Icon(tab.icon, contentDescription = tab.title) },
                            label = { Text(tab.title, maxLines = 1) },
                            colors = NavigationBarItemDefaults.colors(
                                selectedIconColor = MarvelRed,
                                selectedTextColor = MarvelRed,
                                indicatorColor = MarvelSoftRed,
                                unselectedIconColor = InkMuted,
                                unselectedTextColor = InkMuted,
                            ),
                        )
                    }
                }
            }
        },
    ) { padding ->
        BoxWithConstraints(
            modifier = Modifier
                .fillMaxSize()
                .padding(padding),
            contentAlignment = Alignment.TopCenter,
        ) {
            val outerPad = if (maxWidth > 600.dp) 16.dp else 0.dp
            Box(modifier = Modifier.widthIn(max = 720.dp).fillMaxSize().padding(horizontal = outerPad)) {
                AnimatedContent(
                    targetState = activeTab,
                    transitionSpec = {
                        val dir = if (targetState.ordinal >= initialState.ordinal) 1 else -1
                        (slideInHorizontally(tween(240, easing = FastOutSlowInEasing)) { w -> dir * (w / 5) } +
                            fadeIn(tween(220))) togetherWith
                            (slideOutHorizontally(tween(180)) { w -> -dir * (w / 6) } +
                                fadeOut(tween(160)))
                    },
                    label = "tabTransition",
                ) { tab ->
                    when (tab) {
                        FridayTab.CHAT -> ChatScreen(
                            threadId = "thread-main",
                            activeDevice = selectedDevice,
                            availableDevices = devices.map { it.deviceId }.ifEmpty { listOf("cloud-worker-01", "linux-laptop-01") },
                            messages = messages,
                            outbox = outbox,
                            conflictBanner = conflictBanner,
                            simulatedMode = activeTransport.isSimulated,
                            aiAssistEnabled = aiAssistEnabled,
                            onToggleAiAssist = { aiAssistEnabled = it },
                            onSelectDevice = { selectedDevice = it },
                            onSendDraft = { text, transcript ->
                                scope.launch {
                                    outboxRepo.enqueueMessage(
                                        threadId = "thread-main",
                                        targetDevice = selectedDevice,
                                        body = text,
                                        transcriptEnabled = transcript,
                                    )
                                    outboxRepo.flushPending(activeTransport)
                                    eventSync.syncOnce().onSuccess { res ->
                                        if (res.conflictNotes.isNotEmpty()) {
                                            conflictBanner = res.conflictNotes.joinToString("; ")
                                        }
                                    }
                                    if (aiAssistEnabled && !offlineMode) {
                                        val purpose = if (text.contains("plan", ignoreCase = true) || text.contains("code", ignoreCase = true)) {
                                            "complex_plan"
                                        } else {
                                            "simple_qa"
                                        }
                                        activeTransport.routeModelMessage(
                                            requestId = "chat-ai-${UUID.randomUUID()}",
                                            prompt = text,
                                            purpose = purpose,
                                            providerGrant = true,
                                        ).onSuccess { reply ->
                                            val tag = if (reply.fallbackUsed) "fallback/${reply.model}" else "${reply.role}/${reply.model}"
                                            db.messageDao().upsertAll(
                                                listOf(
                                                    MessageEntity(
                                                        messageId = "AI-${reply.requestId}",
                                                        threadId = "thread-main",
                                                        clientId = reply.requestId,
                                                        senderDevice = "friday-ai ($tag)",
                                                        body = reply.visibleText,
                                                        seq = System.currentTimeMillis(),
                                                        createdUtc = System.currentTimeMillis(),
                                                        deliveryStage = DeliveryStage.SERVER_ACCEPTED.name,
                                                    )
                                                )
                                            )
                                        }.onFailure { err ->
                                            conflictBanner = "AI route unavailable: ${err.message}"
                                        }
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
                                    activeTransport.cancelTask(id, "owner_stop_button")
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
                                        activeTransport.cancelTask(it.taskId, "emergency_call_stop")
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
                            liveServerMode = useLiveServer,
                            modelRoles = modelRoles,
                            notificationStatus = notificationStatus,
                            onToggleOffline = { isOff ->
                                offlineMode = isOff
                                mockTransport.online = !isOff
                                if (!isOff) {
                                    scope.launch {
                                        outboxRepo.flushPending(activeTransport)
                                        eventSync.syncOnce()
                                    }
                                }
                            },
                            onToggleLiveServer = { live ->
                                useLiveServer = live
                                scope.launch {
                                    activeTransport.fetchModelRoles()
                                        .onSuccess {
                                            modelRoles = it
                                            conflictBanner = if (live) "Connected to live coordinator (keys kept on server)." else "Switched to local mock mode."
                                        }
                                        .onFailure { err ->
                                            conflictBanner = "Live coordinator unreachable: ${err.message}"
                                        }
                                }
                            },
                            onRefreshModels = {
                                scope.launch {
                                    activeTransport.fetchModelRoles()
                                        .onSuccess { modelRoles = it }
                                        .onFailure { err -> conflictBanner = "Role sync failed: ${err.message}" }
                                }
                            },
                            onTestNotification = {
                                if (!NotificationHelper.hasNotificationPermission(context) &&
                                    Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU
                                ) {
                                    notificationPermLauncher.launch(Manifest.permission.POST_NOTIFICATIONS)
                                } else {
                                    val res = NotificationHelper.postOrdinaryTestNotification(
                                        context,
                                        "FRIDAY Test Notice",
                                        "Ordinary notification check passed on Android.",
                                    )
                                    notificationStatus = res.fold(
                                        onSuccess = { id -> "Notification posted (id=$id, visibility=PRIVATE)" },
                                        onFailure = { err -> "Notification blocked: ${err.message}" },
                                    )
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
    }
}
