package com.ajay.friday.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.ajay.friday.data.DecisionCardEntity
import com.ajay.friday.data.TaskEntity
import com.ajay.friday.theme.AmberDecision
import com.ajay.friday.theme.CyanActive
import com.ajay.friday.theme.RedStop
import com.ajay.friday.theme.SlateSurface
import com.ajay.friday.theme.WarmWhite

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
            .padding(12.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        if (decisions.isNotEmpty()) {
            item {
                Text(
                    text = "[PENDING DECISIONS] Explicit owner confirmation required",
                    color = AmberDecision,
                    style = MaterialTheme.typography.titleMedium,
                )
            }
            items(decisions) { card ->
                val expired = nowMs > card.expiresUtc
                Card(
                    colors = CardDefaults.cardColors(containerColor = SlateSurface),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Column(
                        modifier = Modifier.padding(12.dp),
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        Text(
                            text = if (expired) "[EXPIRED DECISION] ${card.resourceName}" else "[APPROVAL] ${card.resourceName}",
                            color = AmberDecision,
                            style = MaterialTheme.typography.titleSmall,
                        )
                        Text("Change: ${card.changeSummary}")
                        Text("Destination: ${card.destination} (rev=${card.boundRevision})")
                        if (card.statusExplanation.isNotBlank()) {
                            Text(card.statusExplanation, color = CyanActive)
                        }
                        FlowRow(
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                            verticalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Button(
                                onClick = { onDecisionAction(card, true) },
                                modifier = Modifier
                                    .defaultMinSize(minHeight = 48.dp)
                                    .semantics { contentDescription = "Approve decision ${card.decisionId}" },
                            ) {
                                Text("Approve")
                            }
                            OutlinedButton(
                                onClick = { onDecisionAction(card, false) },
                                modifier = Modifier
                                    .defaultMinSize(minHeight = 48.dp)
                                    .semantics { contentDescription = "Decline decision ${card.decisionId}" },
                            ) {
                                Text("Decline")
                            }
                        }
                    }
                }
            }
        }

        item {
            Text(
                text = "Active & Recent Tasks",
                style = MaterialTheme.typography.titleMedium,
            )
        }
        items(tasks) { task ->
            Card(
                colors = CardDefaults.cardColors(containerColor = SlateSurface),
                modifier = Modifier.fillMaxWidth(),
            ) {
                Column(
                    modifier = Modifier.padding(12.dp),
                    verticalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    Text(
                        text = "${task.taskId} • ${task.operation} [${task.state.uppercase()}]",
                        color = CyanActive,
                        style = MaterialTheme.typography.titleSmall,
                    )
                    Text("Executor: ${task.executionLocation} (${task.selectedDevice})")
                    Text("Evidence: ${task.evidenceSummary}")
                    Text("Last Event: ${task.lastEvent}")
                    Text("Next: ${task.expectedNextStep} • Est: ${task.costEstimate}")
                    Button(
                        onClick = { onCancelTask(task.taskId) },
                        colors = ButtonDefaults.buttonColors(containerColor = RedStop, contentColor = WarmWhite),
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
