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
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.ajay.friday.data.DecisionCardEntity
import com.ajay.friday.data.TaskEntity
import com.ajay.friday.theme.AmberBg
import com.ajay.friday.theme.AmberPending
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
) {
    LazyColumn(
        modifier = Modifier
            .fillMaxSize()
            .padding(horizontal = 14.dp, vertical = 10.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        if (decisions.isNotEmpty()) {
            item {
                Text(
                    text = "[PENDING DECISIONS] Explicit owner approval",
                    color = AmberPending,
                    style = MaterialTheme.typography.titleMedium,
                )
            }
            items(decisions, key = { it.decisionId }) { card ->
                val expired = nowMs > card.expiresUtc
                Card(
                    colors = CardDefaults.cardColors(containerColor = PureWhite),
                    border = BorderStroke(1.5.dp, if (expired) MarvelRed.copy(alpha = 0.5f) else AmberPending.copy(alpha = 0.45f)),
                    elevation = CardDefaults.cardElevation(defaultElevation = 1.dp),
                    modifier = Modifier
                        .fillMaxWidth()
                        .animateContentSize(spring(stiffness = Spring.StiffnessMediumLow)),
                ) {
                    Column(
                        modifier = Modifier.padding(14.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Surface(
                            color = if (expired) MarvelSoftRed else AmberBg,
                            shape = RoundedCornerShape(999.dp),
                        ) {
                            Text(
                                text = if (expired) "[EXPIRED DECISION] ${card.resourceName}" else "[APPROVAL] ${card.resourceName}",
                                color = if (expired) MarvelDarkRed else AmberPending,
                                style = MaterialTheme.typography.labelMedium,
                                modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp),
                            )
                        }
                        Text("Change: ${card.changeSummary}", color = InkBlack, style = MaterialTheme.typography.bodyLarge)
                        Text("Destination: ${card.destination} (rev=${card.boundRevision})", color = InkMuted, style = MaterialTheme.typography.bodyMedium)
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
                                modifier = Modifier
                                    .defaultMinSize(minHeight = 48.dp)
                                    .semantics { contentDescription = "Approve decision ${card.decisionId}" },
                            ) {
                                Text("Approve")
                            }
                            OutlinedButton(
                                onClick = { onDecisionAction(card, false) },
                                border = BorderStroke(1.dp, InkMuted),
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
            Text(
                text = "Active & Recent Tasks",
                color = InkBlack,
                style = MaterialTheme.typography.titleMedium,
            )
        }
        items(tasks, key = { it.taskId }) { task ->
            Card(
                colors = CardDefaults.cardColors(containerColor = PureWhite),
                border = BorderStroke(1.dp, HairlineBorder),
                elevation = CardDefaults.cardElevation(defaultElevation = 1.dp),
                modifier = Modifier
                    .fillMaxWidth()
                    .animateContentSize(spring(stiffness = Spring.StiffnessMediumLow)),
            ) {
                Column(
                    modifier = Modifier.padding(14.dp),
                    verticalArrangement = Arrangement.spacedBy(6.dp),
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
                        )
                        Spacer(Modifier.width(8.dp))
                        Surface(color = MarvelSoftRed, shape = RoundedCornerShape(999.dp)) {
                            Text(
                                text = task.state.uppercase(),
                                color = MarvelDarkRed,
                                style = MaterialTheme.typography.labelMedium,
                                modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp),
                            )
                        }
                    }
                    Text("Executor: ${task.executionLocation} (${task.selectedDevice})", color = InkMuted, style = MaterialTheme.typography.bodyMedium)
                    Text("Evidence: ${task.evidenceSummary}", color = InkBlack, style = MaterialTheme.typography.bodyMedium)
                    Text("Last Event: ${task.lastEvent}", color = InkMuted, style = MaterialTheme.typography.bodyMedium)
                    Text("Next: ${task.expectedNextStep} • Est: ${task.costEstimate}", color = InkMuted, style = MaterialTheme.typography.bodyMedium)
                    Button(
                        onClick = { onCancelTask(task.taskId) },
                        colors = ButtonDefaults.buttonColors(containerColor = MarvelRed, contentColor = PureWhite),
                        modifier = Modifier
                            .defaultMinSize(minHeight = 48.dp)
                            .fillMaxWidth()
                            .semantics { contentDescription = "Stop or cancel task ${task.taskId}" },
                    ) {
                        Text("[STOP] Cancel Task ${task.taskId}")
                    }
                }
            }
        }
    }
}
