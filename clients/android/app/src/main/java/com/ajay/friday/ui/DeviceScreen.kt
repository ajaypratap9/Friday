package com.ajay.friday.ui

import androidx.compose.animation.animateContentSize
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.spring
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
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
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Cloud
import androidx.compose.material.icons.rounded.Computer
import androidx.compose.material.icons.rounded.PhoneAndroid
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.ajay.friday.data.DeviceEntity
import com.ajay.friday.devices.CapabilityEntry
import com.ajay.friday.devices.ContactCandidate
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
fun DeviceScreen(
    devices: List<DeviceEntity>,
    activeDeviceId: String,
    onRefreshDevices: () -> Unit,
    onOpenDeviceDetail: (DeviceEntity) -> Unit = {},
    onSelectDevice: (String) -> Unit,
    onRevokeDevice: (String) -> Unit,
    capabilities: List<CapabilityEntry> = emptyList(),
    utilityStatus: String = "",
    disambiguationChoices: List<ContactCandidate> = emptyList(),
    onRecheckCapabilities: () -> Unit = {},
    onCheckMicAnswer: () -> Unit = {},
    onDraftAmbiguousContact: () -> Unit = {},
    onPickContactCandidate: (ContactCandidate) -> Unit = {},
    onConnectEarbuds: () -> Unit = {},
    onCheckLocalHotspot: () -> Unit = {},
) {
    LazyColumn(
        modifier = Modifier
            .fillMaxSize()
            .padding(horizontal = 16.dp, vertical = 12.dp)
            .semantics { contentDescription = "Devices and utility controls list" },
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        item {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = "Connected Devices",
                    color = InkBlack,
                    style = MaterialTheme.typography.titleMedium,
                    fontWeight = FontWeight.Bold,
                )
                IconButton(
                    onClick = onRefreshDevices,
                    modifier = Modifier.semantics { contentDescription = "Refresh connected devices" },
                ) {
                    Icon(Icons.Rounded.Refresh, contentDescription = null, tint = MarvelRed)
                }
            }
        }

        if (devices.isEmpty()) {
            item {
                Surface(
                    color = PureWhite,
                    shape = RoundedCornerShape(16.dp),
                    border = BorderStroke(1.dp, HairlineBorder),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Text(
                        text = "No paired devices found yet.",
                        color = InkMuted,
                        style = MaterialTheme.typography.bodyMedium,
                        modifier = Modifier.padding(16.dp),
                    )
                }
            }
        } else {
            items(devices, key = { it.deviceId }) { dev ->
                val connected = dev.presenceStatus == "connected"
                val isSelected = dev.deviceId == activeDeviceId
                val icon = when {
                    dev.platform.contains("linux", true) || dev.platform.contains("win", true) -> Icons.Rounded.Computer
                    dev.platform.contains("android", true) || dev.platform.contains("ios", true) -> Icons.Rounded.PhoneAndroid
                    else -> Icons.Rounded.Cloud
                }

                Surface(
                    color = PureWhite,
                    shape = RoundedCornerShape(16.dp),
                    border = BorderStroke(1.dp, if (isSelected) MarvelRed else HairlineBorder),
                    modifier = Modifier
                        .fillMaxWidth()
                        .clickable { onOpenDeviceDetail(dev) }
                        .animateContentSize(spring(stiffness = Spring.StiffnessMediumLow)),
                ) {
                    Column(
                        modifier = Modifier.padding(16.dp),
                        verticalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(12.dp),
                        ) {
                            Box(
                                modifier = Modifier
                                    .size(40.dp)
                                    .clip(CircleShape)
                                    .background(if (connected) EmeraldSoft else MarvelSoftRed),
                                contentAlignment = Alignment.Center,
                            ) {
                                Icon(
                                    imageVector = icon,
                                    contentDescription = null,
                                    tint = if (connected) EmeraldGreen else MarvelRed,
                                    modifier = Modifier.size(20.dp),
                                )
                            }
                            Column(Modifier.weight(1f)) {
                                Text(dev.displayName, color = InkBlack, style = MaterialTheme.typography.titleSmall)
                                Text(
                                    text = "${dev.platform} • ${dev.lastSeenAgoLabel}",
                                    color = InkMuted,
                                    style = MaterialTheme.typography.bodyMedium,
                                )
                            }
                            Surface(
                                color = if (connected) EmeraldSoft else AmberBg,
                                shape = RoundedCornerShape(999.dp),
                            ) {
                                Text(
                                    text = if (connected) "Online" else "Standby",
                                    color = if (connected) EmeraldGreen else AmberPending,
                                    style = MaterialTheme.typography.labelMedium,
                                    modifier = Modifier.padding(horizontal = 10.dp, vertical = 3.dp),
                                )
                            }
                        }

                        FlowRow(
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                            verticalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            Button(
                                onClick = { onSelectDevice(dev.deviceId) },
                                colors = ButtonDefaults.buttonColors(
                                    containerColor = if (isSelected) InkBlack else MarvelRed,
                                    contentColor = PureWhite,
                                ),
                                shape = RoundedCornerShape(12.dp),
                                modifier = Modifier.defaultMinSize(minHeight = 44.dp),
                            ) {
                                Text(if (isSelected) "Active" else "Use in Chat")
                            }
                            OutlinedButton(
                                onClick = { onRevokeDevice(dev.deviceId) },
                                border = BorderStroke(1.dp, HairlineBorder),
                                shape = RoundedCornerShape(12.dp),
                                modifier = Modifier
                                    .defaultMinSize(minHeight = 44.dp)
                                    .semantics { contentDescription = "Revoke ${dev.displayName}" },
                            ) {
                                Text("Revoke", color = MarvelDarkRed)
                            }
                        }
                    }
                }
            }
        }

        item {
            Surface(
                color = PureWhite,
                shape = RoundedCornerShape(16.dp),
                border = BorderStroke(1.dp, HairlineBorder),
                modifier = Modifier.fillMaxWidth(),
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
                            text = "Permissions & Utilities",
                            color = InkBlack,
                            style = MaterialTheme.typography.titleSmall,
                            fontWeight = FontWeight.Bold,
                        )
                        val grantedCount = capabilities.count { it.granted }
                        Surface(color = MarvelSoftRed, shape = RoundedCornerShape(999.dp)) {
                            Text(
                                text = "$grantedCount/${capabilities.size} granted",
                                color = MarvelDarkRed,
                                style = MaterialTheme.typography.labelMedium,
                                modifier = Modifier.padding(horizontal = 10.dp, vertical = 3.dp),
                            )
                        }
                    }

                    if (utilityStatus.isNotBlank()) {
                        Text(utilityStatus, color = InkBlack, style = MaterialTheme.typography.bodyMedium)
                    }

                    FlowRow(
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        OutlinedButton(
                            onClick = onRecheckCapabilities,
                            border = BorderStroke(1.dp, HairlineBorder),
                            shape = RoundedCornerShape(12.dp),
                            modifier = Modifier
                                .defaultMinSize(minHeight = 44.dp)
                                .semantics { contentDescription = "Recheck and sync capabilities" },
                        ) {
                            Text("Sync Caps", color = InkBlack)
                        }
                        OutlinedButton(
                            onClick = onCheckMicAnswer,
                            border = BorderStroke(1.dp, HairlineBorder),
                            shape = RoundedCornerShape(12.dp),
                            modifier = Modifier
                                .defaultMinSize(minHeight = 44.dp)
                                .semantics { contentDescription = "Check microphone answer gate" },
                        ) {
                            Text("Mic Answer", color = InkBlack)
                        }
                        OutlinedButton(
                            onClick = onDraftAmbiguousContact,
                            border = BorderStroke(1.dp, HairlineBorder),
                            shape = RoundedCornerShape(12.dp),
                            modifier = Modifier
                                .defaultMinSize(minHeight = 44.dp)
                                .semantics { contentDescription = "Draft contact with disambiguation" },
                        ) {
                            Text("Draft Contact", color = InkBlack)
                        }
                        OutlinedButton(
                            onClick = onConnectEarbuds,
                            border = BorderStroke(1.dp, HairlineBorder),
                            shape = RoundedCornerShape(12.dp),
                            modifier = Modifier
                                .defaultMinSize(minHeight = 44.dp)
                                .semantics { contentDescription = "Connect earbuds or open picker" },
                        ) {
                            Text("Earbuds", color = InkBlack)
                        }
                        OutlinedButton(
                            onClick = onCheckLocalHotspot,
                            border = BorderStroke(1.dp, HairlineBorder),
                            shape = RoundedCornerShape(12.dp),
                            modifier = Modifier
                                .defaultMinSize(minHeight = 44.dp)
                                .semantics { contentDescription = "Inspect hotspot and tethering status" },
                        ) {
                            Text("Hotspot", color = InkBlack)
                        }
                    }
                }
            }
        }

        if (disambiguationChoices.isNotEmpty()) {
            item {
                Surface(
                    color = AmberBg,
                    shape = RoundedCornerShape(14.dp),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                        Text(
                            "Choose recipient (${disambiguationChoices.size} matches):",
                            color = AmberPending,
                            style = MaterialTheme.typography.labelLarge,
                        )
                        disambiguationChoices.forEach { c ->
                            OutlinedButton(
                                onClick = { onPickContactCandidate(c) },
                                border = BorderStroke(1.dp, HairlineBorder),
                                shape = RoundedCornerShape(10.dp),
                                modifier = Modifier.fillMaxWidth(),
                            ) {
                                Text("${c.displayName} (${c.phoneOrHandle})", color = InkBlack)
                            }
                        }
                    }
                }
            }
        }

        if (capabilities.isNotEmpty()) {
            item {
                Surface(
                    color = PureWhite,
                    shape = RoundedCornerShape(14.dp),
                    border = BorderStroke(1.dp, HairlineBorder),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    FlowRow(
                        modifier = Modifier.padding(12.dp),
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        capabilities.forEach { cap ->
                            Surface(
                                color = if (cap.granted) EmeraldSoft else AmberBg,
                                shape = RoundedCornerShape(999.dp),
                            ) {
                                Text(
                                    text = "${cap.label}: ${cap.observedState}",
                                    color = if (cap.granted) EmeraldGreen else AmberPending,
                                    style = MaterialTheme.typography.labelSmall,
                                    modifier = Modifier.padding(horizontal = 8.dp, vertical = 4.dp),
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}
