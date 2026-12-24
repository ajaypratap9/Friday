package com.ajay.friday.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.ajay.friday.theme.AmberDecision
import com.ajay.friday.theme.CyanActive
import com.ajay.friday.theme.RedStop
import com.ajay.friday.theme.SlateSurface
import com.ajay.friday.theme.WarmWhite

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun CallScreen(
    criticalIncidentText: String,
    onEmergencyStop: () -> Unit,
) {
    var muted by remember { mutableStateOf(true) }
    var cameraOn by remember { mutableStateOf(false) }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState())
            .padding(12.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Text(
            text = "[CALL] FRIDAY Companion Voice / Incident Channel",
            color = CyanActive,
            style = MaterialTheme.typography.titleMedium,
        )
        Card(
            colors = CardDefaults.cardColors(containerColor = SlateSurface),
            modifier = Modifier.fillMaxWidth(),
        ) {
            Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Text("[CRITICAL INCIDENT CARD]", color = AmberDecision, style = MaterialTheme.typography.labelLarge)
                Text(criticalIncidentText, style = MaterialTheme.typography.bodyLarge)
                Text("Note: Live audio/video transport activates in Phase 10/11 only after explicit pick-up.")
            }
        }

        FlowRow(
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            OutlinedButton(
                onClick = { muted = !muted },
                modifier = Modifier.defaultMinSize(minHeight = 48.dp),
            ) {
                Text(if (muted) "Mic: Muted" else "Mic: Unmuted")
            }
            OutlinedButton(
                onClick = { cameraOn = !cameraOn },
                modifier = Modifier.defaultMinSize(minHeight = 48.dp),
            ) {
                Text(if (cameraOn) "Camera: ON" else "Camera: OFF")
            }
            Button(
                onClick = onEmergencyStop,
                colors = ButtonDefaults.buttonColors(containerColor = RedStop, contentColor = WarmWhite),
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
            .padding(12.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Text("Memory & Verified Facts", style = MaterialTheme.typography.titleMedium)
        Card(
            colors = CardDefaults.cardColors(containerColor = SlateSurface),
            modifier = Modifier.fillMaxWidth(),
        ) {
            Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Text("Default Owner Name: Ajay (Verified preference)", color = CyanActive)
                Text("Zone: Asia/Kolkata • Tombstone-synced Forget Everywhere ready in Phase 8.")
                OutlinedButton(onClick = {}, modifier = Modifier.defaultMinSize(minHeight = 48.dp)) {
                    Text("Private Session (No Durable Memory)")
                }
            }
        }
    }
}

@Composable
fun SettingsScreen(
    offlineMode: Boolean,
    onToggleOffline: (Boolean) -> Unit,
    onEmergencyPause: () -> Unit,
) {
    Column(
        modifier = Modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState())
            .padding(12.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Text("Settings & Privacy Controls", style = MaterialTheme.typography.titleMedium)
        Card(
            colors = CardDefaults.cardColors(containerColor = SlateSurface),
            modifier = Modifier.fillMaxWidth(),
        ) {
            Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text("Language: Hinglish (default) • Lock-screen private content: HIDDEN")
                Text("Quiet Hours: 23:00–07:00 IST • Budgets & Retention: Active")
                Column {
                    Text("Simulate Offline / Airplane Mode")
                    Switch(checked = offlineMode, onCheckedChange = onToggleOffline)
                }
                Button(
                    onClick = onEmergencyPause,
                    colors = ButtonDefaults.buttonColors(containerColor = RedStop, contentColor = WarmWhite),
                    modifier = Modifier.defaultMinSize(minHeight = 48.dp),
                ) {
                    Text("[STOP] Emergency Pause All Automations")
                }
            }
        }
    }
}
