package com.ajay.friday.ui

import android.content.Intent
import android.net.Uri
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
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
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material.icons.rounded.GpsFixed
import androidx.compose.material.icons.rounded.LocationOn
import androidx.compose.material.icons.rounded.Map
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Tune
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.PrimaryScrollableTabRow
import androidx.compose.material3.Surface
import androidx.compose.material3.Tab
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.unit.dp
import com.ajay.friday.data.DeviceEntity
import com.ajay.friday.sync.RemoteDeviceTelemetryReport
import com.ajay.friday.theme.AmberBg
import com.ajay.friday.theme.AmberPending
import com.ajay.friday.theme.CanvasOffWhite
import com.ajay.friday.theme.EmeraldGreen
import com.ajay.friday.theme.EmeraldSoft
import com.ajay.friday.theme.HairlineBorder
import com.ajay.friday.theme.InkBlack
import com.ajay.friday.theme.InkMuted
import com.ajay.friday.theme.MarvelDarkRed
import com.ajay.friday.theme.MarvelRed
import com.ajay.friday.theme.MarvelSoftRed
import com.ajay.friday.theme.PureWhite
import org.json.JSONArray
import org.json.JSONObject
import java.text.DateFormat
import java.util.Date

@OptIn(ExperimentalLayoutApi::class, ExperimentalMaterial3Api::class)
@Composable
fun DeviceDetailScreen(
    device: DeviceEntity,
    report: RemoteDeviceTelemetryReport?,
    commandFeedback: String = "",
    isLoading: Boolean,
    errorText: String,
    isActiveChatTarget: Boolean,
    onBack: () -> Unit,
    onRefresh: () -> Unit,
    onSendUtilityCommand: (String) -> Unit = {},
    onUseInChat: (String) -> Unit,
    onRevoke: (String) -> Unit,
) {
    val context = LocalContext.current
    val liveDev = report?.device ?: device
    val connected = liveDev.presenceStatus == "connected"
    val capsList = remember(liveDev.lastConfirmedCapability) {
        runCatching {
            val arr = JSONArray(liveDev.lastConfirmedCapability)
            List(arr.length()) { idx -> arr.optString(idx) }.filter { it.isNotBlank() && it.lowercase() !in setOf("gallery", "contacts", "notifications") }
        }.getOrDefault(emptyList())
    }
    val telemetryMap = remember(report) {
        report?.telemetry.orEmpty().associateBy { it.category }
    }
    var selectedTab by remember { mutableIntStateOf(0) }

    val tabTitles = listOf("Controls", "Location")

    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(CanvasOffWhite),
    ) {
        // Header row
        Surface(color = PureWhite, modifier = Modifier.fillMaxWidth()) {
            Column(modifier = Modifier.statusBarsPadding()) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 10.dp, vertical = 10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    IconButton(onClick = onBack) {
                        Icon(Icons.AutoMirrored.Rounded.ArrowBack, contentDescription = "Back to devices", tint = InkBlack)
                    }
                    Column(Modifier.weight(1f)) {
                        Text(
                            text = liveDev.displayName,
                            color = InkBlack,
                            style = MaterialTheme.typography.titleMedium,
                            fontWeight = FontWeight.Bold,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                        Text(
                            text = "${liveDev.platform} • ${liveDev.deviceId}",
                            color = InkMuted,
                            style = MaterialTheme.typography.labelMedium,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                    Surface(
                        color = if (connected) EmeraldSoft else AmberBg,
                        shape = RoundedCornerShape(999.dp),
                    ) {
                        Text(
                            text = if (connected) "Online" else liveDev.presenceStatus,
                            color = if (connected) EmeraldGreen else AmberPending,
                            style = MaterialTheme.typography.labelMedium,
                            modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp),
                        )
                    }
                    IconButton(onClick = onRefresh) {
                        Icon(Icons.Rounded.Refresh, contentDescription = "Refresh telemetry", tint = MarvelRed)
                    }
                }

                PrimaryScrollableTabRow(
                    selectedTabIndex = selectedTab,
                    containerColor = PureWhite,
                    contentColor = MarvelRed,
                    edgePadding = 12.dp,
                ) {
                    tabTitles.forEachIndexed { idx, label ->
                        Tab(
                            selected = selectedTab == idx,
                            onClick = { selectedTab = idx },
                            text = {
                                Text(
                                    text = label,
                                    color = if (selectedTab == idx) MarvelRed else InkMuted,
                                    fontWeight = if (selectedTab == idx) FontWeight.Bold else FontWeight.Medium,
                                )
                            },
                        )
                    }
                }
            }
        }

        if (isLoading) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 16.dp, vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                CircularProgressIndicator(modifier = Modifier.size(16.dp), strokeWidth = 2.dp, color = MarvelRed)
                Text("Syncing live device telemetry...", color = InkMuted, style = MaterialTheme.typography.labelMedium)
            }
        }
        if (errorText.isNotBlank()) {
            Surface(
                color = MarvelSoftRed,
                shape = RoundedCornerShape(12.dp),
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 16.dp, vertical = 6.dp),
            ) {
                Text(errorText, color = MarvelDarkRed, style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(12.dp))
            }
        }
        if (commandFeedback.isNotBlank()) {
            Surface(
                color = EmeraldSoft,
                shape = RoundedCornerShape(12.dp),
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 16.dp, vertical = 6.dp),
            ) {
                Text(commandFeedback, color = EmeraldGreen, style = MaterialTheme.typography.labelMedium, modifier = Modifier.padding(12.dp))
            }
        }

        when (selectedTab) {
            0 -> DeviceControlsTab(
                liveDev = liveDev,
                capsList = capsList,
                isActiveChatTarget = isActiveChatTarget,
                onSendUtilityCommand = onSendUtilityCommand,
                onUseInChat = { onUseInChat(liveDev.deviceId) },
                onRevoke = { onRevoke(liveDev.deviceId) },
            )
            1 -> DeviceLocationTab(
                locationJson = telemetryMap["location"]?.payloadJson,
                granted = telemetryMap["location"]?.granted == true,
                onPingLocation = {
                    onSendUtilityCommand("location_ping")
                },
                onOpenMaps = { lat, lon ->
                    runCatching {
                        val uri = Uri.parse("geo:$lat,$lon?q=$lat,$lon(${Uri.encode(liveDev.displayName)})")
                        context.startActivity(Intent(Intent.ACTION_VIEW, uri).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
                    }
                },
            )
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun DeviceControlsTab(
    liveDev: DeviceEntity,
    capsList: List<String>,
    isActiveChatTarget: Boolean,
    onSendUtilityCommand: (String) -> Unit,
    onUseInChat: () -> Unit,
    onRevoke: () -> Unit,
) {
    LazyColumn(
        modifier = Modifier
            .fillMaxSize()
            .padding(horizontal = 16.dp, vertical = 12.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        item {
            Surface(
                color = PureWhite,
                shape = RoundedCornerShape(16.dp),
                border = BorderStroke(1.dp, HairlineBorder),
                modifier = Modifier.fillMaxWidth(),
            ) {
                Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Icon(Icons.Rounded.Tune, contentDescription = null, tint = MarvelRed, modifier = Modifier.size(18.dp))
                        Text("Device Actions", color = InkBlack, style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.Bold)
                    }
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        Button(
                            onClick = onUseInChat,
                            colors = ButtonDefaults.buttonColors(
                                containerColor = if (isActiveChatTarget) InkBlack else MarvelRed,
                                contentColor = PureWhite,
                            ),
                            shape = RoundedCornerShape(12.dp),
                            modifier = Modifier.defaultMinSize(minHeight = 42.dp),
                        ) {
                            Text(if (isActiveChatTarget) "Active Target" else "Use in Chat")
                        }
                        OutlinedButton(
                            onClick = onRevoke,
                            border = BorderStroke(1.dp, HairlineBorder),
                            shape = RoundedCornerShape(12.dp),
                            modifier = Modifier.defaultMinSize(minHeight = 42.dp),
                        ) {
                            Text("Revoke", color = MarvelDarkRed)
                        }
                    }
                    if (capsList.isNotEmpty()) {
                        Text("Permitted Capabilities", color = InkMuted, style = MaterialTheme.typography.labelMedium)
                        FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                            capsList.forEach { cap ->
                                Surface(color = EmeraldSoft, shape = RoundedCornerShape(999.dp)) {
                                    Text(cap, color = EmeraldGreen, style = MaterialTheme.typography.labelSmall, modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp))
                                }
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
                Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    Text("Remote Utility Controls", color = InkBlack, style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.Bold)
                    Text("Queue live commands executed when the device checks in:", color = InkMuted, style = MaterialTheme.typography.bodySmall)
                    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        UtilityButton("Refresh Telemetry") { onSendUtilityCommand("refresh_telemetry") }
                        UtilityButton("Ping Live Location") { onSendUtilityCommand("location_ping") }
                        UtilityButton("Ring / Find Device") { onSendUtilityCommand("ring_alert") }
                        UtilityButton("Check Mic Status") { onSendUtilityCommand("check_mic") }
                        UtilityButton("Audio Route Check") { onSendUtilityCommand("check_audio_route") }
                    }
                }
            }
        }
    }
}

@Composable
private fun UtilityButton(label: String, onClick: () -> Unit) {
    OutlinedButton(
        onClick = onClick,
        border = BorderStroke(1.dp, HairlineBorder),
        shape = RoundedCornerShape(12.dp),
        modifier = Modifier.defaultMinSize(minHeight = 40.dp),
    ) {
        Text(label, color = InkBlack, style = MaterialTheme.typography.labelLarge)
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun DeviceLocationTab(
    locationJson: String?,
    granted: Boolean,
    onPingLocation: () -> Unit,
    onOpenMaps: (Double, Double) -> Unit,
) {
    val obj = remember(locationJson) { runCatching { JSONObject(locationJson.orEmpty()) }.getOrNull() ?: JSONObject() }
    val now by androidx.compose.runtime.produceState(System.currentTimeMillis(), locationJson) {
        while (true) {
            value = System.currentTimeMillis()
            kotlinx.coroutines.delay(1000)
        }
    }
    val age = now - obj.optLong("timestamp", 0L)
    val expires = obj.optLong("expires_utc", 0L)
    val hasFix = granted && age in -5000L..59999L && now < expires && obj.has("lat") && obj.has("lon")
    val lat = obj.optDouble("lat", 0.0)
    val lon = obj.optDouble("lon", 0.0)

    LazyColumn(
        modifier = Modifier
            .fillMaxSize()
            .padding(horizontal = 16.dp, vertical = 12.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        item {
            Surface(
                color = PureWhite,
                shape = RoundedCornerShape(16.dp),
                border = BorderStroke(1.dp, HairlineBorder),
                modifier = Modifier.fillMaxWidth(),
            ) {
                Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Icon(Icons.Rounded.LocationOn, contentDescription = null, tint = MarvelRed, modifier = Modifier.size(20.dp))
                        Text("Live Location", color = InkBlack, style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.Bold)
                    }
                    if (hasFix) {
                        Text("${age.coerceAtLeast(0L) / 1000}s ago · Expires in ${(expires - now) / 1000}s")
                        Text("Latitude: $lat", color = InkBlack, style = MaterialTheme.typography.bodyLarge)
                        Text("Longitude: $lon", color = InkBlack, style = MaterialTheme.typography.bodyLarge)
                        Text(
                            text = "Provider: ${obj.optString("provider", "gps")} • Accuracy ±${obj.optDouble("accuracy_m", 0.0).toInt()}m",
                            color = InkMuted,
                            style = MaterialTheme.typography.bodySmall,
                        )
                        val ts = obj.optLong("timestamp", 0L)
                        if (ts > 0L) {
                            Text(
                                text = "Updated: ${DateFormat.getDateTimeInstance().format(Date(ts))}",
                                color = InkMuted,
                                style = MaterialTheme.typography.labelSmall,
                            )
                        }
                    } else {
                        Text(
                            text = obj.optString("status", "No active location share"),
                            color = InkMuted,
                            style = MaterialTheme.typography.bodyMedium,
                        )
                    }

                    HorizontalDivider(color = HairlineBorder)

                    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        Button(
                            onClick = onPingLocation,
                            colors = ButtonDefaults.buttonColors(containerColor = MarvelRed, contentColor = PureWhite),
                            shape = RoundedCornerShape(12.dp),
                            modifier = Modifier.defaultMinSize(minHeight = 42.dp),
                        ) {
                            Icon(Icons.Rounded.GpsFixed, contentDescription = null, modifier = Modifier.size(16.dp))
                            Spacer(Modifier.width(6.dp))
                            Text("Ping Location")
                        }
                        if (hasFix) {
                            OutlinedButton(
                                onClick = { onOpenMaps(lat, lon) },
                                border = BorderStroke(1.dp, MarvelRed),
                                shape = RoundedCornerShape(12.dp),
                                modifier = Modifier.defaultMinSize(minHeight = 42.dp),
                            ) {
                                Icon(Icons.Rounded.Map, contentDescription = null, tint = MarvelRed, modifier = Modifier.size(16.dp))
                                Spacer(Modifier.width(6.dp))
                                Text("Open in Maps", color = MarvelRed)
                            }
                        }
                    }
                }
            }
        }
    }
}
