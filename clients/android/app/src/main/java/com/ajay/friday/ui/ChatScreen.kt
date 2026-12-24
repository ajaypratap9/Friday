package com.ajay.friday.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.FilterChip
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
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
import com.ajay.friday.data.DeliveryStage
import com.ajay.friday.data.MessageEntity
import com.ajay.friday.data.OutboxMessageEntity
import com.ajay.friday.theme.AmberDecision
import com.ajay.friday.theme.CyanActive
import com.ajay.friday.theme.SlateSurface

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun ChatScreen(
    threadId: String,
    activeDevice: String,
    availableDevices: List<String>,
    messages: List<MessageEntity>,
    outbox: List<OutboxMessageEntity>,
    conflictBanner: String,
    simulatedMode: Boolean,
    onSelectDevice: (String) -> Unit,
    onSendDraft: (String, Boolean) -> Unit,
    onOpenThreadOnLinux: () -> Unit,
) {
    var draft by remember { mutableStateOf("") }
    var transcriptEnabled by remember { mutableStateOf(false) }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .padding(12.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        if (simulatedMode) {
            Text(
                text = "[SIMULATED / MOCK MODE] Replies and devices below are local test fixtures.",
                color = AmberDecision,
                style = MaterialTheme.typography.labelLarge,
            )
        }
        if (conflictBanner.isNotBlank()) {
            Text(
                text = "Sync Notice: $conflictBanner",
                color = AmberDecision,
                style = MaterialTheme.typography.bodyMedium,
            )
        }

        Text(
            text = "Thread: $threadId • Target: $activeDevice",
            style = MaterialTheme.typography.titleMedium,
        )

        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            availableDevices.forEach { dev ->
                FilterChip(
                    selected = dev == activeDevice,
                    onClick = { onSelectDevice(dev) },
                    label = { Text(dev) },
                )
            }
            Button(onClick = onOpenThreadOnLinux) {
                Text("Resume on Linux")
            }
        }

        LazyColumn(
            modifier = Modifier
                .weight(1f)
                .fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            items(outbox.filter { it.stage == DeliveryStage.QUEUED_LOCAL.name || it.stage == DeliveryStage.LOCAL_DRAFT.name }) { item ->
                Card(
                    colors = CardDefaults.cardColors(containerColor = SlateSurface),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Column(Modifier.padding(12.dp)) {
                        Text(
                            text = "[QUEUED] ${DeliveryStage.QUEUED_LOCAL.label} • Target: ${item.targetDevice}",
                            color = AmberDecision,
                            style = MaterialTheme.typography.labelMedium,
                        )
                        Text(text = item.body, style = MaterialTheme.typography.bodyLarge)
                    }
                }
            }
            items(messages) { msg ->
                val stage = runCatching { DeliveryStage.valueOf(msg.deliveryStage) }
                    .getOrDefault(DeliveryStage.SERVER_ACCEPTED)
                Card(
                    colors = CardDefaults.cardColors(containerColor = SlateSurface),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Column(Modifier.padding(12.dp)) {
                        Text(
                            text = "${msg.senderDevice} • ${stage.label} (seq #${msg.seq})",
                            color = CyanActive,
                            style = MaterialTheme.typography.labelMedium,
                        )
                        Text(text = msg.body, style = MaterialTheme.typography.bodyLarge)
                    }
                }
            }
        }

        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            FilterChip(
                selected = transcriptEnabled,
                onClick = { transcriptEnabled = !transcriptEnabled },
                label = { Text(if (transcriptEnabled) "Transcript: ON" else "Transcript: OFF") },
            )
        }

        OutlinedTextField(
            value = draft,
            onValueChange = { draft = it },
            modifier = Modifier
                .fillMaxWidth()
                .semantics { contentDescription = "Chat message input" },
            label = { Text("Ajay, command ya sawal likho...") },
        )
        Button(
            onClick = {
                if (draft.isNotBlank()) {
                    onSendDraft(draft, transcriptEnabled)
                    draft = ""
                }
            },
            modifier = Modifier
                .fillMaxWidth()
                .semantics { contentDescription = "Send message to outbox" },
        ) {
            Text("Send (Save Offline First)")
        }
    }
}
