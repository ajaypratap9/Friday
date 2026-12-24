package com.ajay.friday.ui

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateContentSize
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.spring
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.DeleteOutline
import androidx.compose.material.icons.rounded.Download
import androidx.compose.material.icons.rounded.Edit
import androidx.compose.material.icons.rounded.PushPin
import androidx.compose.material.icons.rounded.Search
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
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
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.ajay.friday.sync.RemoteMemoryItem
import com.ajay.friday.sync.RemoteReminderItem
import com.ajay.friday.theme.HairlineBorder
import com.ajay.friday.theme.InkBlack
import com.ajay.friday.theme.InkMuted
import com.ajay.friday.theme.MarvelDarkRed
import com.ajay.friday.theme.MarvelRed
import com.ajay.friday.theme.MarvelSoftRed
import com.ajay.friday.theme.PureWhite

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun MemoryScreen(
    ownerName: String = "Ajay Pratap Singh",
    threadCount: Int = 0,
    deviceCount: Int = 0,
    privateSession: Boolean = false,
    memories: List<RemoteMemoryItem> = emptyList(),
    reminders: List<RemoteReminderItem> = emptyList(),
    memoryNotice: String = "",
    onTogglePrivateSession: (Boolean) -> Unit = {},
    onSearch: (String) -> Unit = {},
    onAddMemory: (project: String, content: String) -> Unit = { _, _ -> },
    onPinMemory: (RemoteMemoryItem) -> Unit = {},
    onEditMemory: (RemoteMemoryItem, String) -> Unit = { _, _ -> },
    onForgetMemory: (RemoteMemoryItem) -> Unit = {},
    onExportMemory: () -> Unit = {},
    onShiftReminder: (String, String) -> Unit = { _, _ -> },
) {
    var query by remember { mutableStateOf("") }
    var showAddForm by remember { mutableStateOf(false) }
    var newProject by remember { mutableStateOf("") }
    var newContent by remember { mutableStateOf("") }
    var editingId by remember { mutableStateOf<String?>(null) }
    var editDraft by remember { mutableStateOf("") }
    var shiftHint by remember { mutableStateOf<String?>(null) }
    var shiftTimeDraft by remember { mutableStateOf("14:00") }

    LazyColumn(
        modifier = Modifier
            .fillMaxSize()
            .semantics { contentDescription = "Memory list" }
            .padding(horizontal = 16.dp, vertical = 12.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        // Short clean overview
        item {
            Text("Memory Overview", color = InkBlack, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold)
        }
        item {
            Surface(
                color = PureWhite,
                shape = RoundedCornerShape(16.dp),
                border = BorderStroke(1.dp, HairlineBorder),
                modifier = Modifier.fillMaxWidth(),
            ) {
                Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    MemoryStatRow("Owner", ownerName)
                    MemoryStatRow("Saved Memories", "${memories.size} active facts")
                    MemoryStatRow("Active Reminders", "${reminders.count { it.state == "active" }} scheduled (Asia/Kolkata)")
                    MemoryStatRow("Threads & Devices", "$threadCount chats • $deviceCount devices")
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Column(Modifier.weight(1f)) {
                            Text("Private Session", color = InkBlack, style = MaterialTheme.typography.titleSmall)
                            Text("No durable memory retained", color = InkMuted, style = MaterialTheme.typography.bodyMedium)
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

        // Compact search & quick add/export controls
        item {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                OutlinedTextField(
                    value = query,
                    onValueChange = {
                        query = it
                        onSearch(it)
                    },
                    placeholder = { Text("Search facts or Unfoldd...") },
                    singleLine = true,
                    shape = RoundedCornerShape(14.dp),
                    leadingIcon = { Icon(Icons.Rounded.Search, contentDescription = null, tint = InkMuted) },
                    colors = OutlinedTextFieldDefaults.colors(
                        focusedBorderColor = MarvelRed,
                        unfocusedBorderColor = HairlineBorder,
                        cursorColor = MarvelRed,
                    ),
                    modifier = Modifier.weight(1f),
                )
                IconButton(
                    onClick = { showAddForm = !showAddForm },
                    modifier = Modifier.semantics { contentDescription = "Add memory fact" },
                ) {
                    Icon(Icons.Rounded.Add, contentDescription = null, tint = MarvelRed)
                }
                IconButton(
                    onClick = onExportMemory,
                    modifier = Modifier.semantics { contentDescription = "Export memory and backup policy" },
                ) {
                    Icon(Icons.Rounded.Download, contentDescription = null, tint = InkBlack)
                }
            }
        }

        item {
            AnimatedVisibility(visible = memoryNotice.isNotBlank()) {
                Surface(
                    color = MarvelSoftRed,
                    shape = RoundedCornerShape(12.dp),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Text(
                        text = memoryNotice,
                        color = MarvelDarkRed,
                        style = MaterialTheme.typography.bodyMedium,
                        modifier = Modifier.padding(12.dp),
                    )
                }
            }
        }

        item {
            AnimatedVisibility(visible = showAddForm) {
                Surface(
                    color = PureWhite,
                    shape = RoundedCornerShape(16.dp),
                    border = BorderStroke(1.dp, MarvelRed.copy(alpha = 0.4f)),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        OutlinedTextField(
                            value = newProject,
                            onValueChange = { newProject = it },
                            label = { Text("Project (optional)") },
                            singleLine = true,
                            modifier = Modifier.fillMaxWidth(),
                        )
                        OutlinedTextField(
                            value = newContent,
                            onValueChange = { newContent = it },
                            label = { Text("Fact or preference") },
                            modifier = Modifier.fillMaxWidth(),
                        )
                        Button(
                            onClick = {
                                if (newContent.isNotBlank()) {
                                    onAddMemory(newProject.trim(), newContent.trim())
                                    newProject = ""
                                    newContent = ""
                                    showAddForm = false
                                }
                            },
                            colors = ButtonDefaults.buttonColors(containerColor = MarvelRed, contentColor = PureWhite),
                            shape = RoundedCornerShape(12.dp),
                        ) {
                            Text("Save Fact")
                        }
                    }
                }
            }
        }

        // Memory cards with Why, Pin, Edit, Forget
        items(memories, key = { it.memoryId }) { mem ->
            Surface(
                color = PureWhite,
                shape = RoundedCornerShape(16.dp),
                border = BorderStroke(1.dp, if (mem.pinned) MarvelRed else HairlineBorder),
                modifier = Modifier
                    .fillMaxWidth()
                    .animateContentSize(spring(stiffness = Spring.StiffnessMediumLow)),
            ) {
                Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Surface(color = MarvelSoftRed, shape = RoundedCornerShape(999.dp)) {
                            Text(
                                text = mem.recordType.uppercase() + if (mem.project.isNotBlank()) " • ${mem.project}" else "",
                                color = MarvelDarkRed,
                                style = MaterialTheme.typography.labelMedium,
                                modifier = Modifier.padding(horizontal = 10.dp, vertical = 3.dp),
                            )
                        }
                        Row(horizontalArrangement = Arrangement.spacedBy(2.dp)) {
                            IconButton(onClick = { onPinMemory(mem) }, modifier = Modifier.size(32.dp)) {
                                Icon(
                                    Icons.Rounded.PushPin,
                                    contentDescription = if (mem.pinned) "Unpin memory" else "Pin memory",
                                    tint = if (mem.pinned) MarvelRed else InkMuted,
                                    modifier = Modifier.size(18.dp),
                                )
                            }
                            IconButton(
                                onClick = {
                                    editingId = mem.memoryId
                                    editDraft = mem.contentText
                                },
                                modifier = Modifier.size(32.dp),
                            ) {
                                Icon(Icons.Rounded.Edit, contentDescription = "Edit memory", tint = InkMuted, modifier = Modifier.size(18.dp))
                            }
                            IconButton(onClick = { onForgetMemory(mem) }, modifier = Modifier.size(32.dp)) {
                                Icon(Icons.Rounded.DeleteOutline, contentDescription = "Forget everywhere", tint = MarvelDarkRed, modifier = Modifier.size(18.dp))
                            }
                        }
                    }

                    if (editingId == mem.memoryId) {
                        OutlinedTextField(
                            value = editDraft,
                            onValueChange = { editDraft = it },
                            modifier = Modifier.fillMaxWidth(),
                        )
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            Button(
                                onClick = {
                                    if (editDraft.isNotBlank()) {
                                        onEditMemory(mem, editDraft.trim())
                                    }
                                    editingId = null
                                },
                                colors = ButtonDefaults.buttonColors(containerColor = MarvelRed, contentColor = PureWhite),
                                shape = RoundedCornerShape(10.dp),
                            ) {
                                Text("Save")
                            }
                            OutlinedButton(onClick = { editingId = null }, shape = RoundedCornerShape(10.dp)) {
                                Text("Cancel", color = InkBlack)
                            }
                        }
                    } else {
                        Text(mem.contentText, color = InkBlack, style = MaterialTheme.typography.bodyLarge)
                    }

                    val whyText = if (mem.whyAppeared.isNotEmpty()) "Why: ${mem.whyAppeared.joinToString(", ")}" else ""
                    Text(
                        text = listOfNotNull("Source: ${mem.sourceRef}", whyText.ifBlank { null }).joinToString(" • "),
                        color = InkMuted,
                        style = MaterialTheme.typography.labelMedium,
                    )
                }
            }
        }

        // Scheduled Reminders section
        if (reminders.isNotEmpty()) {
            item {
                Text("Reminders", color = InkBlack, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold)
            }
            items(reminders, key = { it.scheduleId }) { rem ->
                Surface(
                    color = PureWhite,
                    shape = RoundedCornerShape(16.dp),
                    border = BorderStroke(1.dp, HairlineBorder),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Column(Modifier.weight(1f)) {
                                Text(rem.title, color = InkBlack, style = MaterialTheme.typography.titleSmall)
                                Text("${rem.localTime} • ${rem.ianaZone}", color = InkMuted, style = MaterialTheme.typography.bodyMedium)
                            }
                            OutlinedButton(
                                onClick = { shiftHint = if (shiftHint == rem.scheduleId) null else rem.scheduleId },
                                border = BorderStroke(1.dp, MarvelRed),
                                shape = RoundedCornerShape(10.dp),
                                modifier = Modifier.defaultMinSize(minHeight = 40.dp),
                            ) {
                                Text("Shift", color = MarvelRed)
                            }
                        }
                        if (shiftHint == rem.scheduleId) {
                            FlowRow(
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                                verticalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                OutlinedTextField(
                                    value = shiftTimeDraft,
                                    onValueChange = { shiftTimeDraft = it },
                                    label = { Text("New time (HH:MM)") },
                                    singleLine = true,
                                    modifier = Modifier.weight(1f),
                                )
                                Button(
                                    onClick = {
                                        onShiftReminder(rem.title, shiftTimeDraft.trim())
                                        shiftHint = null
                                    },
                                    colors = ButtonDefaults.buttonColors(containerColor = MarvelRed, contentColor = PureWhite),
                                    shape = RoundedCornerShape(10.dp),
                                ) {
                                    Text("Update")
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}
