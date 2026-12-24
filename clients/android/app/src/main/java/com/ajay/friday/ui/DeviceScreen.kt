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
import com.ajay.friday.data.DeviceEntity
import com.ajay.friday.theme.AmberDecision
import com.ajay.friday.theme.CyanActive
import com.ajay.friday.theme.RedStop
import com.ajay.friday.theme.SlateSurface
import com.ajay.friday.theme.WarmWhite

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun DeviceScreen(
    devices: List<DeviceEntity>,
    onRequestAccess: (String) -> Unit,
    onSwitchToCloud: (String) -> Unit,
    onWaitForDevice: (String) -> Unit,
    onRevokeDevice: (String) -> Unit,
) {
    LazyColumn(
        modifier = Modifier
            .fillMaxSize()
            .padding(12.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        item {
            Text(
                text = "Paired Devices & Presence",
                style = MaterialTheme.typography.titleMedium,
            )
        }
        items(devices) { dev ->
            val needsChoice = !dev.remoteReady || dev.presenceStatus != "connected"
            Card(
                colors = CardDefaults.cardColors(containerColor = SlateSurface),
                modifier = Modifier.fillMaxWidth(),
            ) {
                Column(
                    modifier = Modifier.padding(12.dp),
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Text(
                        text = "${dev.displayName} • ${dev.lastSeenAgoLabel}",
                        color = if (dev.presenceStatus == "connected") CyanActive else AmberDecision,
                        style = MaterialTheme.typography.titleSmall,
                    )
                    Text("Presence: ${dev.presenceStatus} | Mode: ${dev.mode} | Rev: ${dev.accessRevision}")
                    Text("Capability: ${dev.lastConfirmedCapability}")
                    Text("Permission Origin: ${dev.permissionOrigin}")
                    if (dev.waitingReason.isNotBlank()) {
                        Text("Constraint: ${dev.waitingReason}", color = AmberDecision)
                    }

                    FlowRow(
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        if (needsChoice) {
                            OutlinedButton(
                                onClick = { onRequestAccess(dev.deviceId) },
                                modifier = Modifier.defaultMinSize(minHeight = 48.dp),
                            ) {
                                Text("Request access")
                            }
                            Button(
                                onClick = { onSwitchToCloud(dev.deviceId) },
                                modifier = Modifier.defaultMinSize(minHeight = 48.dp),
                            ) {
                                Text("Switch to cloud workspace")
                            }
                            OutlinedButton(
                                onClick = { onWaitForDevice(dev.deviceId) },
                                modifier = Modifier.defaultMinSize(minHeight = 48.dp),
                            ) {
                                Text("Wait")
                            }
                        }
                        Button(
                            onClick = { onRevokeDevice(dev.deviceId) },
                            colors = ButtonDefaults.buttonColors(containerColor = RedStop, contentColor = WarmWhite),
                            modifier = Modifier
                                .defaultMinSize(minHeight = 48.dp)
                                .semantics { contentDescription = "Revoke ${dev.displayName}" },
                        ) {
                            Text("Revoke")
                        }
                    }
                }
            }
        }
    }
}
