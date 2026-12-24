package com.ajay.friday.ui

import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.ajay.friday.R
import com.ajay.friday.call.CallAudioSnapshot
import com.ajay.friday.call.CallLifecycleState
import com.ajay.friday.call.CameraFeedMode
import com.ajay.friday.call.CameraSelectionState
import com.ajay.friday.call.IncomingCallSnapshot
import com.ajay.friday.call.TelecomCallState
import com.ajay.friday.sync.RemoteModelRole
import com.ajay.friday.theme.AmberBg
import com.ajay.friday.theme.AmberPending
import com.ajay.friday.theme.EmeraldGreen
import com.ajay.friday.theme.EmeraldSoft
import com.ajay.friday.theme.HairlineBorder
import com.ajay.friday.theme.InkBlack
import com.ajay.friday.theme.InkMuted
import com.ajay.friday.theme.MarvelDarkRed
import com.ajay.friday.theme.MarvelRed
import com.ajay.friday.theme.MarvelSoftRed
import com.ajay.friday.theme.PureWhite

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun CallScreen(
    criticalIncidentText: String,
    audioSnapshot: CallAudioSnapshot = CallAudioSnapshot(),
    cameraSelection: CameraSelectionState = CameraSelectionState(),
    onStartCall: () -> Unit = {},
    onToggleMute: () -> Unit = {},
    onSelectCamera: (CameraFeedMode) -> Unit = {},
    onFlipCamera: () -> Unit = {},
    onSendVoiceTurn: (String) -> Unit = {},
    onInterruptAndPivot: (String) -> Unit = {},
    onOpenTextChat: () -> Unit = {},
    incomingSnapshot: IncomingCallSnapshot = IncomingCallSnapshot(),
    onTriggerDemoInvite: () -> Unit = {},
    onAnswerIncomingInvite: (String) -> Unit = {},
    onDeclineIncomingInvite: (String) -> Unit = {},
    onEnableSeparateVideo: () -> Unit = {},
    onEmergencyStop: () -> Unit,
) {
    var turnDraft by remember { mutableStateOf("") }
    var pivotTargetDraft by remember { mutableStateOf("BeUnwrapd") }

    val isActive = audioSnapshot.lifecycle == CallLifecycleState.ACTIVE
    val isReconnecting = audioSnapshot.lifecycle == CallLifecycleState.RECONNECTING
    val pulseAlpha by rememberInfiniteTransition(label = "callPulse").animateFloat(
        initialValue = 0.65f,
        targetValue = 1.0f,
        animationSpec = infiniteRepeatable(tween(900), RepeatMode.Reverse),
        label = "pulseAlpha",
    )

    Column(
        modifier = Modifier.fillMaxSize(),
    ) {
        Column(
            modifier = Modifier
                .weight(1f)
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 16.dp, vertical = 12.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Image(
                    painter = painterResource(id = R.drawable.friday_profile),
                    contentDescription = "FRIDAY Voice Avatar",
                    contentScale = ContentScale.Crop,
                    modifier = Modifier
                        .size(56.dp)
                        .alpha(if (isActive) pulseAlpha else 0.92f)
                        .clip(CircleShape)
                        .border(2.dp, MarvelRed, CircleShape),
                )
                Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    Text("FRIDAY Live Call", color = InkBlack, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold)
                    val pillLabel = when (audioSnapshot.lifecycle) {
                        CallLifecycleState.ACTIVE -> "Live • Gen ${audioSnapshot.turnGeneration}"
                        CallLifecycleState.INTERRUPTING -> "Interrupting"
                        CallLifecycleState.RECONNECTING -> "Reconnecting"
                        CallLifecycleState.CLOSED -> "Ended (Closed)"
                        CallLifecycleState.CONNECTING -> "Connecting"
                        CallLifecycleState.DISCONNECTED -> "Ready (Muted Default)"
                    }
                    Surface(
                        color = if (isActive) EmeraldSoft else MarvelSoftRed,
                        shape = RoundedCornerShape(999.dp),
                    ) {
                        Text(
                            text = pillLabel,
                            color = if (isActive) EmeraldGreen else MarvelDarkRed,
                            style = MaterialTheme.typography.labelMedium,
                            modifier = Modifier.padding(horizontal = 10.dp, vertical = 3.dp),
                        )
                    }
                }
            }

            if (criticalIncidentText.isNotBlank()) {
                Surface(
                    color = PureWhite,
                    shape = RoundedCornerShape(16.dp),
                    border = BorderStroke(1.dp, MarvelRed.copy(alpha = 0.35f)),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        Surface(color = MarvelSoftRed, shape = RoundedCornerShape(999.dp)) {
                            Text(
                                "[CRITICAL INCIDENT CARD]",
                                color = MarvelDarkRed,
                                style = MaterialTheme.typography.labelMedium,
                                modifier = Modifier.padding(horizontal = 10.dp, vertical = 3.dp),
                            )
                        }
                        Text(criticalIncidentText, color = InkBlack, style = MaterialTheme.typography.bodyMedium)
                    }
                }
            }

            Surface(
                color = PureWhite,
                shape = RoundedCornerShape(14.dp),
                border = BorderStroke(1.dp, HairlineBorder),
                modifier = Modifier.fillMaxWidth(),
            ) {
                Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    Text(audioSnapshot.statusBanner, color = InkBlack, style = MaterialTheme.typography.bodyMedium)
                    Text(cameraSelection.statusLabel, color = InkMuted, style = MaterialTheme.typography.labelLarge)
                }
            }

            if (audioSnapshot.lastReplyText.isNotBlank() || audioSnapshot.pendingActionTarget.isNotBlank()) {
                Surface(
                    color = PureWhite,
                    shape = RoundedCornerShape(16.dp),
                    border = BorderStroke(1.dp, HairlineBorder),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        if (audioSnapshot.pendingActionTarget.isNotBlank()) {
                            Text(
                                "Target: ${audioSnapshot.pendingActionTarget} • Gen ${audioSnapshot.turnGeneration}",
                                color = MarvelDarkRed,
                                style = MaterialTheme.typography.labelMedium,
                            )
                        }
                        if (audioSnapshot.lastReplyText.isNotBlank()) {
                            Text(audioSnapshot.lastReplyText, color = InkBlack, style = MaterialTheme.typography.bodyMedium)
                        }
                    }
                }
            }

            FlowRow(
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                OutlinedButton(
                    onClick = { onSelectCamera(if (cameraSelection.activeMode == CameraFeedMode.OFF) CameraFeedMode.FRONT else CameraFeedMode.OFF) },
                    border = BorderStroke(1.dp, HairlineBorder),
                    shape = RoundedCornerShape(12.dp),
                    modifier = Modifier
                        .defaultMinSize(minHeight = 44.dp)
                        .semantics { contentDescription = "Toggle call camera" },
                ) {
                    Text(
                        if (cameraSelection.activeMode == CameraFeedMode.OFF) "Camera: Off" else "Camera: ${cameraSelection.activeMode.name}",
                        color = InkBlack,
                    )
                }
                OutlinedButton(
                    onClick = { onSelectCamera(CameraFeedMode.DUAL_COMPOSITE) },
                    border = BorderStroke(1.dp, HairlineBorder),
                    shape = RoundedCornerShape(12.dp),
                    modifier = Modifier
                        .defaultMinSize(minHeight = 44.dp)
                        .semantics { contentDescription = "Request Dual Camera" },
                ) {
                    Text("Dual Cam", color = InkBlack)
                }
                if (cameraSelection.flipControlOffered) {
                    OutlinedButton(
                        onClick = onFlipCamera,
                        border = BorderStroke(1.dp, HairlineBorder),
                        shape = RoundedCornerShape(12.dp),
                        modifier = Modifier
                            .defaultMinSize(minHeight = 44.dp)
                            .semantics { contentDescription = "Flip Camera" },
                    ) {
                        Text("Flip Cam", color = InkBlack)
                    }
                }
            }

            if (isActive) {
                Surface(
                    color = PureWhite,
                    shape = RoundedCornerShape(16.dp),
                    border = BorderStroke(1.dp, HairlineBorder),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        OutlinedTextField(
                            value = turnDraft,
                            onValueChange = { turnDraft = it },
                            placeholder = { Text("Hinglish speech turn (e.g. Check Presentation status)") },
                            singleLine = true,
                            modifier = Modifier
                                .fillMaxWidth()
                                .semantics { contentDescription = "Live voice transcript input" },
                        )
                        FlowRow(
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                            verticalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Button(
                                onClick = {
                                    val text = turnDraft.trim().ifBlank { "Check Presentation status" }
                                    turnDraft = ""
                                    onSendVoiceTurn(text)
                                },
                                colors = ButtonDefaults.buttonColors(containerColor = MarvelRed, contentColor = PureWhite),
                                shape = RoundedCornerShape(12.dp),
                                modifier = Modifier
                                    .defaultMinSize(minHeight = 44.dp)
                                    .semantics { contentDescription = "Send voice turn" },
                            ) {
                                Text("Speak Turn")
                            }
                            OutlinedButton(
                                onClick = { onInterruptAndPivot(pivotTargetDraft) },
                                border = BorderStroke(1.dp, MarvelRed.copy(alpha = 0.5f)),
                                shape = RoundedCornerShape(12.dp),
                                modifier = Modifier
                                    .defaultMinSize(minHeight = 44.dp)
                                    .semantics { contentDescription = "Interrupt playback and pivot target" },
                            ) {
                                Text("Interrupt & Pivot", color = MarvelDarkRed)
                            }
                        }
                    }
                }
            }

            if (audioSnapshot.offerTextFallback) {
                OutlinedButton(
                    onClick = onOpenTextChat,
                    border = BorderStroke(1.dp, MarvelRed),
                    shape = RoundedCornerShape(12.dp),
                    modifier = Modifier
                        .defaultMinSize(minHeight = 48.dp)
                        .semantics { contentDescription = "Continue in text chat" },
                ) {
                    Text("Continue in Text Chat", color = MarvelDarkRed)
                }
            }

            if (incomingSnapshot.telecomState == TelecomCallState.OFFERED_RINGING && incomingSnapshot.activeInvite != null) {
                val inv = incomingSnapshot.activeInvite
                Surface(
                    color = PureWhite,
                    shape = RoundedCornerShape(16.dp),
                    border = BorderStroke(1.dp, MarvelRed),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        Text(inv.privacySafeTitle, color = InkBlack, style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.Bold)
                        Text("Call ${inv.callId} • Voice claim only until video consented", color = InkMuted, style = MaterialTheme.typography.bodySmall)
                        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            Button(
                                onClick = { onAnswerIncomingInvite(inv.callId) },
                                colors = ButtonDefaults.buttonColors(containerColor = MarvelRed, contentColor = PureWhite),
                                shape = RoundedCornerShape(12.dp),
                                modifier = Modifier
                                    .defaultMinSize(minHeight = 44.dp)
                                    .semantics { contentDescription = "Answer incoming priority call" },
                            ) {
                                Text("Answer")
                            }
                            OutlinedButton(
                                onClick = { onDeclineIncomingInvite(inv.callId) },
                                border = BorderStroke(1.dp, HairlineBorder),
                                shape = RoundedCornerShape(12.dp),
                                modifier = Modifier
                                    .defaultMinSize(minHeight = 44.dp)
                                    .semantics { contentDescription = "Decline incoming priority call" },
                            ) {
                                Text("Decline", color = InkBlack)
                            }
                        }
                    }
                }
            } else if (incomingSnapshot.telecomState == TelecomCallState.CLAIMED_ACTIVE) {
                Surface(
                    color = EmeraldSoft,
                    shape = RoundedCornerShape(14.dp),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        Text(
                            "Claimed by ${incomingSnapshot.claimedByDevice} • Video: ${if (incomingSnapshot.videoConsentedSeparately) "Enabled" else "Off (separate consent)"}",
                            color = EmeraldGreen,
                            style = MaterialTheme.typography.labelLarge,
                        )
                        if (!incomingSnapshot.videoConsentedSeparately) {
                            OutlinedButton(
                                onClick = onEnableSeparateVideo,
                                border = BorderStroke(1.dp, EmeraldGreen),
                                shape = RoundedCornerShape(10.dp),
                                modifier = Modifier
                                    .defaultMinSize(minHeight = 40.dp)
                                    .semantics { contentDescription = "Grant separate video consent" },
                            ) {
                                Text("Enable Video", color = EmeraldGreen)
                            }
                        }
                    }
                }
            } else {
                OutlinedButton(
                    onClick = onTriggerDemoInvite,
                    border = BorderStroke(1.dp, HairlineBorder),
                    shape = RoundedCornerShape(12.dp),
                    modifier = Modifier
                        .defaultMinSize(minHeight = 44.dp)
                        .semantics { contentDescription = "Simulate priority incident call invite" },
                ) {
                    Text("Test Incoming Call Invite", color = InkBlack)
                }
            }

            if (incomingSnapshot.missedInbox.isNotEmpty()) {
                val latestMissed = incomingSnapshot.missedInbox.first()
                Surface(
                    color = AmberBg,
                    shape = RoundedCornerShape(14.dp),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        Text(latestMissed.incidentSummary, color = AmberPending, style = MaterialTheme.typography.labelLarge)
                        Text(latestMissed.verifiedFacts, color = InkBlack, style = MaterialTheme.typography.bodySmall)
                    }
                }
            }
        }

        // Fixed thumb-zone call controls so Mute and End & Stop stay reachable at 2.0x text scale.
        Surface(
            color = PureWhite,
            border = BorderStroke(1.dp, HairlineBorder),
            modifier = Modifier.fillMaxWidth(),
        ) {
            FlowRow(
                modifier = Modifier.padding(horizontal = 16.dp, vertical = 10.dp),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                if (!isActive && !isReconnecting) {
                    Button(
                        onClick = onStartCall,
                        colors = ButtonDefaults.buttonColors(containerColor = MarvelRed, contentColor = PureWhite),
                        shape = RoundedCornerShape(12.dp),
                        modifier = Modifier
                            .defaultMinSize(minHeight = 48.dp)
                            .semantics { contentDescription = "Start live voice call" },
                    ) {
                        Text("Start Voice Call")
                    }
                }
                OutlinedButton(
                    onClick = onToggleMute,
                    border = BorderStroke(1.dp, HairlineBorder),
                    shape = RoundedCornerShape(12.dp),
                    modifier = Modifier
                        .defaultMinSize(minHeight = 48.dp)
                        .semantics { contentDescription = "Toggle call microphone" },
                ) {
                    Text(if (audioSnapshot.muted) "Mic: Muted" else "Mic: Live", color = InkBlack)
                }
                Button(
                    onClick = onEmergencyStop,
                    colors = ButtonDefaults.buttonColors(containerColor = MarvelRed, contentColor = PureWhite),
                    shape = RoundedCornerShape(12.dp),
                    modifier = Modifier
                        .defaultMinSize(minHeight = 48.dp)
                        .semantics { contentDescription = "Emergency Stop and Hang Up" },
                ) {
                    Text("End & Stop")
                }
            }
        }
    }
}

@Composable
fun MemoryStatRow(label: String, value: String) {
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(label, color = InkMuted, style = MaterialTheme.typography.bodyMedium)
        Text(value, color = InkBlack, style = MaterialTheme.typography.labelLarge)
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun SettingsScreen(
    coordinatorUrl: String = "",
    offlineMode: Boolean,
    liveServerMode: Boolean = true,
    modelRoles: List<RemoteModelRole> = emptyList(),
    notificationStatus: String = "",
    onToggleOffline: (Boolean) -> Unit,
    onToggleLiveServer: (Boolean) -> Unit = {},
    onRefreshModels: () -> Unit = {},
    onTestNotification: () -> Unit = {},
    onEmergencyPause: () -> Unit,
    onSignOut: () -> Unit = {},
) {
    Column(
        modifier = Modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState())
            .padding(horizontal = 16.dp, vertical = 12.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Text("Settings", color = InkBlack, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold)

        Surface(
            color = PureWhite,
            shape = RoundedCornerShape(16.dp),
            border = BorderStroke(1.dp, HairlineBorder),
            modifier = Modifier.fillMaxWidth(),
        ) {
            Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                if (coordinatorUrl.isNotBlank()) {
                    MemoryStatRow("Coordinator", coordinatorUrl)
                }

                SettingsSwitchRow(
                    title = "Live AI Server",
                    subtitle = "Route replies via fridayd",
                    checked = liveServerMode,
                    onCheckedChange = onToggleLiveServer,
                )

                SettingsSwitchRow(
                    title = "Offline Mode",
                    subtitle = "Queue drafts locally until online",
                    checked = offlineMode,
                    onCheckedChange = onToggleOffline,
                )

                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    OutlinedButton(
                        onClick = onRefreshModels,
                        border = BorderStroke(1.dp, MarvelRed),
                        shape = RoundedCornerShape(12.dp),
                        modifier = Modifier.defaultMinSize(minHeight = 44.dp),
                    ) {
                        Text("Sync AI Status", color = MarvelRed)
                    }
                    OutlinedButton(
                        onClick = onTestNotification,
                        border = BorderStroke(1.dp, HairlineBorder),
                        shape = RoundedCornerShape(12.dp),
                        modifier = Modifier.defaultMinSize(minHeight = 44.dp),
                    ) {
                        Text("Test Notification", color = InkBlack)
                    }
                }
                if (notificationStatus.isNotBlank()) {
                    Text(notificationStatus, color = EmeraldGreen, style = MaterialTheme.typography.labelMedium)
                }
            }
        }

        if (modelRoles.isNotEmpty()) {
            Surface(
                color = PureWhite,
                shape = RoundedCornerShape(16.dp),
                border = BorderStroke(1.dp, HairlineBorder),
                modifier = Modifier.fillMaxWidth(),
            ) {
                Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text("AI Models", color = InkBlack, style = MaterialTheme.typography.titleSmall)
                    modelRoles.forEach { role ->
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text("${role.role.uppercase()} • ${role.model}", color = InkBlack, style = MaterialTheme.typography.bodyMedium)
                            Surface(
                                color = if (role.circuitOpen) AmberBg else EmeraldSoft,
                                shape = RoundedCornerShape(999.dp),
                            ) {
                                Text(
                                    text = if (role.circuitOpen) "Cooldown" else "Ready",
                                    color = if (role.circuitOpen) AmberPending else EmeraldGreen,
                                    style = MaterialTheme.typography.labelMedium,
                                    modifier = Modifier.padding(horizontal = 8.dp, vertical = 2.dp),
                                )
                            }
                        }
                    }
                }
            }
        }

        FlowRow(
            horizontalArrangement = Arrangement.spacedBy(10.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Button(
                onClick = onEmergencyPause,
                colors = ButtonDefaults.buttonColors(containerColor = MarvelDarkRed, contentColor = PureWhite),
                shape = RoundedCornerShape(12.dp),
                modifier = Modifier.defaultMinSize(minHeight = 48.dp),
            ) {
                Text("Pause Automations")
            }
            OutlinedButton(
                onClick = onSignOut,
                border = BorderStroke(1.dp, HairlineBorder),
                shape = RoundedCornerShape(12.dp),
                modifier = Modifier.defaultMinSize(minHeight = 48.dp),
            ) {
                Text("Sign Out", color = InkBlack)
            }
        }
    }
}

@Composable
private fun SettingsSwitchRow(
    title: String,
    subtitle: String,
    checked: Boolean,
    onCheckedChange: (Boolean) -> Unit,
) {
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f)) {
            Text(title, color = InkBlack, style = MaterialTheme.typography.titleSmall)
            Text(subtitle, color = InkMuted, style = MaterialTheme.typography.bodyMedium)
        }
        Switch(
            checked = checked,
            onCheckedChange = onCheckedChange,
            colors = SwitchDefaults.colors(checkedTrackColor = MarvelRed),
        )
    }
}
