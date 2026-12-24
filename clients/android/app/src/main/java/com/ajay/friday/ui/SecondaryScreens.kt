package com.ajay.friday.ui

import androidx.compose.animation.animateContentSize
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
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
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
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
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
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
    onEmergencyStop: () -> Unit,
) {
    var muted by remember { mutableStateOf(true) }
    var cameraOn by remember { mutableStateOf(false) }

    val pulseTransition = rememberInfiniteTransition(label = "callPulse")
    val pulseAlpha by pulseTransition.animateFloat(
        initialValue = 0.45f,
        targetValue = 1.0f,
        animationSpec = infiniteRepeatable(tween(900), RepeatMode.Reverse),
        label = "pulseAlpha",
    )

    Column(
        modifier = Modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState())
            .padding(horizontal = 14.dp, vertical = 10.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Box(
                modifier = Modifier
                    .size(12.dp)
                    .alpha(pulseAlpha)
                    .clip(CircleShape)
                    .background(MarvelRed),
            )
            Spacer(Modifier.width(8.dp))
            Text(
                text = "[CALL] FRIDAY Voice & Incident Channel",
                color = InkBlack,
                style = MaterialTheme.typography.titleMedium,
            )
        }

        Card(
            colors = CardDefaults.cardColors(containerColor = PureWhite),
            border = BorderStroke(1.5.dp, MarvelRed.copy(alpha = 0.4f)),
            elevation = CardDefaults.cardElevation(defaultElevation = 1.dp),
            modifier = Modifier
                .fillMaxWidth()
                .animateContentSize(spring(stiffness = Spring.StiffnessMediumLow)),
        ) {
            Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Surface(color = MarvelSoftRed, shape = RoundedCornerShape(999.dp)) {
                    Text(
                        "[CRITICAL INCIDENT CARD]",
                        color = MarvelDarkRed,
                        style = MaterialTheme.typography.labelMedium,
                        modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp),
                    )
                }
                Text(criticalIncidentText, color = InkBlack, style = MaterialTheme.typography.bodyLarge)
                Text(
                    "Live audio/video streams activate in Phase 10/11 only on explicit pickup.",
                    color = InkMuted,
                    style = MaterialTheme.typography.bodyMedium,
                )
            }
        }

        FlowRow(
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            OutlinedButton(
                onClick = { muted = !muted },
                border = BorderStroke(1.dp, HairlineBorder),
                modifier = Modifier.defaultMinSize(minHeight = 48.dp),
            ) {
                Text(if (muted) "Mic: Muted" else "Mic: Unmuted", color = InkBlack)
            }
            OutlinedButton(
                onClick = { cameraOn = !cameraOn },
                border = BorderStroke(1.dp, HairlineBorder),
                modifier = Modifier.defaultMinSize(minHeight = 48.dp),
            ) {
                Text(if (cameraOn) "Camera: ON" else "Camera: OFF", color = InkBlack)
            }
            Button(
                onClick = onEmergencyStop,
                colors = ButtonDefaults.buttonColors(containerColor = MarvelRed, contentColor = PureWhite),
                modifier = Modifier
                    .defaultMinSize(minHeight = 48.dp)
                    .semantics { contentDescription = "Emergency Stop and Hang Up" },
            ) {
                Text("[STOP] Hang Up & Cancel")
            }
        }
    }
}

@Composable
fun MemoryScreen() {
    Column(
        modifier = Modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState())
            .padding(horizontal = 14.dp, vertical = 10.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Text("Memory & Verified Facts", color = InkBlack, style = MaterialTheme.typography.titleMedium)
        Card(
            colors = CardDefaults.cardColors(containerColor = PureWhite),
            border = BorderStroke(1.dp, HairlineBorder),
            elevation = CardDefaults.cardElevation(defaultElevation = 1.dp),
            modifier = Modifier.fillMaxWidth(),
        ) {
            Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text("Default Owner Name: Ajay (Verified preference)", color = MarvelDarkRed, style = MaterialTheme.typography.titleSmall)
                Text("Zone: Asia/Kolkata • Tombstone-synced Forget Everywhere arrives in Phase 8.", color = InkMuted, style = MaterialTheme.typography.bodyMedium)
                OutlinedButton(
                    onClick = {},
                    border = BorderStroke(1.dp, MarvelRed),
                    modifier = Modifier.defaultMinSize(minHeight = 48.dp),
                ) {
                    Text("Private Session (No Durable Memory)", color = MarvelRed)
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun SettingsScreen(
    offlineMode: Boolean,
    liveServerMode: Boolean = false,
    modelRoles: List<RemoteModelRole> = emptyList(),
    notificationStatus: String = "",
    onToggleOffline: (Boolean) -> Unit,
    onToggleLiveServer: (Boolean) -> Unit = {},
    onRefreshModels: () -> Unit = {},
    onTestNotification: () -> Unit = {},
    onEmergencyPause: () -> Unit,
) {
    Column(
        modifier = Modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState())
            .padding(horizontal = 14.dp, vertical = 10.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Text("Settings, AI Sync & Privacy", color = InkBlack, style = MaterialTheme.typography.titleMedium)

        Card(
            colors = CardDefaults.cardColors(containerColor = PureWhite),
            border = BorderStroke(1.dp, HairlineBorder),
            elevation = CardDefaults.cardElevation(defaultElevation = 1.dp),
            modifier = Modifier
                .fillMaxWidth()
                .animateContentSize(spring(stiffness = Spring.StiffnessMediumLow)),
        ) {
            Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Text("Language: Hinglish (default) • Lock-screen preview: HIDDEN", color = InkMuted, style = MaterialTheme.typography.bodyMedium)
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Column(Modifier.weight(1f)) {
                        Text("Live Coordinator (ADB 127.0.0.1:18080)", color = InkBlack, style = MaterialTheme.typography.titleSmall)
                        Text("Connects to fridayd; API keys stay strictly on server.", color = InkMuted, style = MaterialTheme.typography.bodyMedium)
                    }
                    Switch(
                        checked = liveServerMode,
                        onCheckedChange = onToggleLiveServer,
                        colors = SwitchDefaults.colors(checkedTrackColor = MarvelRed),
                    )
                }

                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Column(Modifier.weight(1f)) {
                        Text("Simulate Offline / Airplane Mode", color = InkBlack, style = MaterialTheme.typography.titleSmall)
                        Text("Persists drafts in Room Outbox for reconnect sync.", color = InkMuted, style = MaterialTheme.typography.bodyMedium)
                    }
                    Switch(
                        checked = offlineMode,
                        onCheckedChange = onToggleOffline,
                        colors = SwitchDefaults.colors(checkedTrackColor = MarvelRed),
                    )
                }

                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    OutlinedButton(
                        onClick = onRefreshModels,
                        border = BorderStroke(1.dp, MarvelRed),
                        modifier = Modifier.defaultMinSize(minHeight = 48.dp),
                    ) {
                        Text("Sync AI Role Status", color = MarvelRed)
                    }
                    OutlinedButton(
                        onClick = onTestNotification,
                        border = BorderStroke(1.dp, HairlineBorder),
                        modifier = Modifier.defaultMinSize(minHeight = 48.dp),
                    ) {
                        Text("Send Test Notification", color = InkBlack)
                    }
                }
                if (notificationStatus.isNotBlank()) {
                    Text(notificationStatus, color = EmeraldGreen, style = MaterialTheme.typography.labelLarge)
                }
                Button(
                    onClick = onEmergencyPause,
                    colors = ButtonDefaults.buttonColors(containerColor = MarvelDarkRed, contentColor = PureWhite),
                    modifier = Modifier.defaultMinSize(minHeight = 48.dp),
                ) {
                    Text("[STOP] Emergency Pause All Automations")
                }
            }
        }

        // Four server-side AI roles view (never displays raw API keys)
        Card(
            colors = CardDefaults.cardColors(containerColor = PureWhite),
            border = BorderStroke(1.dp, HairlineBorder),
            elevation = CardDefaults.cardElevation(defaultElevation = 1.dp),
            modifier = Modifier
                .fillMaxWidth()
                .animateContentSize(),
        ) {
            Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text("Four Server-Side AI Roles (No Keys on Device)", color = InkBlack, style = MaterialTheme.typography.titleSmall)
                if (modelRoles.isEmpty()) {
                    Text("Tap 'Sync AI Role Status' to fetch live status from fridayd.", color = InkMuted, style = MaterialTheme.typography.bodyMedium)
                } else {
                    modelRoles.forEach { role ->
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Column(Modifier.weight(1f)) {
                                Text("${role.role.uppercase()} • ${role.model}", color = InkBlack, style = MaterialTheme.typography.labelLarge)
                                Text("${role.account} / ${role.project}", color = InkMuted, style = MaterialTheme.typography.bodyMedium)
                            }
                            Surface(
                                color = if (role.circuitOpen) AmberBg else EmeraldSoft,
                                shape = RoundedCornerShape(999.dp),
                            ) {
                                Text(
                                    text = if (role.circuitOpen) "COOLING DOWN" else "READY",
                                    color = if (role.circuitOpen) AmberPending else EmeraldGreen,
                                    style = MaterialTheme.typography.labelMedium,
                                    modifier = Modifier.padding(horizontal = 8.dp, vertical = 3.dp),
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}
