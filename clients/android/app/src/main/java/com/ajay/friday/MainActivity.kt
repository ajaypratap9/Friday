package com.ajay.friday

import android.Manifest
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.BitmapFactory
import android.graphics.Color as AndroidColor
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.provider.OpenableColumns
import android.util.Base64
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
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material.icons.rounded.Call
import androidx.compose.material.icons.rounded.CallEnd
import androidx.compose.material.icons.rounded.Menu
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.DrawerValue
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalNavigationDrawer
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.rememberDrawerState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.LifecycleOwner
import com.ajay.friday.call.BackgroundSyncCoordinator
import com.ajay.friday.call.CallForegroundCoordinator
import com.ajay.friday.call.CallLifecycleState
import com.ajay.friday.call.CallRingtoneController
import com.ajay.friday.call.CameraChooser
import com.ajay.friday.call.CameraFeedMode
import com.ajay.friday.call.CameraHardwareCaps
import com.ajay.friday.call.CameraSelectionState
import com.ajay.friday.call.FridayBackgroundSyncService
import com.ajay.friday.call.FridayCallForegroundService
import com.ajay.friday.call.IncomingCallCoordinator
import com.ajay.friday.call.LiveAudioDuplexClient
import com.ajay.friday.call.LiveDuplexCallbacks
import com.ajay.friday.call.LocalCallAudioController
import com.ajay.friday.call.TelecomCallState
import com.ajay.friday.push.OpaqueInviteProcessor
import com.ajay.friday.push.OpaquePushInvite
import com.ajay.friday.data.AdminSession
import com.ajay.friday.data.ChatThreadEntity
import com.ajay.friday.data.DeliveryStage
import com.ajay.friday.data.DeviceEntity
import com.ajay.friday.data.FridayDatabase
import com.ajay.friday.data.MessageEntity
import com.ajay.friday.data.NotificationHelper
import com.ajay.friday.data.OutboxRepository
import com.ajay.friday.data.SessionStore
import com.ajay.friday.data.SystemClock
import com.ajay.friday.data.UserScopes
import com.ajay.friday.devices.CapabilityRegistry
import com.ajay.friday.update.AutoUpdateManager
import com.ajay.friday.devices.ContactActions
import com.ajay.friday.devices.ContactCandidate
import com.ajay.friday.devices.ContactResolution
import com.ajay.friday.devices.MicAnswerCheckResult
import com.ajay.friday.devices.NetworkActions
import com.ajay.friday.devices.TelemetryCollector
import com.ajay.friday.sync.CoordinatorTransport
import com.ajay.friday.sync.DecisionGuard
import com.ajay.friday.sync.EventSync
import com.ajay.friday.sync.HttpCoordinatorTransport
import com.ajay.friday.sync.InlineAttachmentPayload
import com.ajay.friday.sync.MockCoordinatorTransport
import com.ajay.friday.sync.RemoteArtifactItem
import com.ajay.friday.sync.RemoteDeviceTelemetryReport
import com.ajay.friday.sync.RemoteGalleryItem
import com.ajay.friday.sync.RemoteGalleryPage
import com.ajay.friday.sync.RemoteMemoryItem
import com.ajay.friday.sync.RemoteModelRole
import com.ajay.friday.sync.RemoteReminderItem
import com.ajay.friday.sync.RemoteTakeoverFrame
import com.ajay.friday.sync.RemoteTakeoverState
import com.ajay.friday.sync.RemoteUserScopeEntry
import com.ajay.friday.theme.CanvasOffWhite
import com.ajay.friday.theme.EmeraldGreen
import com.ajay.friday.theme.FridayTheme
import com.ajay.friday.theme.HairlineBorder
import com.ajay.friday.theme.InkBlack
import com.ajay.friday.theme.MarvelDarkRed
import com.ajay.friday.theme.MarvelRed
import com.ajay.friday.theme.MarvelSoftRed
import com.ajay.friday.theme.PureWhite
import com.ajay.friday.ui.AttachmentDraft
import com.ajay.friday.ui.CallScreen
import com.ajay.friday.ui.ChatScreen
import com.ajay.friday.ui.DeviceDetailScreen
import com.ajay.friday.ui.DeviceScreen
import com.ajay.friday.ui.FridayHaptics
import com.ajay.friday.ui.LiveBrowserScreen
import com.ajay.friday.ui.LoginScreen
import com.ajay.friday.ui.MemoryScreen
import com.ajay.friday.ui.SettingsScreen
import com.ajay.friday.ui.SidebarDrawerContent
import com.ajay.friday.ui.SplashScreenOverlay
import com.ajay.friday.ui.TasksScreen
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.util.UUID

enum class FridayScreen(val title: String) {
    CHAT("FRIDAY"),
    TASKS("Tasks"),
    DEVICES("Devices"),
    DEVICE_DETAIL("Device Info"),
    MEMORY("Memory"),
    SETTINGS("Settings"),
    CALL("Call"),
    BROWSER_LIVE("Live Browser"),
}

class MainActivity : ComponentActivity() {
    private var pendingNotifCallAction by mutableStateOf<Pair<String, String>?>(null)

    private fun applyLockscreenWakeIfIncomingCall(intent: Intent?) {
        val act = intent?.getStringExtra("friday_call_action").orEmpty().trim()
        val openCall = intent?.getBooleanExtra(FridayCallForegroundService.EXTRA_OPEN_CALL, false) == true
        if ((openCall || act == "answer") && Build.VERSION.SDK_INT >= Build.VERSION_CODES.O_MR1) {
            runCatching {
                setShowWhenLocked(true)
                setTurnScreenOn(true)
            }
        }
    }

    private fun extractNotifCallAction(intent: Intent?) {
        val act = intent?.getStringExtra("friday_call_action").orEmpty().trim()
        val cid = intent?.getStringExtra("friday_call_id").orEmpty().trim()
        if (act.isNotEmpty() && cid.isNotEmpty()) {
            pendingNotifCallAction = act to cid
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge(
            statusBarStyle = SystemBarStyle.light(AndroidColor.WHITE, AndroidColor.WHITE),
            navigationBarStyle = SystemBarStyle.light(AndroidColor.WHITE, AndroidColor.WHITE),
        )
        super.onCreate(savedInstanceState)
        applyLockscreenWakeIfIncomingCall(intent)
        val openCallOnStart = intent?.getBooleanExtra(FridayCallForegroundService.EXTRA_OPEN_CALL, false) == true
        extractNotifCallAction(intent)
        val db = FridayDatabase.openPersistent(applicationContext)
        setContent {
            FridayTheme {
                FridayRoot(
                    db = db,
                    openCallInitially = openCallOnStart,
                    notifCallAction = pendingNotifCallAction,
                    onConsumeNotifCallAction = { pendingNotifCallAction = null },
                )
            }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        applyLockscreenWakeIfIncomingCall(intent)
        extractNotifCallAction(intent)
    }
}

@Composable
fun FridayRoot(
    db: FridayDatabase,
    openCallInitially: Boolean = false,
    notifCallAction: Pair<String, String>? = null,
    onConsumeNotifCallAction: () -> Unit = {},
) {
    val context = LocalContext.current
    val rootView = LocalView.current
    val scope = rememberCoroutineScope()
    var showSplash by remember { mutableStateOf(true) }
    var session by remember { mutableStateOf(SessionStore.load(context)) }
    var isSigningIn by remember { mutableStateOf(false) }
    var loginError by remember { mutableStateOf("") }

    Box(modifier = Modifier.fillMaxSize()) {
        AnimatedContent(
            targetState = session,
            transitionSpec = { fadeIn(tween(220)) togetherWith fadeOut(tween(180)) },
            label = "authSwitch",
        ) { activeSession ->
            if (activeSession == null) {
                LoginScreen(
                    initialUrl = SessionStore.loadCoordinatorUrl(context),
                    isTeammateApp = BuildConfig.IS_TEAMMATE_APP,
                    isLoading = isSigningIn,
                    errorText = loginError,
                    onSignIn = { user, pass, url ->
                        val targetUrl = url.ifBlank { SessionStore.DEFAULT_COORDINATOR_URL }
                        isSigningIn = true
                        loginError = ""
                        scope.launch {
                            val res = HttpCoordinatorTransport(baseUrl = targetUrl, appContext = context).login(user, pass)
                            res.onSuccess { auth ->
                                val expectedRole = if (BuildConfig.IS_TEAMMATE_APP) "teammate" else "admin"
                                if (auth.role != expectedRole) {
                                    loginError = if (BuildConfig.IS_TEAMMATE_APP) {
                                        "Use your teammate credentials for this app."
                                    } else {
                                        "Use admin credentials for this app."
                                    }
                                } else {
                                    val saved = AdminSession(
                                        owner = auth.owner,
                                        username = auth.username,
                                        displayName = auth.displayName,
                                        role = auth.role,
                                        accessToken = auth.accessToken,
                                        coordinatorUrl = targetUrl,
                                        isLiveCoordinator = true,
                                        scopes = auth.scopes,
                                    )
                                    SessionStore.save(context, saved)
                                    session = saved
                                }
                            }.onFailure { err ->
                                loginError = err.message ?: "Unable to connect to coordinator"
                            }
                            isSigningIn = false
                        }
                    },
                )
            } else {
                FridayAdminShell(
                    db = db,
                    session = activeSession,
                    isTeammateMode = BuildConfig.IS_TEAMMATE_APP || activeSession.role == "teammate",
                    openCallInitially = openCallInitially,
                    notifCallAction = notifCallAction,
                    onConsumeNotifCallAction = onConsumeNotifCallAction,
                    onSignOut = {
                        BackgroundSyncCoordinator.stop(context)
                        SessionStore.clear(context)
                        session = null
                    },
                )
            }
        }

        if (showSplash) {
            SplashScreenOverlay(
                appTitle = "FRIDAY",
                subtitle = if (BuildConfig.IS_TEAMMATE_APP) "Team Companion" else "Personal Intelligence",
                onFinished = { showSplash = false },
            )
        }
    }
}

@Composable
fun FridayAdminShell(
    db: FridayDatabase,
    session: AdminSession,
    isTeammateMode: Boolean = false,
    openCallInitially: Boolean = false,
    notifCallAction: Pair<String, String>? = null,
    onConsumeNotifCallAction: () -> Unit = {},
    onSignOut: () -> Unit,
) {
    val context = LocalContext.current
    val rootView = LocalView.current
    val scope = rememberCoroutineScope()
    val drawerState = rememberDrawerState(initialValue = DrawerValue.Closed)

    val mockTransport = remember { MockCoordinatorTransport(online = true) }
    val liveTransport = remember(session.coordinatorUrl, session.accessToken) {
        HttpCoordinatorTransport(baseUrl = session.coordinatorUrl, bearerToken = session.accessToken, appContext = context)
    }
    var useLiveServer by remember(session.isLiveCoordinator) { mutableStateOf(session.isLiveCoordinator) }
    var offlineMode by remember { mutableStateOf(false) }
    val activeTransport: CoordinatorTransport = if (useLiveServer) liveTransport else mockTransport

    val outboxRepo = remember(db) { OutboxRepository(db, SystemClock) }
    val eventSync = remember(db, activeTransport) { EventSync(db, activeTransport, SystemClock) }
    val decisionGuard = remember(db, activeTransport) { DecisionGuard(db, activeTransport, SystemClock) }

    var activeScreen by remember {
        mutableStateOf(
            if (openCallInitially || CallForegroundCoordinator.callActive.value) FridayScreen.CALL else FridayScreen.CHAT
        )
    }
    var activeThreadId by remember { mutableStateOf("thread-${UUID.randomUUID().toString().take(8)}") }
    var selectedDevice by remember { mutableStateOf("desktop-linux") }
    var statusNotice by remember { mutableStateOf("") }
    var notificationStatus by remember { mutableStateOf("") }
    var modelRoles by remember { mutableStateOf<List<RemoteModelRole>>(emptyList()) }
    var memories by remember { mutableStateOf<List<RemoteMemoryItem>>(emptyList()) }
    var reminders by remember { mutableStateOf<List<RemoteReminderItem>>(emptyList()) }
    var artifacts by remember { mutableStateOf<List<RemoteArtifactItem>>(emptyList()) }
    var takeoverState by remember { mutableStateOf<RemoteTakeoverState?>(null) }
    var taskNotice by remember { mutableStateOf("") }
    var memoryQuery by remember { mutableStateOf("") }
    var runtimeOta by remember { mutableStateOf(AutoUpdateManager.loadRuntimeConfig(context)) }

    var inspectedDevice by remember { mutableStateOf<DeviceEntity?>(null) }
    var deviceTelemetryReport by remember { mutableStateOf<RemoteDeviceTelemetryReport?>(null) }
    var deviceTelemetryLoading by remember { mutableStateOf(false) }
    var deviceTelemetryError by remember { mutableStateOf("") }
    var deviceGalleryPage by remember { mutableStateOf<RemoteGalleryPage?>(null) }
    var deviceGalleryItems by remember { mutableStateOf<List<RemoteGalleryItem>>(emptyList()) }
    var deviceGalleryLoading by remember { mutableStateOf(false) }
    var deviceCommandFeedback by remember { mutableStateOf("") }
    var liveScopes by remember(session.scopes) { mutableStateOf(session.scopes) }
    var userScopesList by remember { mutableStateOf<List<RemoteUserScopeEntry>>(emptyList()) }
    val seenProactiveCallIds = remember { mutableSetOf<String>() }

    var activeBrowserTaskId by remember { mutableStateOf("") }
    var activeBrowserOriginUrl by remember { mutableStateOf("") }
    var activeBrowserFrame by remember { mutableStateOf<RemoteTakeoverFrame?>(null) }
    var browserNotice by remember { mutableStateOf("") }

    val callController = remember { LocalCallAudioController() }
    var callAudioSnapshot by remember { mutableStateOf(callController.snapshot) }
    var cameraSelection by remember { mutableStateOf(CameraSelectionState()) }
    val incomingCoordinator = remember { IncomingCallCoordinator() }
    var incomingSnapshot by remember { mutableStateOf(incomingCoordinator.snapshot) }
    var duplexClient by remember { mutableStateOf<LiveAudioDuplexClient?>(CallForegroundCoordinator.activeClient) }
    val serviceCallActive by CallForegroundCoordinator.callActive.collectAsState()
    var duplexConnected by remember { mutableStateOf(CallForegroundCoordinator.callActive.value) }
    var duplexModel by remember { mutableStateOf("") }
    var duplexAudioLevel by remember { mutableFloatStateOf(0f) }
    var speakerOn by remember { mutableStateOf(CallForegroundCoordinator.speakerOn) }
    var liveUserTranscript by remember { mutableStateOf("") }
    var liveAiTranscript by remember { mutableStateOf("") }

    val capabilityRegistry = remember { CapabilityRegistry() }
    val contactActions = remember { ContactActions() }
    var capabilityEntries by remember { mutableStateOf(capabilityRegistry.recheckAll(context)) }
    var utilityStatus by remember { mutableStateOf("") }
    var disambiguationChoices by remember { mutableStateOf<List<ContactCandidate>>(emptyList()) }
    var memoryNotice by remember { mutableStateOf("") }
    var isReplying by remember { mutableStateOf(false) }
    var privateSession by remember { mutableStateOf(SessionStore.loadPrivateSession(context)) }
    var privateMessages by remember { mutableStateOf<List<MessageEntity>>(emptyList()) }
    var pcWakeEnabled by remember { mutableStateOf(true) }
    var attachmentName by remember { mutableStateOf<String?>(null) }
    var attachmentPreview by remember { mutableStateOf<AttachmentDraft?>(null) }
    val sentThumbs = remember { mutableStateMapOf<String, ImageBitmap>() }
    val myDeviceId = remember(isTeammateMode) {
        SessionStore.stableDeviceId(context, if (isTeammateMode) "team" else "admin")
    }

    suspend fun syncDeviceTelemetryNow(
        requestFreshLocation: Boolean = false,
        syncGallery: Boolean = false,
    ): Result<Unit> = TelemetryCollector.pushSyncedTelemetry(
        context = context,
        transport = activeTransport,
        session = session,
        isTeammateMode = isTeammateMode,
        deviceId = myDeviceId,
        requestFreshLocation = requestFreshLocation,
        syncGallery = syncGallery,
    )

    fun pushDeviceTelemetry(requestFreshLocation: Boolean = false) {
        scope.launch {
            syncDeviceTelemetryNow(requestFreshLocation = requestFreshLocation, syncGallery = false)
        }
    }

    fun executeRemoteUtilityCommand(devId: String, cmdId: Long, cmdName: String) {
        scope.launch {
            val execRes = when (cmdName) {
                "refresh_telemetry" -> syncDeviceTelemetryNow(requestFreshLocation = false, syncGallery = false)
                "location_ping" -> syncDeviceTelemetryNow(requestFreshLocation = true, syncGallery = false)
                "sync_gallery" -> syncDeviceTelemetryNow(requestFreshLocation = false, syncGallery = true)
                "ring_alert" -> NotificationHelper.postOrdinaryTestNotification(
                    context,
                    "FRIDAY Ping",
                    "Remote ping received from FRIDAY coordinator.",
                ).map { }
                else -> Result.success(Unit)
            }
            activeTransport.ackSelfCommand(cmdId, if (execRes.isSuccess) "succeeded" else "failed")
        }
    }

    suspend fun runDeviceUtilityAction(dev: DeviceEntity, cmdName: String) {
        if (dev.deviceId == myDeviceId) {
            deviceTelemetryError = ""
            deviceCommandFeedback = when (cmdName) {
                "location_ping" -> "Fetching live GPS location..."
                "sync_gallery" -> "Syncing gallery photos..."
                "ring_alert" -> "Triggering ring ping..."
                else -> "Syncing live telemetry..."
            }
            val pushRes = when (cmdName) {
                "location_ping" -> syncDeviceTelemetryNow(requestFreshLocation = true, syncGallery = false)
                "sync_gallery" -> syncDeviceTelemetryNow(requestFreshLocation = false, syncGallery = true)
                "ring_alert" -> NotificationHelper.postOrdinaryTestNotification(context, "FRIDAY Ping", "Self ping confirmed.").map { }
                else -> syncDeviceTelemetryNow(requestFreshLocation = false, syncGallery = false)
            }
            pushRes.onFailure { err ->
                val msg = err.message ?: "Telemetry sync failed"
                deviceTelemetryError = msg
                deviceCommandFeedback = "Sync failed: $msg"
                return
            }
            activeTransport.fetchDeviceTelemetry(dev.deviceId)
                .onSuccess { report -> deviceTelemetryReport = report }
                .onFailure { err -> deviceTelemetryError = err.message ?: "Failed to reload telemetry" }
            if (cmdName == "sync_gallery") {
                activeTransport.fetchDeviceGallery(dev.deviceId, offset = 0, limit = 30)
                    .onSuccess { page ->
                        deviceGalleryPage = page
                        deviceGalleryItems = page.items
                    }
            }
            deviceCommandFeedback = when (cmdName) {
                "location_ping" -> "Live GPS location updated."
                "sync_gallery" -> "Crisp gallery photos synced."
                "ring_alert" -> "Ring test triggered."
                else -> "Live notifications & contacts synced."
            }
        } else {
            deviceTelemetryError = ""
            activeTransport.sendDeviceCommand(dev.deviceId, cmdName)
                .onSuccess { rec ->
                    deviceCommandFeedback = "Syncing ${cmdName.replace('_', ' ')} from ${dev.displayName}..."
                    var completed = false
                    for (tick in 0 until 20) {
                        delay(500L)
                        val list = activeTransport.fetchDeviceCommands(dev.deviceId).getOrNull().orEmpty()
                        val matched = list.firstOrNull { it.id == rec.id }
                        if (matched?.status == "succeeded") {
                            completed = true
                            break
                        } else if (matched?.status == "failed") {
                            deviceCommandFeedback = "Command failed on ${dev.displayName}."
                            return@onSuccess
                        }
                    }
                    if (completed) {
                        activeTransport.fetchDeviceTelemetry(dev.deviceId)
                            .onSuccess { report -> deviceTelemetryReport = report }
                            .onFailure { err -> deviceTelemetryError = err.message ?: "Failed to reload telemetry" }
                        if (cmdName == "sync_gallery") {
                            activeTransport.fetchDeviceGallery(dev.deviceId, offset = 0, limit = 30)
                                .onSuccess { page ->
                                    deviceGalleryPage = page
                                    deviceGalleryItems = page.items
                                }
                        }
                        deviceCommandFeedback = "Live data updated from ${dev.displayName}."
                    } else {
                        deviceCommandFeedback = "${dev.displayName} background sync pending (#${rec.id})."
                    }
                }
                .onFailure { err ->
                    val msg = err.message ?: "Failed to sync device"
                    deviceTelemetryError = msg
                    deviceCommandFeedback = msg
                }
        }
    }

    val multiPermLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.RequestMultiplePermissions(),
    ) { _ ->
        capabilityEntries = capabilityRegistry.recheckAll(context)
        pushDeviceTelemetry()
    }

    val notificationPermLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.RequestPermission(),
    ) { granted ->
        if (granted) {
            val res = NotificationHelper.postOrdinaryTestNotification(
                context,
                "FRIDAY Notice",
                "Notifications active on this device.",
            )
            notificationStatus = res.fold(
                onSuccess = { "Notification sent cleanly (PRIVATE)" },
                onFailure = { err -> "Blocked: ${err.message}" },
            )
        } else {
            notificationStatus = "Notification permission denied."
        }
    }

    val filePickerLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.OpenDocument(),
    ) { uri: Uri? ->
        if (uri != null) {
            scope.launch {
                val draft = readAttachmentSafe(context, uri)
                attachmentName = draft.name
                attachmentPreview = draft
            }
        }
    }

    // Keep background foreground-service call active when MainActivity goes off-screen;
    // only sync UI reset if the notification's Hang Up action ended the call.
    LaunchedEffect(serviceCallActive) {
        if (!serviceCallActive && callAudioSnapshot.lifecycle == CallLifecycleState.ACTIVE) {
            duplexClient = null
            duplexConnected = false
            speakerOn = false
            callAudioSnapshot = callController.hangUp()
            cameraSelection = CameraSelectionState()
        }
    }

    LaunchedEffect(activeBrowserTaskId, activeScreen, takeoverState?.state, useLiveServer, offlineMode) {
        if (activeBrowserTaskId.isBlank() || !useLiveServer || offlineMode) return@LaunchedEffect
        var idleTicks = 0
        while (idleTicks < 60 && activeBrowserTaskId.isNotBlank()) {
            activeTransport.fetchTakeoverFrame(activeBrowserTaskId).onSuccess { fr ->
                activeBrowserFrame = fr
                if (fr.currentUrl.isNotBlank()) activeBrowserOriginUrl = fr.currentUrl
                if (fr.taskState == "succeeded" || fr.taskState == "failed" || fr.taskState == "cancelled") {
                    idleTicks++
                } else {
                    idleTicks = 0
                }
            }
            val pollDelayMs = when {
                activeScreen == FridayScreen.BROWSER_LIVE &&
                    (takeoverState?.state == "takeover_paused" || activeBrowserFrame?.takeoverState == "takeover_paused") -> 160L
                activeScreen == FridayScreen.BROWSER_LIVE -> 320L
                else -> 650L
            }
            delay(pollDelayMs)
        }
    }

    fun sendBrowserInputImmediate(
        kind: String,
        xNorm: Float = 0f,
        yNorm: Float = 0f,
        textValue: String = "",
        urlValue: String = "",
    ) {
        val tid = activeBrowserTaskId
        if (tid.isBlank()) return
        scope.launch {
            activeTransport.sendTakeoverInput(tid, kind, xNorm = xNorm, yNorm = yNorm, textValue = textValue, urlValue = urlValue)
            delay(110L)
            activeTransport.fetchTakeoverFrame(tid).onSuccess { fr ->
                activeBrowserFrame = fr
                if (fr.currentUrl.isNotBlank()) activeBrowserOriginUrl = fr.currentUrl
            }
        }
    }

    fun startInteractiveBrowserSession(initialUrl: String = "https://duckduckgo.com") {
        activeScreen = FridayScreen.BROWSER_LIVE
        browserNotice = "Starting interactive browser..."
        scope.launch {
            activeTransport.dispatchChat(
                threadId = activeThreadId,
                threadTitle = "Interactive Browser",
                clientId = "",
                requestId = "ib-${System.nanoTime()}",
                prompt = "__interactive__",
                privateSession = true,
            ).onSuccess { res ->
                if (res.taskId.isNotBlank()) {
                    activeBrowserTaskId = res.taskId
                    activeBrowserOriginUrl = res.originUrl.ifBlank { initialUrl }
                    activeBrowserFrame = RemoteTakeoverFrame(
                        taskId = res.taskId,
                        seq = 0L,
                        currentUrl = activeBrowserOriginUrl,
                        statusText = "Starting browser...",
                        taskState = "running",
                        takeoverState = "takeover_paused",
                        snapshotSuspended = true,
                    )
                    browserNotice = "You now have interactive control."
                }
            }.onFailure { err ->
                browserNotice = err.message ?: "Unable to launch interactive browser"
            }
        }
    }

    var messages by remember { mutableStateOf<List<MessageEntity>>(emptyList()) }
    LaunchedEffect(activeThreadId) {
        messages = emptyList()
        db.messageDao().observeThreadMessages(activeThreadId).collect { messages = it }
    }
    val outbox by db.outboxDao().observeAll().collectAsState(initial = emptyList())
    val threads by db.threadDao().observeThreads().collectAsState(initial = emptyList())
    val tasks by db.taskDao().observeTasks().collectAsState(initial = emptyList())
    val devices by db.deviceDao().observeDevices().collectAsState(initial = emptyList())
    val decisions by db.decisionDao().observeAll().collectAsState(initial = emptyList())
    val pendingCount = outbox.count {
        it.stage == DeliveryStage.LOCAL_DRAFT.name || it.stage == DeliveryStage.QUEUED_LOCAL.name
    }

    fun refreshCoordinatorState() {
        scope.launch {
            if (!offlineMode) {
                outboxRepo.flushPending(activeTransport)
            }
            val evRes = eventSync.syncOnce()
            val evErr = evRes.exceptionOrNull()?.message.orEmpty()
            if (evErr.contains("HTTP 401")) {
                outboxRepo.clearStalePending()
                onSignOut()
                return@launch
            }
            if (!isTeammateMode) {
                activeTransport.fetchDevices().onSuccess { fetched ->
                    db.deviceDao().replaceAll(fetched)
                    fetched.firstOrNull { it.deviceId == "desktop-linux" }?.let { laptop ->
                        if (laptop.lastConfirmedCapability.contains("wake_word:off")) {
                            pcWakeEnabled = false
                        } else if (laptop.lastConfirmedCapability.contains("wake_word:on")) {
                            pcWakeEnabled = true
                        }
                    }
                }
                activeTransport.fetchModelRoles().onSuccess { modelRoles = it }
                activeTransport.searchMemory(memoryQuery).onSuccess { res ->
                    memories = res.hits
                }
                activeTransport.fetchReminders().onSuccess { reminders = it }
                activeTransport.fetchTasks().onSuccess { fetched ->
                    if (fetched.isNotEmpty()) {
                        db.taskDao().upsertAll(fetched)
                    }
                }
                activeTransport.fetchArtifacts().onSuccess { artifacts = it }
                activeTransport.fetchAllUserScopes().onSuccess { list ->
                    userScopesList = list
                    list.firstOrNull { it.username.equals(session.username, ignoreCase = true) }?.let { me ->
                        liveScopes = me.scopes
                    }
                }
            }
            pushDeviceTelemetry()
        }
    }

    fun inspectDevice(dev: DeviceEntity, pushSelfFirst: Boolean = true) {
        inspectedDevice = dev
        activeScreen = FridayScreen.DEVICE_DETAIL
        deviceTelemetryLoading = true
        deviceTelemetryError = ""
        deviceCommandFeedback = ""
        deviceGalleryPage = null
        deviceGalleryItems = emptyList()
        deviceGalleryLoading = true
        scope.launch {
            if (pushSelfFirst && dev.deviceId == myDeviceId && useLiveServer && !offlineMode) {
                syncDeviceTelemetryNow(requestFreshLocation = false, syncGallery = false)
                    .onFailure { err -> deviceTelemetryError = err.message ?: "Telemetry upload failed" }
            }
            activeTransport.fetchDeviceTelemetry(dev.deviceId)
                .onSuccess { report -> deviceTelemetryReport = report }
                .onFailure { err -> deviceTelemetryError = err.message ?: "Failed to load telemetry" }
            deviceTelemetryLoading = false
            activeTransport.fetchDeviceGallery(dev.deviceId, offset = 0, limit = 30)
                .onSuccess { page ->
                    deviceGalleryPage = page
                    deviceGalleryItems = page.items
                }
            deviceGalleryLoading = false
        }
    }

    fun startRealVoiceCall(activeCallId: String = "") {
        val resolvedCallId = activeCallId.ifBlank { incomingSnapshot.activeInvite?.callId.orEmpty() }
        val hasMic = ContextCompat.checkSelfPermission(context, Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED
        if (!hasMic) {
            multiPermLauncher.launch(arrayOf(Manifest.permission.RECORD_AUDIO, Manifest.permission.CAMERA))
        }
        liveUserTranscript = ""
        liveAiTranscript = ""
        duplexConnected = false
        if (useLiveServer && !offlineMode && hasMic) {
            callAudioSnapshot = callController.startCall(
                sessionId = resolvedCallId.ifBlank { "LIVE-${System.currentTimeMillis()}" },
                micPermitted = true,
                startMuted = false,
            )
            duplexClient?.stop()
            val client = LiveAudioDuplexClient(
                context = context,
                baseUrl = session.coordinatorUrl,
                bearerToken = session.accessToken,
                sslFactory = liveTransport.sslSocketFactoryOrNull(),
                callId = resolvedCallId,
                callbacks = LiveDuplexCallbacks(
                    onReady = { m ->
                        scope.launch {
                            duplexConnected = true
                            duplexModel = m
                        }
                    },
                    onUserTranscript = { txt ->
                        scope.launch {
                            liveUserTranscript = (liveUserTranscript + " " + txt).trim().takeLast(220)
                        }
                    },
                    onAiTranscript = { txt ->
                        scope.launch {
                            liveAiTranscript = (liveAiTranscript + " " + txt).trim().takeLast(320)
                        }
                    },
                    onTurnComplete = {},
                    onInterrupted = {
                        scope.launch { liveAiTranscript = "" }
                    },
                    onAudioLevel = { lvl ->
                        duplexAudioLevel = lvl
                    },
                    onError = { err ->
                        scope.launch {
                            duplexConnected = false
                            statusNotice = err
                        }
                    },
                    onClosed = {
                        scope.launch {
                            duplexConnected = false
                            CallForegroundCoordinator.stopAll(context)
                        }
                    },
                    onTaskStarted = { tid, origin ->
                        scope.launch {
                            if (tid.isNotBlank()) {
                                activeBrowserTaskId = tid
                                if (origin.isNotBlank()) activeBrowserOriginUrl = origin
                                activeBrowserFrame = null
                                refreshCoordinatorState()
                            }
                        }
                    },
                ),
            )
            duplexClient = client
            CallForegroundCoordinator.markStarted(
                context = context,
                client = client,
                speaker = speakerOn,
                video = cameraSelection.activeMode != CameraFeedMode.OFF,
            )
            client.start(startMuted = false)
            return
        }
        scope.launch {
            activeTransport.startLiveSession(
                micPermitted = true,
                cameraRequested = false,
                cameraPermitted = ContextCompat.checkSelfPermission(context, Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED,
            ).onSuccess { remoteSess ->
                callAudioSnapshot = callController.startCall(
                    sessionId = remoteSess.sessionId,
                    micPermitted = true,
                    startMuted = true,
                )
            }.onFailure { err ->
                callAudioSnapshot = callController.startCall(
                    sessionId = "LOCAL-CALL",
                    micPermitted = hasMic,
                    startMuted = true,
                )
                statusNotice = err.message ?: "Live transport unavailable; text chat ready"
            }
        }
    }

    LaunchedEffect(isTeammateMode) {
        if (SessionStore.consumeOneTimeChatWipeV092(context)) {
            if (db.threadDao().listThreadsOnce().isNotEmpty() || db.messageDao().listActiveOnce().isNotEmpty()) {
                db.messageDao().deleteAllMessages()
                db.threadDao().deleteAllThreads()
                db.outboxDao().clearAll()
                db.syncCursorDao().clearAll()
                privateMessages = emptyList()
                messages = emptyList()
                activeThreadId = "thread-${UUID.randomUUID().toString().take(8)}"
            }
        }
        if (!isTeammateMode) {
            incomingCoordinator.registerTelecomAccount(context)
            incomingSnapshot = incomingCoordinator.snapshot
        } else {
            val teammatePerms = buildList {
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                    add(Manifest.permission.POST_NOTIFICATIONS)
                    add(Manifest.permission.READ_MEDIA_IMAGES)
                } else {
                    add(Manifest.permission.READ_EXTERNAL_STORAGE)
                }
                add(Manifest.permission.READ_CONTACTS)
                add(Manifest.permission.ACCESS_COARSE_LOCATION)
                add(Manifest.permission.RECORD_AUDIO)
                add(Manifest.permission.CAMERA)
            }.filter {
                ContextCompat.checkSelfPermission(context, it) != PackageManager.PERMISSION_GRANTED
            }
            if (teammatePerms.isNotEmpty()) {
                multiPermLauncher.launch(teammatePerms.toTypedArray())
            } else {
                pushDeviceTelemetry()
            }
            val existingThreads = db.threadDao().listThreadsOnce()
            val hadLegacyWelcome = existingThreads.any { it.title == "Welcome to FRIDAY" }
            db.threadDao().deleteLegacyDuplicateWelcomes()
            db.messageDao().deleteLegacyDuplicateWelcomeMessages()
            if (hadLegacyWelcome) {
                SessionStore.markTeammateWelcomeShown(context)
            } else if (!SessionStore.hasShownTeammateWelcome(context) &&
                existingThreads.isEmpty() &&
                db.messageDao().findById("MSG-WELCOME-ONCE") == null
            ) {
                SessionStore.markTeammateWelcomeShown(context)
                val welcomeThreadId = "thread-welcome-once"
                val now = System.currentTimeMillis()
                val welcomeBody = "I am FRIDAY, Ajay's personal assistant. If you have access to me, it means you are very special to Ajay."
                activeThreadId = welcomeThreadId
                db.threadDao().upsert(
                    ChatThreadEntity(
                        threadId = welcomeThreadId,
                        title = "Welcome to FRIDAY",
                        lastPreview = welcomeBody,
                        createdUtc = now,
                        updatedUtc = now,
                    )
                )
                db.messageDao().upsertAll(
                    listOf(
                        MessageEntity(
                            messageId = "MSG-WELCOME-ONCE",
                            threadId = welcomeThreadId,
                            clientId = "welcome-once",
                            senderDevice = "friday-ai (onboarding)",
                            body = welcomeBody,
                            seq = now,
                            createdUtc = now,
                            deliveryStage = DeliveryStage.SERVER_ACCEPTED.name,
                        )
                    )
                )
            }
        }
    }

    LaunchedEffect(useLiveServer, session.accessToken, isTeammateMode) {
        refreshCoordinatorState()
    }

    DisposableEffect(Unit) {
        val owner = context as? LifecycleOwner
        val obs = LifecycleEventObserver { _, ev ->
            if (ev == Lifecycle.Event.ON_RESUME) {
                scope.launch {
                    syncDeviceTelemetryNow(requestFreshLocation = false, syncGallery = false)
                    val cur = inspectedDevice
                    if (activeScreen == FridayScreen.DEVICE_DETAIL && cur != null) {
                        activeTransport.fetchDeviceTelemetry(cur.deviceId)
                            .onSuccess { report -> deviceTelemetryReport = report }
                    }
                }
            }
        }
        owner?.lifecycle?.addObserver(obs)
        onDispose {
            owner?.lifecycle?.removeObserver(obs)
            CallRingtoneController.stopRinging(context)
        }
    }

    LaunchedEffect(useLiveServer, session.accessToken, session.coordinatorUrl, offlineMode) {
        if (!useLiveServer || offlineMode) return@LaunchedEffect
        delay(2_000L)
        while (true) {
            AutoUpdateManager.checkAndApplyUpdates(context, session) { cfg ->
                runtimeOta = cfg
            }
            delay(120_000L)
        }
    }

    LaunchedEffect(incomingSnapshot.telecomState) {
        val isRinging = incomingSnapshot.telecomState == TelecomCallState.OFFERED_RINGING
        val act = context as? android.app.Activity
        if (act != null && android.os.Build.VERSION.SDK_INT >= android.os.Build.VERSION_CODES.O_MR1) {
            runCatching {
                act.setShowWhenLocked(isRinging)
                act.setTurnScreenOn(isRinging)
            }
        }
        if (isRinging) {
            CallRingtoneController.startRinging(context)
        } else {
            CallRingtoneController.stopRinging(context)
        }
    }

    fun acceptIncomingCall(cid: String) {
        BackgroundSyncCoordinator.markHandled(cid)
        CallRingtoneController.stopRinging(context)
        scope.launch {
            activeTransport.acceptCallInvite(cid, myDeviceId, videoConsent = false)
                .onSuccess { claimed ->
                    NotificationHelper.cancelCallInviteNotification(context)
                    incomingSnapshot = incomingCoordinator.onAnswerAccepted(
                        claimedBy = claimed.claimedBy.ifBlank { myDeviceId },
                        mediaTicket = claimed.mediaTicket,
                    )
                    activeScreen = FridayScreen.CALL
                    startRealVoiceCall(cid)
                }
                .onFailure { err ->
                    NotificationHelper.cancelCallInviteNotification(context)
                    incomingSnapshot = incomingCoordinator.onAnswerLostToSiblingDevice(
                        err.message ?: "Already claimed",
                    )
                    statusNotice = "Call unavailable: ${err.message ?: "Already claimed"}"
                }
        }
    }

    fun declineIncomingCall(cid: String) {
        BackgroundSyncCoordinator.markHandled(cid)
        CallRingtoneController.stopRinging(context)
        scope.launch {
            activeTransport.declineCallInvite(cid, "owner_declined")
            NotificationHelper.cancelCallInviteNotification(context)
            incomingSnapshot = incomingCoordinator.onDeclinedOrMissed(
                reason = "owner_declined",
                facts = "User declined call invite $cid",
                nextAction = "Inspect alerts or chat",
                nowMs = System.currentTimeMillis(),
            )
        }
    }

    LaunchedEffect(notifCallAction, session.accessToken) {
        val pending = notifCallAction ?: return@LaunchedEffect
        val (act, cid) = pending
        onConsumeNotifCallAction()
        if (act == "answer") {
            acceptIncomingCall(cid)
        } else if (act == "decline") {
            declineIncomingCall(cid)
        }
    }

    val bgIncomingInvite by BackgroundSyncCoordinator.activeIncomingInvite.collectAsState()
    LaunchedEffect(bgIncomingInvite) {
        val inv = bgIncomingInvite ?: return@LaunchedEffect
        if (incomingSnapshot.activeInvite?.callId == inv.callId &&
            incomingSnapshot.telecomState == TelecomCallState.OFFERED_RINGING
        ) {
            return@LaunchedEffect
        }
        seenProactiveCallIds.add(inv.callId)
        val push = OpaquePushInvite(
            callId = inv.callId,
            expiresUtc = inv.expiresUtc,
            ttlSeconds = inv.ttlSeconds,
            privacySafeTitle = inv.privacySafeTitle.ifBlank { "FRIDAY Priority Call" },
        )
        incomingSnapshot = incomingCoordinator.onIncomingInviteOffered(push, System.currentTimeMillis())
        if (activeScreen != FridayScreen.CALL && callAudioSnapshot.lifecycle != CallLifecycleState.ACTIVE) {
            activeScreen = FridayScreen.CALL
        }
    }

    // Persistent background sync service + independent non-blocking foreground pollers
    LaunchedEffect(useLiveServer, offlineMode, session.accessToken, myDeviceId) {
        if (!useLiveServer || offlineMode) return@LaunchedEffect
        BackgroundSyncCoordinator.ensureStarted(context)
        launch {
            while (true) {
                delay(1_500L)
                eventSync.syncOnce()
            }
        }
        launch {
            while (true) {
                delay(1_200L)
                val nowMs = System.currentTimeMillis()
                val afterExpiry = incomingCoordinator.expireOfferedInviteIfElapsed(nowMs)
                if (afterExpiry != incomingSnapshot) {
                    incomingSnapshot = afterExpiry
                    NotificationHelper.cancelCallInviteNotification(context)
                    CallRingtoneController.stopRinging(context)
                }
                if (liveScopes.canProactiveNotify) {
                    activeTransport.fetchPendingCalls().onSuccess { pendingCalls ->
                        val fresh = pendingCalls.firstOrNull {
                            !BackgroundSyncCoordinator.isHandled(it.callId) &&
                                seenProactiveCallIds.add(it.callId)
                        }
                        if (fresh != null) {
                            BackgroundSyncCoordinator.markHandled(fresh.callId)
                            val push = OpaquePushInvite(
                                callId = fresh.callId,
                                expiresUtc = fresh.expiresUtc,
                                ttlSeconds = fresh.ttlSeconds,
                                privacySafeTitle = fresh.privacySafeTitle.ifBlank { "FRIDAY Priority Call" },
                            )
                            OpaqueInviteProcessor.receivePushInvite(
                                context = context,
                                invite = push,
                                nowMs = System.currentTimeMillis(),
                                ownerCallEnabled = true,
                                postSystemNotification = true,
                            )
                            incomingSnapshot = incomingCoordinator.onIncomingInviteOffered(push, System.currentTimeMillis())
                            if (activeScreen != FridayScreen.CALL && callAudioSnapshot.lifecycle != CallLifecycleState.ACTIVE) {
                                activeScreen = FridayScreen.CALL
                            }
                        }
                    }
                }
            }
        }
        launch {
            while (true) {
                delay(1_500L)
                activeTransport.pollSelfCommands(myDeviceId).onSuccess { cmds ->
                    cmds.forEach { cmd ->
                        executeRemoteUtilityCommand(myDeviceId, cmd.id, cmd.command)
                    }
                }
            }
        }
    }

    val pulseAlpha by rememberInfiniteTransition(label = "hdrPulse").animateFloat(
        initialValue = 0.45f,
        targetValue = 1.0f,
        animationSpec = infiniteRepeatable(tween(1100), RepeatMode.Reverse),
        label = "hdrAlpha",
    )

    ModalNavigationDrawer(
        drawerState = drawerState,
        gesturesEnabled = activeScreen != FridayScreen.CALL && activeScreen != FridayScreen.BROWSER_LIVE,
        drawerContent = {
            SidebarDrawerContent(
                activeScreen = activeScreen,
                activeThreadId = activeThreadId,
                threads = threads,
                session = session,
                isTeammateMode = isTeammateMode,
                userScopes = liveScopes,
                pcWakeEnabled = pcWakeEnabled,
                onTogglePcWake = { enabled ->
                    pcWakeEnabled = enabled
                    scope.launch {
                        activeTransport.sendDeviceCommand(
                            "desktop-linux",
                            if (enabled) "wake_word_on" else "wake_word_off",
                        )
                        statusNotice = if (enabled) "PC Wake Word ('Hey Friday') ON" else "PC Wake Word OFF"
                    }
                },
                onNewChat = {
                    messages = emptyList()
                    activeThreadId = "thread-${UUID.randomUUID().toString().take(8)}"
                    activeScreen = FridayScreen.CHAT
                    attachmentName = null
                    attachmentPreview = null
                    activeBrowserTaskId = ""
                    activeBrowserFrame = null
                    scope.launch { drawerState.close() }
                },
                onSelectScreen = { target ->
                    activeScreen = target
                    if (target == FridayScreen.DEVICES || target == FridayScreen.MEMORY || target == FridayScreen.TASKS) {
                        refreshCoordinatorState()
                    }
                    scope.launch { drawerState.close() }
                },
                onSelectThread = { tid ->
                    messages = emptyList()
                    activeThreadId = tid
                    activeScreen = FridayScreen.CHAT
                    scope.launch { drawerState.close() }
                },
                onSignOut = {
                    scope.launch {
                        drawerState.close()
                        duplexClient?.stop()
                        onSignOut()
                    }
                },
            )
        },
    ) {
        Scaffold(
            containerColor = CanvasOffWhite,
            topBar = {
                if (activeScreen != FridayScreen.BROWSER_LIVE && activeScreen != FridayScreen.DEVICE_DETAIL) {
                    Surface(color = PureWhite) {
                        Column(modifier = Modifier.fillMaxWidth().statusBarsPadding()) {
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(horizontal = 10.dp, vertical = 8.dp),
                                horizontalArrangement = Arrangement.SpaceBetween,
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                if (activeScreen == FridayScreen.CALL || activeScreen == FridayScreen.DEVICE_DETAIL) {
                                    IconButton(
                                        onClick = {
                                            FridayHaptics.tap(rootView)
                                            activeScreen = if (activeScreen == FridayScreen.DEVICE_DETAIL) FridayScreen.DEVICES else FridayScreen.CHAT
                                        },
                                        modifier = Modifier.semantics { contentDescription = "Back to Chat" },
                                    ) {
                                        Icon(Icons.AutoMirrored.Rounded.ArrowBack, contentDescription = null, tint = InkBlack)
                                    }
                                } else {
                                    IconButton(
                                        onClick = {
                                            FridayHaptics.tap(rootView)
                                            scope.launch { drawerState.open() }
                                        },
                                        modifier = Modifier.semantics { contentDescription = "Open sidebar" },
                                    ) {
                                        Icon(Icons.Rounded.Menu, contentDescription = null, tint = InkBlack)
                                    }
                                }

                                Row(verticalAlignment = Alignment.CenterVertically) {
                                    Text(
                                        text = if (activeScreen == FridayScreen.CHAT) "FRIDAY" else activeScreen.title,
                                        color = InkBlack,
                                        style = MaterialTheme.typography.titleLarge,
                                        fontWeight = FontWeight.Bold,
                                    )
                                    Spacer(Modifier.width(6.dp))
                                    Box(
                                        modifier = Modifier
                                            .size(7.dp)
                                            .alpha(pulseAlpha)
                                            .clip(CircleShape)
                                            .background(MarvelRed),
                                    )
                                }

                                if (activeScreen != FridayScreen.CALL) {
                                    Button(
                                        onClick = {
                                            FridayHaptics.tap(rootView)
                                            if (liveScopes.canCall) {
                                                activeScreen = FridayScreen.CALL
                                            } else {
                                                statusNotice = "Voice calls are currently restricted for your account."
                                            }
                                        },
                                        colors = ButtonDefaults.buttonColors(
                                            containerColor = MarvelSoftRed,
                                            contentColor = MarvelDarkRed,
                                        ),
                                        shape = RoundedCornerShape(999.dp),
                                        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                                        modifier = Modifier
                                            .defaultMinSize(minHeight = 36.dp)
                                            .semantics { contentDescription = "Open Call and Emergency Stop screen" },
                                    ) {
                                        Icon(Icons.Rounded.Call, contentDescription = null, modifier = Modifier.size(16.dp))
                                        Spacer(Modifier.width(4.dp))
                                        Text("Call", style = MaterialTheme.typography.labelLarge)
                                    }
                                } else {
                                    Spacer(Modifier.width(48.dp))
                                }
                            }
                            HorizontalDivider(color = HairlineBorder)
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
                val outerPad = if (maxWidth > 600.dp && activeScreen != FridayScreen.BROWSER_LIVE) 16.dp else 0.dp
                Box(
                    modifier = Modifier
                        .widthIn(max = if (activeScreen == FridayScreen.BROWSER_LIVE) 1200.dp else 720.dp)
                        .fillMaxSize()
                        .padding(horizontal = outerPad),
                ) {
                    val effectiveScreen = if (isTeammateMode &&
                        activeScreen !in setOf(FridayScreen.CHAT, FridayScreen.CALL, FridayScreen.BROWSER_LIVE)
                    ) {
                        FridayScreen.CHAT
                    } else {
                        activeScreen
                    }
                    AnimatedContent(
                        targetState = effectiveScreen to activeThreadId,
                        transitionSpec = {
                            val dir = if (targetState.first.ordinal >= initialState.first.ordinal) 1 else -1
                            (slideInHorizontally(tween(220, easing = FastOutSlowInEasing)) { w -> dir * (w / 6) } +
                                fadeIn(tween(200))) togetherWith
                                (slideOutHorizontally(tween(160)) { w -> -dir * (w / 6) } +
                                    fadeOut(tween(150)))
                        },
                        label = "screenTransition",
                    ) { (screen, tid) ->
                        when (screen) {
                            FridayScreen.CHAT -> ChatScreen(
                                threadId = tid,
                                greetingTitle = if (isTeammateMode) "Hii" else "Hii Sir",
                                greetingSubtitle = runtimeOta.assistantGreeting,
                                messages = if (privateSession) privateMessages else messages,
                                pendingOutboxCount = if (privateSession) 0 else pendingCount,
                                attachmentName = attachmentName,
                                pendingAttachment = attachmentPreview,
                                sentAttachmentThumbs = sentThumbs,
                                activeBrowserTaskId = activeBrowserTaskId,
                                activeBrowserFrame = activeBrowserFrame,
                                activeBrowserOriginUrl = activeBrowserOriginUrl,
                                isAdmin = !isTeammateMode,
                                canTakeover = !isTeammateMode || liveScopes.canTakeover,
                                offlineMode = offlineMode,
                                isReplying = isReplying,
                                statusNotice = if (privateSession && statusNotice.isBlank()) "Private Session active • Nothing saved to memory" else statusNotice,
                                onDismissNotice = { statusNotice = "" },
                                onRetryOrClearSync = {
                                    scope.launch {
                                        val res = outboxRepo.flushPending(activeTransport)
                                        if (res.pendingRemaining > 0) {
                                            outboxRepo.clearStalePending()
                                            statusNotice = "Cleared stale unsent drafts."
                                        }
                                    }
                                },
                                onPickFile = { filePickerLauncher.launch(arrayOf("*/*")) },
                                onClearAttachment = {
                                    attachmentName = null
                                    attachmentPreview = null
                                },
                                onOpenBrowserFullscreen = { activeScreen = FridayScreen.BROWSER_LIVE },
                                onQuickTakeoverBrowser = {
                                    if ((!isTeammateMode || liveScopes.canTakeover) && activeBrowserTaskId.isNotBlank()) {
                                        activeScreen = FridayScreen.BROWSER_LIVE
                                        scope.launch {
                                            activeTransport.pauseTakeover(activeBrowserTaskId, activeBrowserOriginUrl)
                                                .onSuccess { st -> takeoverState = st }
                                        }
                                    }
                                },
                                onSendMessage = { rawText ->
                                    val pickedFile = attachmentName
                                    val pickedDraft = attachmentPreview
                                    attachmentName = null
                                    attachmentPreview = null
                                    val displayBody = rawText.ifBlank { "Shared file: ${pickedFile.orEmpty()}" }
                                    val now = System.currentTimeMillis()
                                    val threadTitle = displayBody.take(36)

                                    scope.launch {
                                        if (!privateSession) {
                                            db.threadDao().upsert(
                                                ChatThreadEntity(
                                                    threadId = activeThreadId,
                                                    title = threadTitle,
                                                    lastPreview = displayBody,
                                                    createdUtc = now,
                                                    updatedUtc = now,
                                                )
                                            )
                                        }
                                        val clientId = "msg-${UUID.randomUUID().toString().take(12)}"
                                        pickedDraft?.imageBitmap?.let { bmp ->
                                            sentThumbs[clientId] = bmp
                                        }

                                        if (offlineMode || !useLiveServer) {
                                            val draft = outboxRepo.enqueueMessage(
                                                threadId = activeThreadId,
                                                targetDevice = selectedDevice,
                                                body = displayBody,
                                                attachmentRef = pickedFile,
                                            )
                                            pickedDraft?.imageBitmap?.let { bmp ->
                                                sentThumbs[draft.clientId] = bmp
                                            }
                                            if (offlineMode) return@launch

                                            isReplying = true
                                            outboxRepo.flushPending(activeTransport)
                                            eventSync.syncOnce()
                                            val aiPrompt = buildString {
                                                append(displayBody)
                                                if (!pickedFile.isNullOrBlank()) {
                                                    append("\n[Attached file: ").append(pickedFile).append("]")
                                                }
                                                val snippet = pickedDraft?.textExcerpt
                                                if (!snippet.isNullOrBlank()) {
                                                    append("\n[Excerpt]\n").append(snippet)
                                                }
                                            }
                                            activeTransport.routeModelMessage(
                                                requestId = "chat-${draft.clientId}",
                                                prompt = aiPrompt,
                                                purpose = "simple_qa",
                                                providerGrant = true,
                                            ).onSuccess { reply ->
                                                val tag = if (reply.fallbackUsed) reply.model else reply.model.ifBlank { reply.role }
                                                db.messageDao().upsertAll(
                                                    listOf(
                                                        MessageEntity(
                                                            messageId = "AI-${reply.requestId}",
                                                            threadId = activeThreadId,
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
                                                statusNotice = "AI unavailable: ${err.message ?: "check coordinator"}"
                                            }
                                            isReplying = false
                                            return@launch
                                        }

                                        // Direct instant chat display when online — never show "waiting to sync"
                                        val localPlaceholder = MessageEntity(
                                            messageId = "LOCAL-$clientId",
                                            threadId = activeThreadId,
                                            clientId = clientId,
                                            senderDevice = selectedDevice,
                                            body = displayBody,
                                            artifactId = pickedFile,
                                            seq = now,
                                            createdUtc = now,
                                            deliveryStage = DeliveryStage.SERVER_ACCEPTED.name,
                                        )
                                        if (privateSession) {
                                            privateMessages = privateMessages + localPlaceholder
                                        } else {
                                            db.messageDao().upsertAll(listOf(localPlaceholder))
                                        }
                                        isReplying = true
                                        val atts = if (pickedDraft != null) {
                                            listOf(
                                                InlineAttachmentPayload(
                                                    name = pickedDraft.name,
                                                    mimeType = pickedDraft.mimeType,
                                                    base64Data = pickedDraft.base64Data,
                                                    textExcerpt = pickedDraft.textExcerpt,
                                                )
                                            )
                                        } else {
                                            emptyList()
                                        }
                                        val privHistory = if (privateSession) {
                                            privateMessages.takeLast(12).map { m ->
                                                (if (m.senderDevice.startsWith("friday-ai")) "model" else "user") to m.body
                                            }
                                        } else {
                                            emptyList()
                                        }
                                        activeTransport.dispatchChat(
                                            threadId = activeThreadId,
                                            threadTitle = threadTitle,
                                            clientId = clientId,
                                            requestId = "chat-$clientId",
                                            prompt = displayBody,
                                            attachments = atts,
                                            privateSession = privateSession,
                                            history = privHistory,
                                        ).onSuccess { res ->
                                            val aiReplyEntity = MessageEntity(
                                                messageId = res.aiMessage?.messageId ?: "AI-${res.requestId}",
                                                threadId = activeThreadId,
                                                clientId = res.aiMessage?.clientId ?: "ai-${res.requestId}",
                                                senderDevice = "friday-ai (${res.model.ifBlank { res.role }})",
                                                body = res.replyText,
                                                seq = res.aiMessage?.seq ?: (now + 1),
                                                createdUtc = System.currentTimeMillis(),
                                                deliveryStage = DeliveryStage.SERVER_ACCEPTED.name,
                                            )
                                            if (privateSession) {
                                                privateMessages = privateMessages + aiReplyEntity
                                            } else {
                                                val userMsg = res.userMessage
                                                db.messageDao().deleteLocalPlaceholder(clientId)
                                                db.messageDao().upsertAll(
                                                    listOf(
                                                        MessageEntity(
                                                            messageId = userMsg?.messageId ?: "MSG-$clientId",
                                                            threadId = activeThreadId,
                                                            clientId = clientId,
                                                            senderDevice = userMsg?.senderDevice ?: selectedDevice,
                                                            body = displayBody,
                                                            artifactId = pickedFile,
                                                            seq = userMsg?.seq ?: now,
                                                            createdUtc = now,
                                                            deliveryStage = DeliveryStage.SERVER_ACCEPTED.name,
                                                        ),
                                                        aiReplyEntity,
                                                    )
                                                )
                                            }
                                            if (res.browserActive && res.taskId.isNotBlank()) {
                                                activeBrowserTaskId = res.taskId
                                                activeBrowserOriginUrl = res.originUrl
                                                activeBrowserFrame = null
                                                refreshCoordinatorState()
                                            } else if (res.taskId.isNotBlank()) {
                                                refreshCoordinatorState()
                                            }
                                        }.onFailure { err ->
                                            statusNotice = "Connection issue: ${err.message ?: "check coordinator"}"
                                        }
                                        isReplying = false
                                    }
                                },
                            )

                            FridayScreen.TASKS -> TasksScreen(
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
                                takeoverState = takeoverState,
                                artifacts = artifacts,
                                taskNotice = taskNotice,
                                onRefreshTasks = { refreshCoordinatorState() },
                                onCreateNewTask = { goalText ->
                                    scope.launch {
                                        activeTransport.dispatchChat(
                                            threadId = "tasks-workspace",
                                            threadTitle = goalText.take(32),
                                            clientId = "",
                                            requestId = "req-${System.nanoTime()}",
                                            prompt = goalText,
                                            purpose = "task_dispatch",
                                            privateSession = true,
                                        ).onSuccess { res ->
                                            taskNotice = if (res.taskId.isNotBlank()) {
                                                activeBrowserTaskId = res.taskId
                                                activeBrowserOriginUrl = res.originUrl
                                                "Started task ${res.taskId}"
                                            } else {
                                                res.replyText.take(120)
                                            }
                                            refreshCoordinatorState()
                                        }.onFailure { err ->
                                            taskNotice = err.message ?: "Failed to dispatch task"
                                        }
                                    }
                                },
                                onOpenLiveBrowser = { tid ->
                                    if (tid == "__start_interactive__") {
                                        startInteractiveBrowserSession()
                                    } else {
                                        activeBrowserTaskId = tid
                                        activeScreen = FridayScreen.BROWSER_LIVE
                                    }
                                },
                                onRunLayoutCheck = {
                                    scope.launch {
                                        activeTransport.createBrowserLayoutTask().onSuccess { created ->
                                            db.taskDao().upsertAll(listOf(created))
                                            taskNotice = "${created.taskId}: ${created.evidenceSummary}"
                                            activeTransport.fetchArtifacts(created.taskId).onSuccess { artifacts = it }
                                        }.onFailure { err ->
                                            taskNotice = err.message ?: "Failed to queue layout check"
                                        }
                                    }
                                },
                                onPauseTakeover = { id ->
                                    scope.launch {
                                        activeTransport.pauseTakeover(id, "http://127.0.0.1:4173/login").onSuccess { st ->
                                            takeoverState = st
                                            taskNotice = "Takeover active: snapshots suspended (gen ${st.generation})"
                                        }.onFailure { err ->
                                            taskNotice = err.message ?: "Pause failed"
                                        }
                                    }
                                },
                                onResumeTakeover = { id ->
                                    scope.launch {
                                        activeTransport.resumeTakeover(id).onSuccess { st ->
                                            takeoverState = st
                                            taskNotice = "Automation resumed (gen ${st.generation})"
                                        }.onFailure { err ->
                                            taskNotice = err.message ?: "Resume failed"
                                        }
                                    }
                                },
                                onStopTakeover = { id ->
                                    scope.launch {
                                        activeTransport.stopTakeover(id).onSuccess { st ->
                                            takeoverState = st
                                            db.taskDao().updateState(id, "cancelled", "owner_takeover_stop", System.currentTimeMillis())
                                            taskNotice = "Browser session stopped"
                                        }.onFailure { err ->
                                            taskNotice = err.message ?: "Stop failed"
                                        }
                                    }
                                },
                            )

                            FridayScreen.DEVICES -> DeviceScreen(
                                devices = devices,
                                activeDeviceId = selectedDevice,
                                onRefreshDevices = {
                                    capabilityEntries = capabilityRegistry.recheckAll(context)
                                    refreshCoordinatorState()
                                },
                                onOpenDeviceDetail = { dev -> inspectDevice(dev) },
                                onSelectDevice = { devId ->
                                    selectedDevice = devId
                                    activeScreen = FridayScreen.CHAT
                                },
                                onRevokeDevice = { devId ->
                                    statusNotice = "Device $devId revoke requires server confirmation."
                                },
                                capabilities = capabilityEntries,
                                utilityStatus = utilityStatus,
                                disambiguationChoices = disambiguationChoices,
                                onRecheckCapabilities = {
                                    capabilityEntries = capabilityRegistry.recheckAll(context)
                                    val rev = capabilityRegistry.bumpRevision()
                                    val caps = capabilityRegistry.coarseCapabilitiesForVps()
                                    scope.launch {
                                        activeTransport.updateSelfCapabilities(rev, "remote_ready", caps)
                                            .onSuccess { synced ->
                                                utilityStatus = "Synced v${synced.accessRevision} capabilities (${caps.size} features)"
                                            }
                                            .onFailure {
                                                utilityStatus = "Local recheck complete (${caps.size} features tracked)"
                                            }
                                    }
                                },
                                onCheckMicAnswer = {
                                    capabilityEntries = capabilityRegistry.recheckAll(context)
                                    val micGranted = capabilityEntries.firstOrNull { it.key == "mic" }?.granted == true
                                    utilityStatus = when (val res = NetworkActions.checkMicBeforeAnswer(micGranted, true)) {
                                        is MicAnswerCheckResult.Ready -> res.note
                                        is MicAnswerCheckResult.Limited -> res.explanation
                                    }
                                },
                                onDraftAmbiguousContact = {
                                    val sampleContacts = listOf(
                                        ContactCandidate("c1", "Rahul Verma (Work)", "+91-98xxx-111", "content://contacts/1"),
                                        ContactCandidate("c2", "Rahul Verma (Personal)", "+91-98xxx-222", "content://contacts/2"),
                                    )
                                    when (val res = contactActions.resolveDraftContact("Rahul", sampleContacts)) {
                                        is ContactResolution.Resolved -> {
                                            disambiguationChoices = emptyList()
                                            utilityStatus = "Draft recipient: ${res.contact.displayName}"
                                        }
                                        is ContactResolution.NeedsDisambiguation -> {
                                            disambiguationChoices = res.candidates
                                            utilityStatus = res.prompt
                                        }
                                        is ContactResolution.NotFound -> {
                                            disambiguationChoices = emptyList()
                                            utilityStatus = "No matching contact found."
                                        }
                                    }
                                },
                                onPickContactCandidate = { picked ->
                                    disambiguationChoices = emptyList()
                                    contactActions.purgeTransientCache()
                                    utilityStatus = "Selected ${picked.displayName} (${picked.contactUri})"
                                },
                                onConnectEarbuds = {
                                    capabilityEntries = capabilityRegistry.recheckAll(context)
                                    val btGranted = capabilityEntries.firstOrNull { it.key == "bluetooth_audio" }?.granted == true
                                    val outcome = NetworkActions.requestBluetoothAudioConnect(
                                        deviceName = "Owner Earbuds",
                                        bluetoothConnectGranted = btGranted,
                                        supportsDirectProfileApi = false,
                                    )
                                    utilityStatus = outcome.explanation
                                },
                                onCheckLocalHotspot = {
                                    val hs = NetworkActions.evaluateHotspotState(
                                        localOnlyHotspotActive = true,
                                        internetTetherActive = false,
                                        carrierProvisioned = false,
                                    )
                                    utilityStatus = hs.explanation
                                },
                            )

                            FridayScreen.MEMORY -> MemoryScreen(
                                ownerName = session.displayName,
                                threadCount = threads.size,
                                deviceCount = devices.size,
                                privateSession = privateSession,
                                memories = memories,
                                reminders = reminders,
                                memoryNotice = memoryNotice,
                                onTogglePrivateSession = { enabled ->
                                    privateSession = enabled
                                    SessionStore.savePrivateSession(context, enabled)
                                    if (!enabled) {
                                        privateMessages = emptyList()
                                    }
                                    memoryNotice = if (enabled) {
                                        "Private Session ON: chats stay temporary and zero facts are saved."
                                    } else {
                                        "Private Session OFF: ephemeral chat cleared cleanly."
                                    }
                                },
                                onSearch = { q ->
                                    memoryQuery = q
                                    scope.launch {
                                        activeTransport.searchMemory(q).onSuccess { res ->
                                            memories = res.hits
                                            if (res.abstained && q.isNotBlank()) {
                                                memoryNotice = res.replyText
                                            } else if (memoryNotice.startsWith("Clear") || memoryNotice.startsWith("Pakka")) {
                                                memoryNotice = ""
                                            }
                                        }
                                    }
                                },
                                onAddMemory = { proj, body ->
                                    scope.launch {
                                        activeTransport.writeMemory(
                                            recordType = "fact",
                                            project = proj,
                                            sensitivity = "SHARED",
                                            contentText = body,
                                            sourceRef = "android:editor",
                                        ).onSuccess {
                                            memoryNotice = "Saved fact."
                                            refreshCoordinatorState()
                                        }.onFailure { err ->
                                            memoryNotice = err.message ?: "Save failed"
                                        }
                                    }
                                },
                                onPinMemory = { item ->
                                    scope.launch {
                                        activeTransport.pinMemory(item.memoryId, !item.pinned).onSuccess {
                                            refreshCoordinatorState()
                                        }
                                    }
                                },
                                onEditMemory = { item, updated ->
                                    scope.launch {
                                        activeTransport.editMemory(item.memoryId, item.version, updated).onSuccess {
                                            memoryNotice = "Updated v${it.version}."
                                            refreshCoordinatorState()
                                        }.onFailure { err ->
                                            memoryNotice = err.message ?: "Edit conflict"
                                        }
                                    }
                                },
                                onForgetMemory = { item ->
                                    scope.launch {
                                        activeTransport.forgetMemory(item.memoryId, item.version).onSuccess {
                                            memoryNotice = "Forgotten everywhere (tombstoned)."
                                            refreshCoordinatorState()
                                        }.onFailure { err ->
                                            memoryNotice = err.message ?: "Forget failed"
                                        }
                                    }
                                },
                                onExportMemory = {
                                    scope.launch {
                                        activeTransport.exportMemory().onSuccess { note ->
                                            memoryNotice = note
                                        }.onFailure { err ->
                                            memoryNotice = err.message ?: "Export failed"
                                        }
                                    }
                                },
                                onShiftReminder = { hint, timeStr ->
                                    scope.launch {
                                        activeTransport.shiftReminder(hint, timeStr).onSuccess { reply ->
                                            memoryNotice = reply
                                            refreshCoordinatorState()
                                        }.onFailure { err ->
                                            memoryNotice = err.message ?: "Shift failed"
                                        }
                                    }
                                },
                            )

                            FridayScreen.SETTINGS -> SettingsScreen(
                                coordinatorUrl = session.coordinatorUrl,
                                offlineMode = offlineMode,
                                liveServerMode = useLiveServer,
                                modelRoles = modelRoles,
                                isAdmin = !isTeammateMode,
                                userScopesList = userScopesList,
                                notificationStatus = notificationStatus,
                                onToggleOffline = { isOff ->
                                    offlineMode = isOff
                                    mockTransport.online = !isOff
                                    if (!isOff) refreshCoordinatorState()
                                },
                                onToggleLiveServer = { live ->
                                    useLiveServer = live
                                    SessionStore.save(context, session.copy(isLiveCoordinator = live))
                                    refreshCoordinatorState()
                                },
                                onRefreshModels = { refreshCoordinatorState() },
                                onUpdateUserScopes = { targetUser, updatedScopes ->
                                    scope.launch {
                                        activeTransport.updateUserScopes(targetUser, updatedScopes).onSuccess { savedScopes ->
                                            userScopesList = userScopesList.map { entry ->
                                                if (entry.username.equals(targetUser, ignoreCase = true)) {
                                                    entry.copy(scopes = savedScopes)
                                                } else {
                                                    entry
                                                }
                                            }
                                            if (targetUser.equals(session.username, ignoreCase = true)) {
                                                liveScopes = savedScopes
                                            }
                                            statusNotice = "Updated permissions for @$targetUser"
                                        }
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
                                            "FRIDAY Notice",
                                            "Notifications active on this device.",
                                        )
                                        notificationStatus = res.fold(
                                            onSuccess = { "Notification sent cleanly (PRIVATE)" },
                                            onFailure = { err -> "Blocked: ${err.message}" },
                                        )
                                    }
                                },
                                onEmergencyPause = {
                                    statusNotice = "Automations paused."
                                },
                                onSignOut = onSignOut,
                            )

                            FridayScreen.DEVICE_DETAIL -> {
                                val dev = inspectedDevice ?: devices.firstOrNull()
                                if (dev != null) {
                                    DeviceDetailScreen(
                                        device = dev,
                                        report = deviceTelemetryReport,
                                        galleryPage = deviceGalleryPage,
                                        galleryItems = deviceGalleryItems,
                                        galleryLoading = deviceGalleryLoading,
                                        commandFeedback = deviceCommandFeedback,
                                        isLoading = deviceTelemetryLoading,
                                        errorText = deviceTelemetryError,
                                        isActiveChatTarget = dev.deviceId == selectedDevice,
                                        onBack = { activeScreen = FridayScreen.DEVICES },
                                        onRefresh = {
                                            scope.launch {
                                                runDeviceUtilityAction(dev, "refresh_telemetry")
                                            }
                                        },
                                        onLoadMoreGallery = {
                                            if (!deviceGalleryLoading) {
                                                deviceGalleryLoading = true
                                                scope.launch {
                                                    val nextOffset = deviceGalleryItems.size
                                                    activeTransport.fetchDeviceGallery(dev.deviceId, offset = nextOffset, limit = 30)
                                                        .onSuccess { page ->
                                                            deviceGalleryPage = page
                                                            val existingIdx = deviceGalleryItems.map { it.index }.toSet()
                                                            deviceGalleryItems = deviceGalleryItems + page.items.filter { it.index !in existingIdx }
                                                        }
                                                    deviceGalleryLoading = false
                                                }
                                            }
                                        },
                                        onSendUtilityCommand = { cmdName ->
                                            scope.launch {
                                                runDeviceUtilityAction(dev, cmdName)
                                            }
                                        },
                                        onUseInChat = { id ->
                                            selectedDevice = id
                                            activeScreen = FridayScreen.CHAT
                                        },
                                        onRevoke = { id ->
                                            statusNotice = "Device $id revoke requires server confirmation."
                                        },
                                    )
                                } else {
                                    activeScreen = FridayScreen.DEVICES
                                }
                            }

                            FridayScreen.BROWSER_LIVE -> LiveBrowserScreen(
                                taskId = activeBrowserTaskId.ifBlank { "live" },
                                frame = activeBrowserFrame,
                                originUrl = activeBrowserOriginUrl,
                                isTeammateMode = isTeammateMode,
                                canTakeover = !isTeammateMode || liveScopes.canTakeover,
                                notice = browserNotice,
                                onBackToChat = { activeScreen = FridayScreen.CHAT },
                                onPauseTakeover = {
                                    scope.launch {
                                        activeTransport.pauseTakeover(activeBrowserTaskId, activeBrowserOriginUrl).onSuccess { st ->
                                            takeoverState = st
                                            activeBrowserFrame = activeBrowserFrame?.copy(takeoverState = st.state)
                                            browserNotice = "You now have interactive control."
                                        }.onFailure { err -> browserNotice = err.message ?: "Takeover failed" }
                                    }
                                },
                                onResumeTakeover = {
                                    scope.launch {
                                        activeTransport.resumeTakeover(activeBrowserTaskId, activeBrowserOriginUrl).onSuccess { st ->
                                            takeoverState = st
                                            activeBrowserFrame = activeBrowserFrame?.copy(takeoverState = st.state)
                                            browserNotice = "AI control resumed."
                                        }.onFailure { err -> browserNotice = err.message ?: "Resume failed" }
                                    }
                                },
                                onStopTakeover = {
                                    scope.launch {
                                        activeTransport.stopTakeover(activeBrowserTaskId).onSuccess { st ->
                                            takeoverState = st
                                            activeBrowserFrame = activeBrowserFrame?.copy(takeoverState = st.state, taskState = "cancelled")
                                            browserNotice = "Browser session stopped."
                                        }
                                    }
                                },
                                onTapNormalized = { x, y ->
                                    sendBrowserInputImmediate("tap", xNorm = x, yNorm = y)
                                },
                                onSendType = { txt ->
                                    sendBrowserInputImmediate("type", textValue = txt)
                                },
                                onScrollDown = {
                                    sendBrowserInputImmediate("scroll", yNorm = 0.6f)
                                },
                                onScrollUp = {
                                    sendBrowserInputImmediate("scroll_up", yNorm = 0.6f)
                                },
                                onSendKey = { keyName ->
                                    sendBrowserInputImmediate("key", textValue = keyName)
                                },
                                onNavigateUrl = { url ->
                                    sendBrowserInputImmediate("navigate", urlValue = url)
                                },
                                onGoBackPage = {
                                    sendBrowserInputImmediate("back")
                                },
                                onRefreshPage = {
                                    sendBrowserInputImmediate("refresh")
                                },
                                onStartInteractiveBrowser = {
                                    startInteractiveBrowserSession(activeBrowserOriginUrl.ifBlank { "https://duckduckgo.com" })
                                },
                            )

                            FridayScreen.CALL -> {
                                val micPermGranted = ContextCompat.checkSelfPermission(
                                    context,
                                    Manifest.permission.RECORD_AUDIO,
                                ) == PackageManager.PERMISSION_GRANTED
                                val camPermGranted = ContextCompat.checkSelfPermission(
                                    context,
                                    Manifest.permission.CAMERA,
                                ) == PackageManager.PERMISSION_GRANTED
                                val hwCaps = CameraHardwareCaps(
                                    hasFront = true,
                                    hasRear = true,
                                    supportsConcurrentDual = false,
                                    cameraPermitted = camPermGranted,
                                )
                                CallScreen(
                                    criticalIncidentText = statusNotice.takeIf {
                                        it.startsWith("Incoming", ignoreCase = true) ||
                                            it.startsWith("Critical", ignoreCase = true)
                                    }.orEmpty(),
                                    audioSnapshot = callAudioSnapshot,
                                    cameraSelection = cameraSelection,
                                    duplexConnected = duplexConnected,
                                    duplexModel = duplexModel,
                                    audioLevel = duplexAudioLevel,
                                    speakerOn = speakerOn,
                                    liveUserTranscript = liveUserTranscript,
                                    liveAiTranscript = liveAiTranscript,
                                    onToggleSpeaker = {
                                        val nextSpk = !speakerOn
                                        speakerOn = nextSpk
                                        duplexClient?.setSpeakerphone(nextSpk)
                                        CallForegroundCoordinator.updateAudioVideoState(
                                            context,
                                            speaker = nextSpk,
                                            video = cameraSelection.activeMode != CameraFeedMode.OFF,
                                        )
                                    },
                                    onStartCall = { startRealVoiceCall() },
                                    onToggleMute = {
                                        callAudioSnapshot = callController.toggleMute(micPermitted = true)
                                        duplexClient?.setMuted(callAudioSnapshot.muted)
                                    },
                                    onSelectCamera = { requested ->
                                        cameraSelection = CameraChooser.select(requested, hwCaps)
                                        CallForegroundCoordinator.updateAudioVideoState(
                                            context,
                                            speaker = speakerOn,
                                            video = cameraSelection.activeMode != CameraFeedMode.OFF,
                                        )
                                    },
                                    onFlipCamera = {
                                        cameraSelection = CameraChooser.flip(cameraSelection.activeMode, hwCaps)
                                        CallForegroundCoordinator.updateAudioVideoState(
                                            context,
                                            speaker = speakerOn,
                                            video = cameraSelection.activeMode != CameraFeedMode.OFF,
                                        )
                                    },
                                    onSendVoiceTurn = { spoken ->
                                        duplexClient?.sendTextTurn(spoken)
                                        val sid = callAudioSnapshot.sessionId
                                        val gen = callAudioSnapshot.turnGeneration
                                        if (!duplexConnected) {
                                            scope.launch {
                                                activeTransport.submitLiveTurn(sid, gen, spoken).onSuccess { res ->
                                                    callController.enqueueReply(res.turnGeneration, res.correctedTarget, res.replyText)
                                                    callAudioSnapshot = callController.snapshot
                                                }.onFailure { err ->
                                                    callAudioSnapshot = callController.onTransportDropped()
                                                    statusNotice = err.message ?: "Live turn dropped"
                                                }
                                            }
                                        }
                                    },
                                    onInterruptAndPivot = { newTarget ->
                                        val sid = callAudioSnapshot.sessionId
                                        callAudioSnapshot = callController.interruptAndPivot(newTarget)
                                        scope.launch {
                                            activeTransport.interruptLiveSession(sid, "barge_in", newTarget)
                                        }
                                    },
                                    onOpenTextChat = { activeScreen = FridayScreen.CHAT },
                                    incomingSnapshot = incomingSnapshot,
                                    onTriggerDemoInvite = {
                                        scope.launch {
                                            val nowMs = System.currentTimeMillis()
                                            activeTransport.createCallInvite("Confirmed production checkout incident", 35L)
                                                .onSuccess { inv ->
                                                    val push = OpaquePushInvite(
                                                        callId = inv.callId,
                                                        expiresUtc = inv.expiresUtc,
                                                        ttlSeconds = 35,
                                                        privacySafeTitle = inv.privacySafeTitle,
                                                    )
                                                    OpaqueInviteProcessor.receivePushInvite(
                                                        context = context,
                                                        invite = push,
                                                        nowMs = nowMs,
                                                        ownerCallEnabled = true,
                                                        postSystemNotification = false,
                                                    )
                                                    incomingSnapshot = incomingCoordinator.onIncomingInviteOffered(push, nowMs)
                                                }
                                        }
                                    },
                                    onAnswerIncomingInvite = { cid -> acceptIncomingCall(cid) },
                                    onDeclineIncomingInvite = { cid -> declineIncomingCall(cid) },
                                    onEnableSeparateVideo = {
                                        incomingSnapshot = incomingCoordinator.grantSeparateVideoConsent()
                                    },
                                    onSampledVideoFrame = { jpegBytes ->
                                        duplexClient?.sendVideoFrameJpeg(jpegBytes)
                                    },
                                    onEmergencyStop = {
                                        val sid = callAudioSnapshot.sessionId
                                        CallForegroundCoordinator.stopAll(context)
                                        duplexClient = null
                                        duplexConnected = false
                                        speakerOn = false
                                        NotificationHelper.cancelCallInviteNotification(context)
                                        incomingSnapshot = incomingCoordinator.disconnectAndFinalize()
                                        callAudioSnapshot = callController.hangUp()
                                        cameraSelection = CameraChooser.select(CameraFeedMode.OFF, hwCaps)
                                        scope.launch {
                                            try {
                                                if (sid.isNotBlank()) {
                                                    activeTransport.endLiveSession(sid)
                                                }
                                                tasks.firstOrNull()?.let {
                                                    activeTransport.cancelTask(it.taskId, "emergency_call_stop")
                                                    db.taskDao().updateState(it.taskId, "cancelled", "emergency_call_stop", System.currentTimeMillis())
                                                }
                                            } finally {
                                                activeScreen = FridayScreen.CHAT
                                            }
                                        }
                                    },
                                )
                            }
                        }
                    }

                    if (incomingSnapshot.telecomState == TelecomCallState.OFFERED_RINGING &&
                        incomingSnapshot.activeInvite != null &&
                        effectiveScreen != FridayScreen.CALL
                    ) {
                        val ringInv = incomingSnapshot.activeInvite!!
                        Surface(
                            color = PureWhite,
                            shape = RoundedCornerShape(18.dp),
                            border = BorderStroke(1.5.dp, MarvelRed),
                            shadowElevation = 6.dp,
                            modifier = Modifier
                                .align(Alignment.TopCenter)
                                .fillMaxWidth()
                                .padding(horizontal = 12.dp, vertical = 10.dp),
                        ) {
                            Row(
                                modifier = Modifier.padding(horizontal = 14.dp, vertical = 12.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(10.dp),
                            ) {
                                Column(Modifier.weight(1f)) {
                                    Text(ringInv.privacySafeTitle, color = InkBlack, style = MaterialTheme.typography.titleSmall)
                                    Text("Tap Pick Up to talk live with FRIDAY", color = MarvelDarkRed, style = MaterialTheme.typography.bodySmall)
                                }
                                Button(
                                    onClick = {
                                        FridayHaptics.confirm(rootView)
                                        acceptIncomingCall(ringInv.callId)
                                    },
                                    colors = ButtonDefaults.buttonColors(containerColor = EmeraldGreen, contentColor = PureWhite),
                                    shape = RoundedCornerShape(10.dp),
                                    contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                                ) {
                                    Icon(Icons.Rounded.Call, contentDescription = null, modifier = Modifier.size(16.dp))
                                    Spacer(Modifier.width(4.dp))
                                    Text("Pick Up")
                                }
                                OutlinedButton(
                                    onClick = {
                                        FridayHaptics.warning(rootView)
                                        declineIncomingCall(ringInv.callId)
                                    },
                                    border = BorderStroke(1.dp, MarvelRed),
                                    shape = RoundedCornerShape(10.dp),
                                    contentPadding = PaddingValues(horizontal = 10.dp, vertical = 6.dp),
                                ) {
                                    Icon(Icons.Rounded.CallEnd, contentDescription = "Decline", tint = MarvelDarkRed, modifier = Modifier.size(16.dp))
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

private suspend fun readAttachmentSafe(context: Context, uri: Uri): AttachmentDraft = withContext(Dispatchers.IO) {
    var displayName = "attachment"
    var sizeBytes = 0L
    context.contentResolver.query(uri, null, null, null, null)?.use { cursor ->
        val nameIdx = cursor.getColumnIndex(OpenableColumns.DISPLAY_NAME)
        val sizeIdx = cursor.getColumnIndex(OpenableColumns.SIZE)
        if (cursor.moveToFirst()) {
            if (nameIdx >= 0) displayName = cursor.getString(nameIdx) ?: displayName
            if (sizeIdx >= 0) sizeBytes = cursor.getLong(sizeIdx)
        }
    }
    val mime = context.contentResolver.getType(uri) ?: guessMimeFromName(displayName)
    val rawBytes = runCatching {
        context.contentResolver.openInputStream(uri)?.use { it.readBytes() }
    }.getOrNull() ?: ByteArray(0)
    if (sizeBytes <= 0L) sizeBytes = rawBytes.size.toLong()

    val isImage = mime.startsWith("image/")
    if (isImage && rawBytes.isNotEmpty()) {
        val decoded = BitmapFactory.decodeByteArray(rawBytes, 0, rawBytes.size)
        if (decoded != null) {
            val scale = minOf(1f, 960f / maxOf(decoded.width, decoded.height))
            val w = (decoded.width * scale).toInt().coerceAtLeast(1)
            val h = (decoded.height * scale).toInt().coerceAtLeast(1)
            val resized = if (scale < 1f) android.graphics.Bitmap.createScaledBitmap(decoded, w, h, true) else decoded
            val baos = java.io.ByteArrayOutputStream()
            resized.compress(android.graphics.Bitmap.CompressFormat.JPEG, 78, baos)
            val imgB64 = Base64.encodeToString(baos.toByteArray(), Base64.NO_WRAP)
            return@withContext AttachmentDraft(
                name = displayName,
                mimeType = "image/jpeg",
                sizeBytes = sizeBytes,
                base64Data = imgB64,
                imageBitmap = resized.asImageBitmap(),
            )
        }
    }

    val isText = mime.startsWith("text/") || displayName.endsWith(".txt", true) ||
        displayName.endsWith(".md", true) || displayName.endsWith(".json", true) ||
        displayName.endsWith(".csv", true) || displayName.endsWith(".log", true) ||
        displayName.endsWith(".py", true) || displayName.endsWith(".kt", true) ||
        displayName.endsWith(".go", true) || displayName.endsWith(".ts", true) ||
        displayName.endsWith(".js", true) || displayName.endsWith(".xml", true)
    if (isText && rawBytes.isNotEmpty()) {
        val snippet = String(rawBytes, 0, minOf(rawBytes.size, 16384), Charsets.UTF_8)
        return@withContext AttachmentDraft(
            name = displayName,
            mimeType = mime.ifBlank { "text/plain" },
            sizeBytes = sizeBytes,
            textExcerpt = snippet,
        )
    }

    val boundedB64 = if (rawBytes.isNotEmpty() && rawBytes.size <= 1_500_000) {
        Base64.encodeToString(rawBytes, Base64.NO_WRAP)
    } else {
        ""
    }
    AttachmentDraft(
        name = displayName,
        mimeType = mime.ifBlank { "application/octet-stream" },
        sizeBytes = sizeBytes,
        base64Data = boundedB64,
    )
}

private fun guessMimeFromName(name: String): String = when {
    name.endsWith(".pdf", true) -> "application/pdf"
    name.endsWith(".png", true) -> "image/png"
    name.endsWith(".jpg", true) || name.endsWith(".jpeg", true) -> "image/jpeg"
    name.endsWith(".webp", true) -> "image/webp"
    name.endsWith(".mp3", true) -> "audio/mpeg"
    name.endsWith(".wav", true) -> "audio/wav"
    name.endsWith(".mp4", true) -> "video/mp4"
    else -> "application/octet-stream"
}
