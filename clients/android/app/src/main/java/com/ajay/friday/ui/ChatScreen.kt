package com.ajay.friday.ui

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.animateContentSize
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.Send
import androidx.compose.material.icons.rounded.AutoAwesome
import androidx.compose.material.icons.rounded.Computer
import androidx.compose.material.icons.rounded.Sync
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.FilterChip
import androidx.compose.material3.FilterChipDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.ajay.friday.data.DeliveryStage
import com.ajay.friday.data.MessageEntity
import com.ajay.friday.data.OutboxMessageEntity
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
fun ChatScreen(
    threadId: String,
    activeDevice: String,
    availableDevices: List<String>,
    messages: List<MessageEntity>,
    outbox: List<OutboxMessageEntity>,
    conflictBanner: String,
    simulatedMode: Boolean,
    aiAssistEnabled: Boolean,
    onToggleAiAssist: (Boolean) -> Unit,
    onSelectDevice: (String) -> Unit,
    onSendDraft: (String, Boolean) -> Unit,
    onOpenThreadOnLinux: () -> Unit,
) {
    var draft by remember { mutableStateOf("") }
    var transcriptEnabled by remember { mutableStateOf(false) }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .imePadding()
            .padding(horizontal = 14.dp, vertical = 10.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        // Compact continuity & mode card
        Surface(
            color = PureWhite,
            shape = MaterialTheme.shapes.medium,
            border = BorderStroke(1.dp, HairlineBorder),
            shadowElevation = 1.dp,
            modifier = Modifier
                .fillMaxWidth()
                .animateContentSize(spring(stiffness = Spring.StiffnessMediumLow)),
        ) {
            Column(
                modifier = Modifier.padding(12.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Column {
                        Text(
                            text = "Continuity Thread • $threadId",
                            style = MaterialTheme.typography.titleSmall,
                            color = InkBlack,
                        )
                        Text(
                            text = "Executor: $activeDevice",
                            style = MaterialTheme.typography.bodyMedium,
                            color = InkMuted,
                        )
                    }
                    val badgeBg by animateColorAsState(
                        if (simulatedMode) AmberBg else EmeraldSoft,
                        tween(250),
                        label = "modeBg",
                    )
                    val badgeFg by animateColorAsState(
                        if (simulatedMode) AmberPending else EmeraldGreen,
                        tween(250),
                        label = "modeFg",
                    )
                    Surface(color = badgeBg, shape = RoundedCornerShape(999.dp)) {
                        Text(
                            text = if (simulatedMode) "SIMULATED" else "LIVE COORDINATOR",
                            color = badgeFg,
                            style = MaterialTheme.typography.labelMedium,
                            modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp),
                        )
                    }
                }

                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    availableDevices.forEach { dev ->
                        val selected = dev == activeDevice
                        FilterChip(
                            selected = selected,
                            onClick = { onSelectDevice(dev) },
                            colors = FilterChipDefaults.filterChipColors(
                                selectedContainerColor = MarvelSoftRed,
                                selectedLabelColor = MarvelDarkRed,
                            ),
                            label = { Text(dev) },
                        )
                    }
                    FilterChip(
                        selected = aiAssistEnabled,
                        onClick = { onToggleAiAssist(!aiAssistEnabled) },
                        leadingIcon = {
                            Icon(
                                Icons.Rounded.AutoAwesome,
                                contentDescription = null,
                                modifier = Modifier.size(16.dp),
                            )
                        },
                        colors = FilterChipDefaults.filterChipColors(
                            selectedContainerColor = MarvelRed,
                            selectedLabelColor = PureWhite,
                            selectedLeadingIconColor = PureWhite,
                        ),
                        label = { Text(if (aiAssistEnabled) "AI Reply: ON" else "AI Reply: OFF") },
                    )
                    OutlinedButton(
                        onClick = onOpenThreadOnLinux,
                        border = BorderStroke(1.dp, MarvelRed),
                        colors = ButtonDefaults.outlinedButtonColors(contentColor = MarvelRed),
                    ) {
                        Icon(Icons.Rounded.Computer, contentDescription = null, modifier = Modifier.size(16.dp))
                        Spacer(Modifier.width(6.dp))
                        Text("Resume Linux")
                    }
                }
            }
        }

        AnimatedVisibility(
            visible = conflictBanner.isNotBlank(),
            enter = fadeIn(tween(220)) + slideInVertically { -it / 2 },
            exit = fadeOut(tween(180)),
        ) {
            Surface(
                color = AmberBg,
                shape = MaterialTheme.shapes.small,
                border = BorderStroke(1.dp, AmberPending.copy(alpha = 0.35f)),
                modifier = Modifier.fillMaxWidth(),
            ) {
                Row(
                    modifier = Modifier.padding(10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Icon(Icons.Rounded.Sync, contentDescription = null, tint = AmberPending, modifier = Modifier.size(18.dp))
                    Spacer(Modifier.width(8.dp))
                    Text(
                        text = conflictBanner,
                        color = AmberPending,
                        style = MaterialTheme.typography.bodyMedium,
                    )
                }
            }
        }

        // Message stream
        LazyColumn(
            modifier = Modifier
                .weight(1f)
                .fillMaxWidth(),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            items(
                outbox.filter {
                    it.stage == DeliveryStage.QUEUED_LOCAL.name || it.stage == DeliveryStage.LOCAL_DRAFT.name
                },
                key = { "outbox-${it.clientId}" },
            ) { item ->
                Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End) {
                    Card(
                        colors = CardDefaults.cardColors(containerColor = MarvelSoftRed),
                        border = BorderStroke(1.dp, MarvelRed.copy(alpha = 0.35f)),
                        shape = RoundedCornerShape(18.dp, 18.dp, 4.dp, 18.dp),
                        modifier = Modifier
                            .widthIn(max = 310.dp)
                            .animateContentSize(),
                    ) {
                        Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                            Text(
                                text = "[QUEUED] ${DeliveryStage.QUEUED_LOCAL.label} • ${item.targetDevice}",
                                color = MarvelDarkRed,
                                style = MaterialTheme.typography.labelMedium,
                            )
                            Text(text = item.body, style = MaterialTheme.typography.bodyLarge, color = InkBlack)
                        }
                    }
                }
            }

            items(messages, key = { it.messageId }) { msg ->
                val isFriday = msg.senderDevice.startsWith("friday-ai") || msg.senderDevice.startsWith("gemini") || msg.senderDevice.startsWith("groq")
                val stage = runCatching { DeliveryStage.valueOf(msg.deliveryStage) }
                    .getOrDefault(DeliveryStage.SERVER_ACCEPTED)

                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = if (isFriday) Arrangement.Start else Arrangement.End,
                ) {
                    if (isFriday) {
                        Card(
                            colors = CardDefaults.cardColors(containerColor = PureWhite),
                            border = BorderStroke(1.dp, HairlineBorder),
                            elevation = CardDefaults.cardElevation(defaultElevation = 1.dp),
                            shape = RoundedCornerShape(18.dp, 18.dp, 18.dp, 4.dp),
                            modifier = Modifier
                                .widthIn(max = 320.dp)
                                .animateContentSize(spring(stiffness = Spring.StiffnessMediumLow)),
                        ) {
                            Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                Row(verticalAlignment = Alignment.CenterVertically) {
                                    Box(
                                        modifier = Modifier
                                            .size(22.dp)
                                            .clip(CircleShape)
                                            .background(MarvelRed),
                                        contentAlignment = Alignment.Center,
                                    ) {
                                        Text("F", color = PureWhite, style = MaterialTheme.typography.labelMedium, fontWeight = FontWeight.Bold)
                                    }
                                    Spacer(Modifier.width(8.dp))
                                    Text(
                                        text = "FRIDAY • ${msg.senderDevice}",
                                        color = MarvelRed,
                                        style = MaterialTheme.typography.labelMedium,
                                    )
                                }
                                Text(text = msg.body, style = MaterialTheme.typography.bodyLarge, color = InkBlack)
                            }
                        }
                    } else {
                        Card(
                            colors = CardDefaults.cardColors(containerColor = MarvelRed),
                            shape = RoundedCornerShape(18.dp, 18.dp, 4.dp, 18.dp),
                            elevation = CardDefaults.cardElevation(defaultElevation = 1.dp),
                            modifier = Modifier
                                .widthIn(max = 310.dp)
                                .animateContentSize(spring(stiffness = Spring.StiffnessMediumLow)),
                        ) {
                            Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                                Text(text = msg.body, style = MaterialTheme.typography.bodyLarge, color = PureWhite)
                                Text(
                                    text = "${stage.label} • seq #${msg.seq}",
                                    color = PureWhite.copy(alpha = 0.85f),
                                    style = MaterialTheme.typography.labelMedium,
                                )
                            }
                        }
                    }
                }
            }
        }

        // Composer card
        Surface(
            color = PureWhite,
            shape = MaterialTheme.shapes.large,
            border = BorderStroke(1.dp, HairlineBorder),
            shadowElevation = 2.dp,
            modifier = Modifier.fillMaxWidth(),
        ) {
            Column(
                modifier = Modifier.padding(10.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    OutlinedTextField(
                        value = draft,
                        onValueChange = { draft = it },
                        modifier = Modifier
                            .weight(1f)
                            .semantics { contentDescription = "Chat message input" },
                        colors = OutlinedTextFieldDefaults.colors(
                            focusedBorderColor = MarvelRed,
                            unfocusedBorderColor = HairlineBorder,
                            cursorColor = MarvelRed,
                        ),
                        shape = RoundedCornerShape(14.dp),
                        placeholder = { Text("Ajay, command ya sawal likho...") },
                        maxLines = 3,
                    )
                    Button(
                        onClick = {
                            if (draft.isNotBlank()) {
                                onSendDraft(draft, transcriptEnabled)
                                draft = ""
                            }
                        },
                        colors = ButtonDefaults.buttonColors(containerColor = MarvelRed, contentColor = PureWhite),
                        shape = RoundedCornerShape(14.dp),
                        modifier = Modifier
                            .semantics { contentDescription = "Send message to outbox" },
                    ) {
                        Icon(Icons.AutoMirrored.Rounded.Send, contentDescription = null, modifier = Modifier.size(18.dp))
                        Spacer(Modifier.width(4.dp))
                        Text("Send")
                    }
                }
                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    FilterChip(
                        selected = transcriptEnabled,
                        onClick = { transcriptEnabled = !transcriptEnabled },
                        label = { Text(if (transcriptEnabled) "Transcript: ON" else "Transcript: OFF") },
                    )
                }
            }
        }
    }
}
