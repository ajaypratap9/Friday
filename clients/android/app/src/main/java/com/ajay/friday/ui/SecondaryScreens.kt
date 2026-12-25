package com.ajay.friday.ui

import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.VolumeUp
import androidx.compose.material.icons.rounded.CallEnd
import androidx.compose.material.icons.rounded.Cameraswitch
import androidx.compose.material.icons.rounded.Mic
import androidx.compose.material.icons.rounded.MicOff
import androidx.compose.material.icons.rounded.PhoneInTalk
import androidx.compose.material.icons.rounded.Videocam
import androidx.compose.material.icons.rounded.VideocamOff
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.draw.scale
import androidx.compose.ui.zIndex
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.ajay.friday.R
import com.ajay.friday.call.CallAudioSnapshot
import com.ajay.friday.call.CallLifecycleState
import com.ajay.friday.call.CameraFeedMode
import com.ajay.friday.call.CameraSelectionState
import com.ajay.friday.call.IncomingCallSnapshot
import com.ajay.friday.call.LiveCameraPreview
import com.ajay.friday.call.TelecomCallState
import com.ajay.friday.data.UserScopes
import com.ajay.friday.sync.RemoteModelRole
import com.ajay.friday.sync.RemoteUserScopeEntry
import com.ajay.friday.theme.AmberBg
import com.ajay.friday.theme.AmberPending
import com.ajay.friday.theme.CanvasOffWhite
import com.ajay.friday.theme.EmeraldGreen
import com.ajay.friday.theme.EmeraldSoft
import com.ajay.friday.theme.HairlineBorder
import com.ajay.friday.theme.InkBlack
import com.ajay.friday.theme.InkMuted
import com.ajay.friday.theme.MarvelDarkRed
import com.ajay.friday.theme.MarvelRed
import com.ajay.friday.theme.MarvelSoftRed
import com.ajay.friday.theme.PureWhite
import kotlinx.coroutines.delay

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun CallScreen(
    criticalIncidentText: String,
    audioSnapshot: CallAudioSnapshot = CallAudioSnapshot(),
    cameraSelection: CameraSelectionState = CameraSelectionState(),
    duplexConnected: Boolean = false,
    duplexModel: String = "",
    audioLevel: Float = 0f,
    speakerOn: Boolean = false,
    liveUserTranscript: String = "",
    liveAiTranscript: String = "",
    onToggleSpeaker: () -> Unit = {},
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
    onSampledVideoFrame: (ByteArray) -> Unit = {},
    onEmergencyStop: () -> Unit,
) {
    var turnDraft by remember { mutableStateOf("") }
    var elapsedSec by remember { mutableLongStateOf(0L) }
    var showCallTools by remember { mutableStateOf(false) }
    val isActive = audioSnapshot.lifecycle == CallLifecycleState.ACTIVE
    val isReconnecting = audioSnapshot.lifecycle == CallLifecycleState.RECONNECTING
    val hasVideoPreview = cameraSelection.activeMode != CameraFeedMode.OFF

    LaunchedEffect(isActive, audioSnapshot.sessionId) {
        if (!isActive) {
            elapsedSec = 0L
        } else {
            while (true) {
                delay(1000L)
                elapsedSec++
            }
        }
    }

    val pulseAlpha by rememberInfiniteTransition(label = "callPulse").animateFloat(
        initialValue = 0.45f,
        targetValue = 0.95f,
        animationSpec = infiniteRepeatable(tween(900), RepeatMode.Reverse),
        label = "pulseAlpha",
    )
    val orbScale = if (isActive) 1f + (audioLevel.coerceIn(0f, 1f) * 0.16f) else 1f
    val mins = elapsedSec / 60L
    val secs = elapsedSec % 60L
    val timerLabel = "%02d:%02d".format(mins, secs)

    val pillLabel = when (audioSnapshot.lifecycle) {
        CallLifecycleState.ACTIVE -> if (duplexConnected) "Live HD • $timerLabel" else "Live • Gen ${audioSnapshot.turnGeneration}"
        CallLifecycleState.INTERRUPTING -> "Interrupting"
        CallLifecycleState.RECONNECTING -> "Reconnecting"
        CallLifecycleState.CLOSED -> "Ended (Closed)"
        CallLifecycleState.CONNECTING -> "Connecting"
        CallLifecycleState.DISCONNECTED -> "Ready (Muted Default)"
    }

    if (hasVideoPreview) {
        // Full-screen WhatsApp/FaceTime-like Video Call layout
        Box(
            modifier = Modifier
                .fillMaxSize()
                .background(CanvasOffWhite)
                .navigationBarsPadding(),
        ) {
            LiveCameraPreview(
                mode = cameraSelection.activeMode,
                modifier = Modifier.fillMaxSize(),
                onSampledFrame = onSampledVideoFrame,
            )

            // Top bar: call status + corner FRIDAY mini avatar PiP
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .align(Alignment.TopCenter)
                    .padding(horizontal = 16.dp, vertical = 14.dp),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.Top,
            ) {
                Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    Surface(
                        color = PureWhite.copy(alpha = 0.92f),
                        shape = RoundedCornerShape(999.dp),
                        border = BorderStroke(1.dp, HairlineBorder),
                    ) {
                        Text(
                            text = pillLabel,
                            color = InkBlack,
                            style = MaterialTheme.typography.labelLarge,
                            modifier = Modifier.padding(horizontal = 12.dp, vertical = 5.dp),
                        )
                    }
                    Surface(
                        color = if (audioSnapshot.muted) MarvelSoftRed.copy(alpha = 0.92f) else EmeraldSoft.copy(alpha = 0.92f),
                        shape = RoundedCornerShape(999.dp),
                    ) {
                        Text(
                            text = if (audioSnapshot.muted) "Mic: Muted" else "Mic: Live",
                            color = if (audioSnapshot.muted) MarvelDarkRed else EmeraldGreen,
                            style = MaterialTheme.typography.labelMedium,
                            modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp),
                        )
                    }
                }

                // Floating corner FRIDAY PiP tile
                Surface(
                    color = PureWhite.copy(alpha = 0.95f),
                    shape = RoundedCornerShape(18.dp),
                    border = BorderStroke(2.dp, MarvelRed),
                ) {
                    Column(
                        modifier = Modifier.padding(8.dp),
                        horizontalAlignment = Alignment.CenterHorizontally,
                    ) {
                        LoopingVideoAvatar(rawResId = R.raw.friday_live, size = 76.dp, contentDescriptionText = "FRIDAY Voice Avatar")
                        Spacer(Modifier.height(4.dp))
                        Text("FRIDAY", color = InkBlack, style = MaterialTheme.typography.labelMedium, fontWeight = FontWeight.Bold)
                    }
                }
            }

            // Live captions overlay above bottom dock
            val spokenReply = liveAiTranscript.ifBlank { audioSnapshot.lastReplyText }
            if (liveUserTranscript.isNotBlank() || spokenReply.isNotBlank()) {
                Surface(
                    color = PureWhite.copy(alpha = 0.94f),
                    shape = RoundedCornerShape(16.dp),
                    border = BorderStroke(1.dp, HairlineBorder),
                    modifier = Modifier
                        .align(Alignment.BottomCenter)
                        .fillMaxWidth()
                        .padding(start = 16.dp, end = 16.dp, bottom = 104.dp),
                ) {
                    Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        if (liveUserTranscript.isNotBlank()) {
                            Text("You: $liveUserTranscript", color = InkMuted, style = MaterialTheme.typography.bodySmall)
                        }
                        if (spokenReply.isNotBlank()) {
                            Text("FRIDAY: $spokenReply", color = InkBlack, style = MaterialTheme.typography.bodyMedium, fontWeight = FontWeight.Medium)
                        }
                    }
                }
            }

            // Bottom light call dock
            Surface(
                color = PureWhite.copy(alpha = 0.96f),
                shape = RoundedCornerShape(topStart = 24.dp, topEnd = 24.dp),
                border = BorderStroke(1.dp, HairlineBorder),
                modifier = Modifier
                    .align(Alignment.BottomCenter)
                    .fillMaxWidth(),
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 14.dp, vertical = 14.dp),
                    horizontalArrangement = Arrangement.SpaceEvenly,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Surface(
                        color = if (audioSnapshot.muted) MarvelSoftRed else CanvasOffWhite,
                        shape = CircleShape,
                        border = BorderStroke(1.dp, HairlineBorder),
                        modifier = Modifier.size(50.dp),
                    ) {
                        IconButton(
                            onClick = onToggleMute,
                            modifier = Modifier.semantics { contentDescription = "Toggle call microphone" },
                        ) {
                            Icon(
                                imageVector = if (audioSnapshot.muted) Icons.Rounded.MicOff else Icons.Rounded.Mic,
                                contentDescription = if (audioSnapshot.muted) "Mic: Muted" else "Mic: Live",
                                tint = if (audioSnapshot.muted) MarvelDarkRed else InkBlack,
                            )
                        }
                    }
                    Surface(
                        color = if (speakerOn) EmeraldSoft else CanvasOffWhite,
                        shape = CircleShape,
                        border = BorderStroke(1.dp, HairlineBorder),
                        modifier = Modifier.size(50.dp),
                    ) {
                        IconButton(
                            onClick = onToggleSpeaker,
                            modifier = Modifier.semantics { contentDescription = "Toggle call speakerphone" },
                        ) {
                            Icon(
                                imageVector = Icons.AutoMirrored.Rounded.VolumeUp,
                                contentDescription = "Speaker",
                                tint = if (speakerOn) EmeraldGreen else InkBlack,
                            )
                        }
                    }
                    Surface(
                        color = CanvasOffWhite,
                        shape = CircleShape,
                        border = BorderStroke(1.dp, HairlineBorder),
                        modifier = Modifier.size(50.dp),
                    ) {
                        IconButton(
                            onClick = onFlipCamera,
                            modifier = Modifier.semantics { contentDescription = "Flip Camera" },
                        ) {
                            Icon(
                                imageVector = Icons.Rounded.Cameraswitch,
                                contentDescription = "Flip Cam",
                                tint = InkBlack,
                            )
                        }
                    }
                    Surface(
                        color = MarvelSoftRed,
                        shape = CircleShape,
                        modifier = Modifier.size(50.dp),
                    ) {
                        IconButton(
                            onClick = { onSelectCamera(CameraFeedMode.OFF) },
                            modifier = Modifier.semantics { contentDescription = "Toggle call camera" },
                        ) {
                            Icon(
                                imageVector = Icons.Rounded.Videocam,
                                contentDescription = "Camera",
                                tint = MarvelDarkRed,
                            )
                        }
                    }
                    Surface(
                        color = MarvelRed,
                        shape = CircleShape,
                        modifier = Modifier.size(54.dp),
                    ) {
                        IconButton(
                            onClick = onEmergencyStop,
                            modifier = Modifier.semantics { contentDescription = "Emergency Stop and Hang Up" },
                        ) {
                            Icon(
                                imageVector = Icons.Rounded.CallEnd,
                                contentDescription = "End & Stop",
                                tint = PureWhite,
                                modifier = Modifier.size(25.dp),
                            )
                        }
                    }
                }
            }
        }
        return
    }

    // Peak-clean Light Marvel Voice Call screen
    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(CanvasOffWhite)
            .navigationBarsPadding(),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(top = 14.dp, start = 18.dp, end = 18.dp),
            horizontalArrangement = Arrangement.Center,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Row(
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Surface(
                    color = if (isActive) EmeraldSoft else MarvelSoftRed,
                    shape = RoundedCornerShape(999.dp),
                    border = BorderStroke(1.dp, if (isActive) EmeraldGreen.copy(alpha = 0.35f) else MarvelRed.copy(alpha = 0.3f)),
                ) {
                    Text(
                        text = pillLabel,
                        color = if (isActive) EmeraldGreen else MarvelDarkRed,
                        style = MaterialTheme.typography.labelLarge,
                        modifier = Modifier.padding(horizontal = 12.dp, vertical = 5.dp),
                    )
                }
                Surface(
                    color = if (audioSnapshot.muted) MarvelSoftRed else EmeraldSoft,
                    shape = RoundedCornerShape(999.dp),
                ) {
                    Text(
                        text = if (audioSnapshot.muted) "Mic: Muted" else "Mic: Live",
                        color = if (audioSnapshot.muted) MarvelDarkRed else EmeraldGreen,
                        style = MaterialTheme.typography.labelMedium,
                        modifier = Modifier.padding(horizontal = 10.dp, vertical = 5.dp),
                    )
                }
            }
        }

        Column(
            modifier = Modifier
                .weight(1f)
                .fillMaxWidth()
                .clipToBounds()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 18.dp, vertical = 8.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Box(contentAlignment = Alignment.Center) {
                Box(
                    modifier = Modifier
                        .size(96.dp)
                        .scale(orbScale)
                        .alpha(if (isActive) pulseAlpha * 0.28f else 0.10f)
                        .clip(CircleShape)
                        .background(MarvelRed),
                )
                LoopingVideoAvatar(
                    rawResId = R.raw.friday_live,
                    size = 76.dp,
                    contentDescriptionText = "FRIDAY Voice Avatar",
                )
            }

            Text(
                text = "FRIDAY Live Call",
                color = InkBlack,
                style = MaterialTheme.typography.titleLarge,
                fontWeight = FontWeight.Bold,
            )
            Text(
                text = if (isActive) {
                    duplexModel.ifBlank { audioSnapshot.statusBanner }
                } else {
                    audioSnapshot.statusBanner
                },
                color = InkMuted,
                style = MaterialTheme.typography.bodySmall,
            )

            if (criticalIncidentText.isNotBlank()) {
                Surface(
                    color = MarvelSoftRed,
                    shape = RoundedCornerShape(16.dp),
                    border = BorderStroke(1.dp, MarvelRed.copy(alpha = 0.45f)),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        Text("[CRITICAL INCIDENT CARD]", color = MarvelDarkRed, style = MaterialTheme.typography.labelMedium)
                        Text(criticalIncidentText, color = InkBlack, style = MaterialTheme.typography.bodyMedium)
                    }
                }
            }

            if (liveUserTranscript.isNotBlank() || liveAiTranscript.isNotBlank() || audioSnapshot.lastReplyText.isNotBlank() || audioSnapshot.pendingActionTarget.isNotBlank()) {
                Surface(
                    color = PureWhite,
                    shape = RoundedCornerShape(18.dp),
                    border = BorderStroke(1.dp, HairlineBorder),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        if (audioSnapshot.pendingActionTarget.isNotBlank()) {
                            Text(
                                text = "Target: ${audioSnapshot.pendingActionTarget} • Gen ${audioSnapshot.turnGeneration}",
                                color = MarvelDarkRed,
                                style = MaterialTheme.typography.labelMedium,
                            )
                        }
                        if (liveUserTranscript.isNotBlank()) {
                            Text("You: $liveUserTranscript", color = InkMuted, style = MaterialTheme.typography.bodySmall)
                        }
                        val spokenReply = liveAiTranscript.ifBlank { audioSnapshot.lastReplyText }
                        if (spokenReply.isNotBlank()) {
                            Text("FRIDAY: $spokenReply", color = InkBlack, style = MaterialTheme.typography.bodyMedium)
                        }
                    }
                }
            }

            Text(cameraSelection.statusLabel, color = InkMuted, style = MaterialTheme.typography.labelMedium)

            FlowRow(
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                OutlinedButton(
                    onClick = { onSelectCamera(CameraFeedMode.DUAL_COMPOSITE) },
                    border = BorderStroke(1.dp, HairlineBorder),
                    shape = RoundedCornerShape(12.dp),
                    modifier = Modifier
                        .defaultMinSize(minHeight = 38.dp)
                        .semantics { contentDescription = "Request Dual Camera" },
                ) {
                    Text("Dual Cam", color = InkBlack, style = MaterialTheme.typography.labelMedium)
                }
                if (cameraSelection.flipControlOffered) {
                    OutlinedButton(
                        onClick = onFlipCamera,
                        border = BorderStroke(1.dp, HairlineBorder),
                        shape = RoundedCornerShape(12.dp),
                        modifier = Modifier
                            .defaultMinSize(minHeight = 38.dp)
                            .semantics { contentDescription = "Flip Camera" },
                    ) {
                        Text("Flip Cam", color = InkBlack, style = MaterialTheme.typography.labelMedium)
                    }
                }
                if (audioSnapshot.offerTextFallback) {
                    OutlinedButton(
                        onClick = onOpenTextChat,
                        border = BorderStroke(1.dp, MarvelRed),
                        shape = RoundedCornerShape(12.dp),
                        modifier = Modifier
                            .defaultMinSize(minHeight = 38.dp)
                            .semantics { contentDescription = "Continue in text chat" },
                    ) {
                        Text("Continue in Text Chat", color = MarvelDarkRed, style = MaterialTheme.typography.labelMedium)
                    }
                }
                if (incomingSnapshot.telecomState != TelecomCallState.OFFERED_RINGING &&
                    incomingSnapshot.telecomState != TelecomCallState.CLAIMED_ACTIVE
                ) {
                    OutlinedButton(
                        onClick = onTriggerDemoInvite,
                        border = BorderStroke(1.dp, HairlineBorder),
                        shape = RoundedCornerShape(12.dp),
                        modifier = Modifier
                            .defaultMinSize(minHeight = 38.dp)
                            .semantics { contentDescription = "Simulate priority incident call invite" },
                    ) {
                        Text("Test Incoming Call Invite", color = InkMuted, style = MaterialTheme.typography.labelMedium)
                    }
                }
                if (isActive) {
                    OutlinedButton(
                        onClick = { showCallTools = !showCallTools },
                        border = BorderStroke(1.dp, HairlineBorder),
                        shape = RoundedCornerShape(12.dp),
                        modifier = Modifier.defaultMinSize(minHeight = 38.dp),
                    ) {
                        Text(if (showCallTools) "Hide Keyboard" else "Type Turn", color = InkMuted, style = MaterialTheme.typography.labelMedium)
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
                            placeholder = { Text("Speak live or type a voice turn", color = InkMuted) },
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
                                    .defaultMinSize(minHeight = 40.dp)
                                    .semantics { contentDescription = "Send voice turn" },
                            ) {
                                Text("Speak Turn")
                            }
                            OutlinedButton(
                                onClick = { onInterruptAndPivot("BeUnwrapd") },
                                border = BorderStroke(1.dp, MarvelRed.copy(alpha = 0.55f)),
                                shape = RoundedCornerShape(12.dp),
                                modifier = Modifier
                                    .defaultMinSize(minHeight = 40.dp)
                                    .semantics { contentDescription = "Interrupt playback and pivot target" },
                            ) {
                                Text("Interrupt & Pivot", color = MarvelDarkRed)
                            }
                        }
                    }
                }
            }

            if (incomingSnapshot.telecomState == TelecomCallState.OFFERED_RINGING && incomingSnapshot.activeInvite != null) {
                val inv = incomingSnapshot.activeInvite
                Surface(
                    color = PureWhite,
                    shape = RoundedCornerShape(18.dp),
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
                Surface(color = EmeraldSoft, shape = RoundedCornerShape(14.dp), modifier = Modifier.fillMaxWidth()) {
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
            }

            if (incomingSnapshot.missedInbox.isNotEmpty()) {
                val latestMissed = incomingSnapshot.missedInbox.first()
                Surface(color = AmberBg, shape = RoundedCornerShape(14.dp), modifier = Modifier.fillMaxWidth()) {
                    Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        Text(latestMissed.incidentSummary, color = AmberPending, style = MaterialTheme.typography.labelLarge)
                        Text(latestMissed.verifiedFacts, color = InkBlack, style = MaterialTheme.typography.bodySmall)
                    }
                }
            }
        }

        // Peak-clean Light Marvel phone call bar
        Surface(
            color = PureWhite,
            border = BorderStroke(1.dp, HairlineBorder),
            modifier = Modifier.fillMaxWidth(),
        ) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 18.dp, vertical = 14.dp),
                horizontalArrangement = Arrangement.SpaceEvenly,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                if (!isActive && !isReconnecting) {
                    Button(
                        onClick = onStartCall,
                        colors = ButtonDefaults.buttonColors(containerColor = EmeraldGreen, contentColor = PureWhite),
                        shape = RoundedCornerShape(999.dp),
                        modifier = Modifier
                            .defaultMinSize(minHeight = 54.dp)
                            .semantics { contentDescription = "Start live voice call" },
                    ) {
                        Icon(Icons.Rounded.PhoneInTalk, contentDescription = null, modifier = Modifier.size(20.dp))
                        Spacer(Modifier.size(6.dp))
                        Text("Call FRIDAY", fontSize = 15.sp, fontWeight = FontWeight.Bold)
                    }
                } else {
                    Surface(
                        color = if (audioSnapshot.muted) MarvelSoftRed else CanvasOffWhite,
                        shape = CircleShape,
                        border = BorderStroke(1.dp, HairlineBorder),
                        modifier = Modifier.size(54.dp),
                    ) {
                        IconButton(
                            onClick = onToggleMute,
                            modifier = Modifier.semantics { contentDescription = "Toggle call microphone" },
                        ) {
                            Icon(
                                imageVector = if (audioSnapshot.muted) Icons.Rounded.MicOff else Icons.Rounded.Mic,
                                contentDescription = if (audioSnapshot.muted) "Mic: Muted" else "Mic: Live",
                                tint = if (audioSnapshot.muted) MarvelDarkRed else InkBlack,
                            )
                        }
                    }

                    Surface(
                        color = if (speakerOn) EmeraldSoft else CanvasOffWhite,
                        shape = CircleShape,
                        border = BorderStroke(1.dp, HairlineBorder),
                        modifier = Modifier.size(54.dp),
                    ) {
                        IconButton(
                            onClick = onToggleSpeaker,
                            modifier = Modifier.semantics { contentDescription = "Toggle call speakerphone" },
                        ) {
                            Icon(
                                imageVector = Icons.AutoMirrored.Rounded.VolumeUp,
                                contentDescription = "Speaker",
                                tint = if (speakerOn) EmeraldGreen else InkBlack,
                            )
                        }
                    }

                    Surface(
                        color = if (cameraSelection.activeMode != CameraFeedMode.OFF) MarvelSoftRed else CanvasOffWhite,
                        shape = CircleShape,
                        border = BorderStroke(1.dp, HairlineBorder),
                        modifier = Modifier.size(54.dp),
                    ) {
                        IconButton(
                            onClick = {
                                onSelectCamera(if (cameraSelection.activeMode == CameraFeedMode.OFF) CameraFeedMode.FRONT else CameraFeedMode.OFF)
                            },
                            modifier = Modifier.semantics { contentDescription = "Toggle call camera" },
                        ) {
                            Icon(
                                imageVector = if (cameraSelection.activeMode == CameraFeedMode.OFF) Icons.Rounded.VideocamOff else Icons.Rounded.Videocam,
                                contentDescription = "Camera",
                                tint = if (cameraSelection.activeMode == CameraFeedMode.OFF) InkBlack else MarvelDarkRed,
                            )
                        }
                    }
                }

                Surface(
                    color = MarvelRed,
                    shape = CircleShape,
                    modifier = Modifier.size(58.dp),
                ) {
                    IconButton(
                        onClick = onEmergencyStop,
                        modifier = Modifier.semantics { contentDescription = "Emergency Stop and Hang Up" },
                    ) {
                        Icon(
                            imageVector = Icons.Rounded.CallEnd,
                            contentDescription = "End & Stop",
                            tint = PureWhite,
                            modifier = Modifier.size(26.dp),
                        )
                    }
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
    isAdmin: Boolean = false,
    userScopesList: List<RemoteUserScopeEntry> = emptyList(),
    notificationStatus: String = "",
    onToggleOffline: (Boolean) -> Unit,
    onToggleLiveServer: (Boolean) -> Unit = {},
    onRefreshModels: () -> Unit = {},
    onUpdateUserScopes: (String, UserScopes) -> Unit = { _, _ -> },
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

        if (isAdmin && userScopesList.isNotEmpty()) {
            Surface(
                color = PureWhite,
                shape = RoundedCornerShape(16.dp),
                border = BorderStroke(1.dp, HairlineBorder),
                modifier = Modifier.fillMaxWidth(),
            ) {
                Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    Text("User Permissions (Need-Based Scopes)", color = InkBlack, style = MaterialTheme.typography.titleSmall)
                    userScopesList.forEach { entry ->
                        val sc = entry.scopes
                        Surface(
                            color = CanvasOffWhite,
                            shape = RoundedCornerShape(12.dp),
                            border = BorderStroke(1.dp, HairlineBorder),
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.SpaceBetween,
                                    verticalAlignment = Alignment.CenterVertically,
                                ) {
                                    Text("${entry.displayName} (@${entry.username})", color = InkBlack, style = MaterialTheme.typography.labelLarge)
                                    Text(entry.role.uppercase(), color = MarvelDarkRed, style = MaterialTheme.typography.labelMedium)
                                }
                                FlowRow(
                                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                                    verticalArrangement = Arrangement.spacedBy(6.dp),
                                ) {
                                    ScopeChip("Chat", sc.canChat) {
                                        onUpdateUserScopes(entry.username, sc.copy(canChat = !sc.canChat))
                                    }
                                    ScopeChip("Call", sc.canCall) {
                                        onUpdateUserScopes(entry.username, sc.copy(canCall = !sc.canCall))
                                    }
                                    ScopeChip("Browser", sc.canBrowserTask) {
                                        onUpdateUserScopes(entry.username, sc.copy(canBrowserTask = !sc.canBrowserTask))
                                    }
                                    ScopeChip("PC Vision", sc.canDesktopControl) {
                                        onUpdateUserScopes(entry.username, sc.copy(canDesktopControl = !sc.canDesktopControl))
                                    }
                                    ScopeChip("Memory", sc.canMemory) {
                                        onUpdateUserScopes(entry.username, sc.copy(canMemory = !sc.canMemory))
                                    }
                                    ScopeChip("Devices", sc.canDevices) {
                                        onUpdateUserScopes(entry.username, sc.copy(canDevices = !sc.canDevices))
                                    }
                                    ScopeChip("Takeover", sc.canTakeover) {
                                        onUpdateUserScopes(entry.username, sc.copy(canTakeover = !sc.canTakeover))
                                    }
                                    ScopeChip("Proactive", sc.canProactiveNotify) {
                                        onUpdateUserScopes(entry.username, sc.copy(canProactiveNotify = !sc.canProactiveNotify))
                                    }
                                }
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

@Composable
private fun ScopeChip(
    label: String,
    enabled: Boolean,
    onClick: () -> Unit,
) {
    Surface(
        onClick = onClick,
        color = if (enabled) EmeraldSoft else PureWhite,
        shape = RoundedCornerShape(999.dp),
        border = BorderStroke(1.dp, if (enabled) EmeraldGreen else HairlineBorder),
    ) {
        Text(
            text = if (enabled) "✓ $label" else label,
            color = if (enabled) EmeraldGreen else InkMuted,
            style = MaterialTheme.typography.labelMedium,
            modifier = Modifier.padding(horizontal = 10.dp, vertical = 5.dp),
        )
    }
}
