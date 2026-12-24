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
import com.ajay.friday.data.DeviceEntity
import com.ajay.friday.theme.AmberBg
import com.ajay.friday.theme.AmberPending
import com.ajay.friday.theme.EmeraldGreen
import com.ajay.friday.theme.EmeraldSoft
import com.ajay.friday.theme.HairlineBorder
import com.ajay.friday.theme.InkBlack
import com.ajay.friday.theme.InkMuted
import com.ajay.friday.theme.MarvelDarkRed
import com.ajay.friday.theme.MarvelRed
import com.ajay.friday.theme.PureWhite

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
            .padding(horizontal = 14.dp, vertical = 10.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        item {
            Text(
                text = "Paired Devices & Presence",
                color = InkBlack,
                style = MaterialTheme.typography.titleMedium,
            )
        }
        items(devices, key = { it.deviceId }) { dev ->
            val connected = dev.presenceStatus == "connected"
            val needsChoice = !dev.remoteReady || !connected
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
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(
                            text = dev.displayName,
                            color = InkBlack,
                            style = MaterialTheme.typography.titleSmall,
                        )
                        Surface(
                            color = if (connected) EmeraldSoft else AmberBg,
                            shape = RoundedCornerShape(999.dp),
                        ) {
                            Text(
                                text = dev.lastSeenAgoLabel,
                                color = if (connected) EmeraldGreen else AmberPending,
                                style = MaterialTheme.typography.labelMedium,
                                modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp),
                            )
                        }
                    }
                    Text("Presence: ${dev.presenceStatus} • Mode: ${dev.mode} • Rev: ${dev.accessRevision}", color = InkMuted, style = MaterialTheme.typography.bodyMedium)
                    Text("Capability: ${dev.lastConfirmedCapability}", color = InkBlack, style = MaterialTheme.typography.bodyMedium)
                    Text("Origin: ${dev.permissionOrigin}", color = InkMuted, style = MaterialTheme.typography.bodyMedium)
                    if (dev.waitingReason.isNotBlank()) {
                        Text("Constraint: ${dev.waitingReason}", color = MarvelDarkRed, style = MaterialTheme.typography.labelLarge)
                    }

                    FlowRow(
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        if (needsChoice) {
                            OutlinedButton(
                                onClick = { onRequestAccess(dev.deviceId) },
                                border = BorderStroke(1.dp, HairlineBorder),
                                modifier = Modifier.defaultMinSize(minHeight = 48.dp),
                            ) {
                                Text("Request access", color = InkBlack)
                            }
                            Button(
                                onClick = { onSwitchToCloud(dev.deviceId) },
                                colors = ButtonDefaults.buttonColors(containerColor = MarvelRed, contentColor = PureWhite),
                                modifier = Modifier.defaultMinSize(minHeight = 48.dp),
                            ) {
                                Text("Switch to cloud workspace")
                            }
                            OutlinedButton(
                                onClick = { onWaitForDevice(dev.deviceId) },
                                border = BorderStroke(1.dp, HairlineBorder),
                                modifier = Modifier.defaultMinSize(minHeight = 48.dp),
                            ) {
                                Text("Wait", color = InkBlack)
                            }
                        }
                        Button(
                            onClick = { onRevokeDevice(dev.deviceId) },
                            colors = ButtonDefaults.buttonColors(containerColor = MarvelDarkRed, contentColor = PureWhite),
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
