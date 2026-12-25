package com.ajay.friday.ui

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
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.ajay.friday.data.DecisionCardEntity
import com.ajay.friday.data.TaskEntity
import com.ajay.friday.sync.RemoteArtifactItem
import com.ajay.friday.sync.RemoteTakeoverState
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
fun TasksScreen(
    tasks: List<TaskEntity>,
    decisions: List<DecisionCardEntity>,
    nowMs: Long,
    onCancelTask: (String) -> Unit,
    onDecisionAction: (DecisionCardEntity, Boolean) -> Unit,
    takeoverState: RemoteTakeoverState? = null,
    artifacts: List<RemoteArtifactItem> = emptyList(),
    taskNotice: String = "",
    onRefreshTasks: () -> Unit = {},
    onCreateNewTask: (String) -> Unit = {},
    onOpenLiveBrowser: (String) -> Unit = {},
    onRunLayoutCheck: () -> Unit = {},
    onPauseTakeover: (String) -> Unit = {},
    onResumeTakeover: (String) -> Unit = {},
    onStopTakeover: (String) -> Unit = {},
) {
    val view = LocalView.current
    val activeBrowserTaskId = takeoverState?.taskId
        ?: tasks.firstOrNull {
            (it.operation.startsWith("browser.") || it.operation.startsWith("desktop.")) &&
                (it.state.equals("running", ignoreCase = true) || it.state.equals("queued", ignoreCase = true))
        }?.taskId
        ?: tasks.firstOrNull {
            (it.operation.startsWith("browser.") || it.operation.startsWith("desktop.")) &&
                !it.state.equals("cancelled", ignoreCase = true)
        }?.taskId
    var newTaskDraft by remember { mutableStateOf("") }

    LazyColumn(
        modifier = Modifier
            .fillMaxSize()
            .padding(horizontal = 16.dp, vertical = 12.dp)
            .semantics { contentDescription = "Tasks and browser workspace list" },
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        item {
            Surface(
                color = PureWhite,
                shape = RoundedCornerShape(16.dp),
                border = BorderStroke(1.dp, HairlineBorder),
                modifier = Modifier
                    .fillMaxWidth()
                    .animateContentSize(spring(stiffness = Spring.StiffnessMediumLow)),
            ) {
                Column(
                    modifier = Modifier.padding(16.dp),
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(
                            text = "Cloud Workspace",
                            color = InkBlack,
                            style = MaterialTheme.typography.titleMedium,
                            fontWeight = FontWeight.Bold,
                        )
                        val badgeText = when (takeoverState?.state) {
                            "takeover_paused" -> "Paused (Safe)"
                            "resumed" -> "Active • Gen ${takeoverState.generation}"
                            "stopped" -> "Stopped"
                            "automated" -> "Automated"
                            else -> "Isolated"
                        }
                        val pausedOrStopped = takeoverState?.state == "takeover_paused" || takeoverState?.state == "stopped"
                        Surface(
                            color = if (pausedOrStopped) MarvelSoftRed else EmeraldSoft,
                            shape = RoundedCornerShape(999.dp),
                        ) {
                            Text(
                                text = badgeText,
                                color = if (pausedOrStopped) MarvelDarkRed else EmeraldGreen,
                                style = MaterialTheme.typography.labelMedium,
                                modifier = Modifier.padding(horizontal = 10.dp, vertical = 3.dp),
                            )
                        }
                    }

                    if (taskNotice.isNotBlank()) {
                        Text(
                            text = taskNotice,
                            color = InkMuted,
                            style = MaterialTheme.typography.bodySmall,
                        )
                    }

                    if (takeoverState != null) {
                        Text(
                            text = if (takeoverState.snapshotSuspended) {
                                "Snapshots suspended • Gen ${takeoverState.generation}"
                            } else {
                                "Automation active • Gen ${takeoverState.generation}"
                            },
                            color = if (takeoverState.snapshotSuspended) MarvelDarkRed else EmeraldGreen,
                            style = MaterialTheme.typography.labelMedium,
                        )
                    }

                    OutlinedTextField(
                        value = newTaskDraft,
                        onValueChange = { newTaskDraft = it },
                        placeholder = { Text("New task (e.g. Search YouTube in Brave)") },
                        singleLine = true,
                        shape = RoundedCornerShape(12.dp),
                        modifier = Modifier.fillMaxWidth(),
                    )
                    FlowRow(
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Button(
                            onClick = {
                                if (newTaskDraft.isNotBlank()) {
                                    FridayHaptics.confirm(view)
                                    onCreateNewTask(newTaskDraft.trim())
                                    newTaskDraft = ""
                                }
                            },
                            colors = ButtonDefaults.buttonColors(containerColor = MarvelRed, contentColor = PureWhite),
                            shape = RoundedCornerShape(12.dp),
                            modifier = Modifier.defaultMinSize(minHeight = 40.dp),
                        ) {
                            Text("Create Task")
                        }
                        OutlinedButton(
                            onClick = {
                                FridayHaptics.tap(view)
                                onRefreshTasks()
                            },
                            border = BorderStroke(1.dp, HairlineBorder),
                            shape = RoundedCornerShape(12.dp),
                            modifier = Modifier.defaultMinSize(minHeight = 40.dp),
                        ) {
                            Text("Refresh", color = InkBlack)
                        }
                        OutlinedButton(
                            onClick = {
                                FridayHaptics.tap(view)
                                onRunLayoutCheck()
                            },
                            border = BorderStroke(1.dp, HairlineBorder),
                            shape = RoundedCornerShape(12.dp),
                            modifier = Modifier
                                .defaultMinSize(minHeight = 40.dp)
                                .semantics { contentDescription = "Run 360px checkout layout check" },
                        ) {
                            Text("360px Layout Check", color = InkBlack)
                        }
                    }

                    OutlinedButton(
                        onClick = {
                            FridayHaptics.tap(view)
                            if (!activeBrowserTaskId.isNullOrBlank()) {
                                onOpenLiveBrowser(activeBrowserTaskId)
                            } else {
                                onOpenLiveBrowser("__start_interactive__")
                            }
                        },
                        border = BorderStroke(1.dp, MarvelRed),
                        shape = RoundedCornerShape(12.dp),
                        modifier = Modifier.fillMaxWidth().defaultMinSize(minHeight = 42.dp),
                    ) {
                        Text(
                            text = if (!activeBrowserTaskId.isNullOrBlank()) {
                                "Open Live Browser ($activeBrowserTaskId)"
                            } else {
                                "Open Interactive Browser"
                            },
                            color = MarvelDarkRed,
                        )
                    }

                    if (artifacts.isNotEmpty()) {
                        val latest = artifacts.first()
                        Surface(
                            color = AmberBg,
                            shape = RoundedCornerShape(10.dp),
                            modifier = Modifier.fillMaxWidth(),
                        ) {
                            Text(
                                text = "Preview Artifact ${latest.artifactId} • Publish: Disabled",
                                color = AmberPending,
                                style = MaterialTheme.typography.labelMedium,
                                modifier = Modifier.padding(horizontal = 10.dp, vertical = 6.dp),
                            )
                        }
                    }
                }
            }
        }

        if (!activeBrowserTaskId.isNullOrBlank()) {
            item {
                Surface(
                    color = PureWhite,
                    shape = RoundedCornerShape(16.dp),
                    border = BorderStroke(1.dp, HairlineBorder),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    FlowRow(
                        modifier = Modifier.padding(14.dp),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        OutlinedButton(
                            onClick = { onPauseTakeover(activeBrowserTaskId) },
                            border = BorderStroke(1.dp, HairlineBorder),
                            shape = RoundedCornerShape(12.dp),
                            modifier = Modifier
                                .defaultMinSize(minHeight = 44.dp)
                                .semantics { contentDescription = "Pause browser for manual takeover" },
                        ) {
                            Text("Takeover", color = InkBlack)
                        }
                        OutlinedButton(
                            onClick = { onResumeTakeover(activeBrowserTaskId) },
                            border = BorderStroke(1.dp, EmeraldGreen.copy(alpha = 0.5f)),
                            shape = RoundedCornerShape(12.dp),
                            modifier = Modifier
                                .defaultMinSize(minHeight = 44.dp)
                                .semantics { contentDescription = "Resume browser automation" },
                        ) {
                            Text("Resume", color = EmeraldGreen)
                        }
                        OutlinedButton(
                            onClick = { onStopTakeover(activeBrowserTaskId) },
                            border = BorderStroke(1.dp, MarvelRed.copy(alpha = 0.5f)),
                            shape = RoundedCornerShape(12.dp),
                            modifier = Modifier
                                .defaultMinSize(minHeight = 44.dp)
                                .semantics { contentDescription = "Stop browser session" },
                        ) {
                            Text("Stop", color = MarvelDarkRed)
                        }
                    }
                }
            }
        }

        if (decisions.isNotEmpty()) {
            item {
                Text("Approvals", color = InkBlack, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold)
            }
            items(decisions, key = { it.decisionId }) { card ->
                val expired = nowMs > card.expiresUtc
                Surface(
                    color = PureWhite,
                    shape = RoundedCornerShape(16.dp),
                    border = BorderStroke(1.dp, if (expired) MarvelRed.copy(alpha = 0.4f) else HairlineBorder),
                    modifier = Modifier
                        .fillMaxWidth()
                        .animateContentSize(spring(stiffness = Spring.StiffnessMediumLow)),
                ) {
                    Column(
                        modifier = Modifier.padding(16.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text(
                                text = card.resourceName,
                                color = InkBlack,
                                style = MaterialTheme.typography.titleSmall,
                                modifier = Modifier.weight(1f),
                            )
                            Surface(
                                color = if (expired) MarvelSoftRed else AmberBg,
                                shape = RoundedCornerShape(999.dp),
                            ) {
                                Text(
                                    text = if (expired) "Expired" else "Pending",
                                    color = if (expired) MarvelDarkRed else AmberPending,
                                    style = MaterialTheme.typography.labelMedium,
                                    modifier = Modifier.padding(horizontal = 10.dp, vertical = 3.dp),
                                )
                            }
                        }
                        Text(card.changeSummary, color = InkMuted, style = MaterialTheme.typography.bodyMedium)
                        if (card.statusExplanation.isNotBlank()) {
                            Text(card.statusExplanation, color = MarvelDarkRed, style = MaterialTheme.typography.labelLarge)
                        }
                        FlowRow(
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                            verticalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Button(
                                onClick = { onDecisionAction(card, true) },
                                colors = ButtonDefaults.buttonColors(containerColor = MarvelRed, contentColor = PureWhite),
                                shape = RoundedCornerShape(12.dp),
                                modifier = Modifier
                                    .defaultMinSize(minHeight = 48.dp)
                                    .semantics { contentDescription = "Approve decision ${card.decisionId}" },
                            ) {
                                Text("Approve")
                            }
                            OutlinedButton(
                                onClick = { onDecisionAction(card, false) },
                                border = BorderStroke(1.dp, HairlineBorder),
                                shape = RoundedCornerShape(12.dp),
                                modifier = Modifier
                                    .defaultMinSize(minHeight = 48.dp)
                                    .semantics { contentDescription = "Decline decision ${card.decisionId}" },
                            ) {
                                Text("Decline", color = InkBlack)
                            }
                        }
                    }
                }
            }
        }

        item {
            Text("Tasks", color = InkBlack, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold)
        }

        if (tasks.isEmpty()) {
            item {
                Surface(
                    color = PureWhite,
                    shape = RoundedCornerShape(16.dp),
                    border = BorderStroke(1.dp, HairlineBorder),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Text(
                        text = "No active tasks running.",
                        color = InkMuted,
                        style = MaterialTheme.typography.bodyMedium,
                        modifier = Modifier.padding(16.dp),
                    )
                }
            }
        } else {
            items(tasks, key = { it.taskId }) { task ->
                val isCancelled = task.state.equals("cancelled", ignoreCase = true)
                Surface(
                    color = PureWhite,
                    shape = RoundedCornerShape(16.dp),
                    border = BorderStroke(1.dp, HairlineBorder),
                    modifier = Modifier
                        .fillMaxWidth()
                        .animateContentSize(spring(stiffness = Spring.StiffnessMediumLow)),
                ) {
                    Column(
                        modifier = Modifier.padding(16.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Text(
                                text = "${task.taskId} • ${task.operation}",
                                color = InkBlack,
                                style = MaterialTheme.typography.titleSmall,
                                modifier = Modifier.weight(1f),
                            )
                            Surface(
                                color = if (isCancelled) MarvelSoftRed else EmeraldSoft,
                                shape = RoundedCornerShape(999.dp),
                            ) {
                                Text(
                                    text = task.state.replaceFirstChar { it.uppercase() },
                                    color = if (isCancelled) MarvelDarkRed else EmeraldGreen,
                                    style = MaterialTheme.typography.labelMedium,
                                    modifier = Modifier.padding(horizontal = 10.dp, vertical = 3.dp),
                                )
                            }
                        }
                        Text(
                            text = "${task.selectedDevice} • ${task.lastEvent}",
                            color = InkMuted,
                            style = MaterialTheme.typography.bodyMedium,
                        )
                        val isVisualTask = task.operation.startsWith("browser.") || task.operation.startsWith("desktop.")
                        if (!isCancelled || isVisualTask) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                            ) {
                                if (isVisualTask && !isCancelled) {
                                    OutlinedButton(
                                        onClick = { onOpenLiveBrowser(task.taskId) },
                                        border = BorderStroke(1.dp, MarvelRed),
                                        shape = RoundedCornerShape(12.dp),
                                        modifier = Modifier.weight(1f).defaultMinSize(minHeight = 44.dp),
                                    ) {
                                        Text("Open Browser", color = MarvelDarkRed)
                                    }
                                }
                                if (!isCancelled) {
                                    Button(
                                        onClick = { onCancelTask(task.taskId) },
                                        colors = ButtonDefaults.buttonColors(containerColor = MarvelRed, contentColor = PureWhite),
                                        shape = RoundedCornerShape(12.dp),
                                        modifier = Modifier
                                            .weight(1f)
                                            .defaultMinSize(minHeight = 44.dp)
                                            .semantics { contentDescription = "Stop or cancel task ${task.taskId}" },
                                    ) {
                                        Text("Stop Task")
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}
