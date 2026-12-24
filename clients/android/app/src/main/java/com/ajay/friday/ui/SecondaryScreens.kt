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

    val pulseAlpha by rememberInfiniteTransition(label = "callPulse").animateFloat(
        initialValue = 0.6f,
        targetValue = 1.0f,
        animationSpec = infiniteRepeatable(tween(900), RepeatMode.Reverse),
        label = "pulseAlpha",
    )

    Column(
        modifier = Modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState())
            .padding(20.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(16.dp),
    ) {
        Spacer(Modifier.height(12.dp))
        Image(
            painter = painterResource(id = R.drawable.friday_profile),
            contentDescription = "FRIDAY Voice Avatar",
            contentScale = ContentScale.Crop,
            modifier = Modifier
                .size(104.dp)
                .alpha(pulseAlpha)
                .clip(CircleShape)
                .border(2.dp, MarvelRed, CircleShape),
        )
        Text("FRIDAY Voice", color = InkBlack, style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.Bold)
        Text("Live duplex calls activate in Phase 10", color = InkMuted, style = MaterialTheme.typography.bodyMedium)

        if (criticalIncidentText.isNotBlank()) {
            Surface(
                color = PureWhite,
                shape = RoundedCornerShape(16.dp),
                border = BorderStroke(1.dp, MarvelRed.copy(alpha = 0.35f)),
                modifier = Modifier.fillMaxWidth(),
            ) {
                Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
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

        FlowRow(
            horizontalArrangement = Arrangement.spacedBy(10.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            OutlinedButton(
                onClick = { muted = !muted },
                border = BorderStroke(1.dp, HairlineBorder),
                shape = RoundedCornerShape(12.dp),
                modifier = Modifier.defaultMinSize(minHeight = 48.dp),
            ) {
                Text(if (muted) "Mic: Muted" else "Mic: Unmuted", color = InkBlack)
            }
            OutlinedButton(
                onClick = { cameraOn = !cameraOn },
                border = BorderStroke(1.dp, HairlineBorder),
                shape = RoundedCornerShape(12.dp),
                modifier = Modifier.defaultMinSize(minHeight = 48.dp),
            ) {
                Text(if (cameraOn) "Camera: On" else "Camera: Off", color = InkBlack)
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

@Composable
fun MemoryScreen(
    ownerName: String = "Ajay Pratap Singh",
    threadCount: Int = 0,
    deviceCount: Int = 0,
    privateSession: Boolean = false,
    onTogglePrivateSession: (Boolean) -> Unit = {},
) {
    Column(
        modifier = Modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState())
            .padding(horizontal = 16.dp, vertical = 12.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Text("Memory Overview", color = InkBlack, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold)

        Surface(
            color = PureWhite,
            shape = RoundedCornerShape(16.dp),
            border = BorderStroke(1.dp, HairlineBorder),
            modifier = Modifier.fillMaxWidth(),
        ) {
            Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                MemoryStatRow("Admin Owner", ownerName)
                MemoryStatRow("Timezone & Locale", "Asia/Kolkata • Hinglish / English")
                MemoryStatRow("Saved Threads", "$threadCount conversations")
                MemoryStatRow("Paired Devices", "$deviceCount registered")
            }
        }

        Surface(
            color = PureWhite,
            shape = RoundedCornerShape(16.dp),
            border = BorderStroke(1.dp, HairlineBorder),
            modifier = Modifier.fillMaxWidth(),
        ) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 16.dp, vertical = 12.dp),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Column(Modifier.weight(1f)) {
                    Text("Private Session", color = InkBlack, style = MaterialTheme.typography.titleSmall)
                    Text("Do not retain chat context in memory", color = InkMuted, style = MaterialTheme.typography.bodyMedium)
                }
                Switch(
                    checked = privateSession,
                    onCheckedChange = onTogglePrivateSession,
                    colors = SwitchDefaults.colors(checkedTrackColor = MarvelRed),
                )
            }
        }
    }
}

@Composable
private fun MemoryStatRow(label: String, value: String) {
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
