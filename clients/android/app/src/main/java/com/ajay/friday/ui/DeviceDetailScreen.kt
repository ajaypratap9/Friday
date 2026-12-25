package com.ajay.friday.ui

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material.icons.rounded.Contacts
import androidx.compose.material.icons.rounded.Info
import androidx.compose.material.icons.rounded.LocationOn
import androidx.compose.material.icons.rounded.Notifications
import androidx.compose.material.icons.rounded.PhotoLibrary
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
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.ajay.friday.data.DeviceEntity
import com.ajay.friday.sync.RemoteDeviceTelemetryReport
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
import org.json.JSONArray
import org.json.JSONObject

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun DeviceDetailScreen(
    device: DeviceEntity,
    report: RemoteDeviceTelemetryReport?,
    isLoading: Boolean,
    errorText: String,
    isActiveChatTarget: Boolean,
    onBack: () -> Unit,
    onRefresh: () -> Unit,
    onUseInChat: (String) -> Unit,
    onRevoke: (String) -> Unit,
) {
    val liveDev = report?.device ?: device
    val connected = liveDev.presenceStatus == "connected"
    val capsList = remember(liveDev.lastConfirmedCapability) {
        runCatching {
            val arr = JSONArray(liveDev.lastConfirmedCapability)
            List(arr.length()) { idx -> arr.optString(idx) }.filter { it.isNotBlank() }
        }.getOrDefault(emptyList())
    }

    LazyColumn(
        modifier = Modifier
            .fillMaxSize()
            .padding(horizontal = 16.dp, vertical = 12.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        item {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                IconButton(onClick = onBack) {
                    Icon(Icons.AutoMirrored.Rounded.ArrowBack, contentDescription = "Back to devices", tint = InkBlack)
                }
                Column(Modifier.weight(1f)) {
                    Text(liveDev.displayName, color = InkBlack, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold)
                    Text("${liveDev.platform} • ${liveDev.deviceId}", color = InkMuted, style = MaterialTheme.typography.labelMedium)
                }
                IconButton(onClick = onRefresh) {
                    Icon(Icons.Rounded.Refresh, contentDescription = "Refresh telemetry", tint = MarvelRed)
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
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text("Status", color = InkBlack, style = MaterialTheme.typography.titleSmall)
                        Surface(
                            color = if (connected) EmeraldSoft else AmberBg,
                            shape = RoundedCornerShape(999.dp),
                        ) {
                            Text(
                                text = if (connected) "Online (${liveDev.mode})" else liveDev.presenceStatus,
                                color = if (connected) EmeraldGreen else AmberPending,
                                style = MaterialTheme.typography.labelMedium,
                                modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp),
                            )
                        }
                    }

                    if (capsList.isNotEmpty()) {
                        Text("Permitted Capabilities", color = InkMuted, style = MaterialTheme.typography.labelMedium)
                        FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                            capsList.forEach { cap ->
                                Surface(color = EmeraldSoft, shape = RoundedCornerShape(999.dp)) {
                                    Text(
                                        text = cap,
                                        color = EmeraldGreen,
                                        style = MaterialTheme.typography.labelSmall,
                                        modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp),
                                    )
                                }
                            }
                        }
                    }

                    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        Button(
                            onClick = { onUseInChat(liveDev.deviceId) },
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
                            onClick = { onRevoke(liveDev.deviceId) },
                            border = BorderStroke(1.dp, HairlineBorder),
                            shape = RoundedCornerShape(12.dp),
                            modifier = Modifier.defaultMinSize(minHeight = 42.dp),
                        ) {
                            Text("Revoke", color = MarvelDarkRed)
                        }
                    }
                }
            }
        }

        if (isLoading) {
            item {
                Text("Loading permitted telemetry...", color = InkMuted, style = MaterialTheme.typography.bodyMedium)
            }
        }
        if (errorText.isNotBlank()) {
            item {
                Surface(color = MarvelSoftRed, shape = RoundedCornerShape(12.dp), modifier = Modifier.fillMaxWidth()) {
                    Text(errorText, color = MarvelDarkRed, style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(12.dp))
                }
            }
        }

        val entries = report?.telemetry.orEmpty()
        if (!isLoading && entries.isEmpty()) {
            item {
                Surface(
                    color = PureWhite,
                    shape = RoundedCornerShape(16.dp),
                    border = BorderStroke(1.dp, HairlineBorder),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Text(
                        text = "No telemetry synced yet from this device. Once the device signs in and grants permissions, its synced info appears here.",
                        color = InkMuted,
                        style = MaterialTheme.typography.bodyMedium,
                        modifier = Modifier.padding(16.dp),
                    )
                }
            }
        } else {
            items(entries, key = { it.category }) { entry ->
                val obj = remember(entry.payloadJson) {
                    runCatching { JSONObject(entry.payloadJson) }.getOrNull() ?: JSONObject()
                }
                val icon = when (entry.category) {
                    "location" -> Icons.Rounded.LocationOn
                    "contacts" -> Icons.Rounded.Contacts
                    "notifications" -> Icons.Rounded.Notifications
                    "gallery" -> Icons.Rounded.PhotoLibrary
                    else -> Icons.Rounded.Info
                }
                Surface(
                    color = PureWhite,
                    shape = RoundedCornerShape(16.dp),
                    border = BorderStroke(1.dp, HairlineBorder),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                Icon(icon, contentDescription = null, tint = MarvelRed, modifier = Modifier.size(18.dp))
                                Text(
                                    text = entry.category.replaceFirstChar { it.uppercase() },
                                    color = InkBlack,
                                    style = MaterialTheme.typography.titleSmall,
                                    fontWeight = FontWeight.Bold,
                                )
                            }
                            Surface(
                                color = if (entry.granted) EmeraldSoft else MarvelSoftRed,
                                shape = RoundedCornerShape(999.dp),
                            ) {
                                Text(
                                    text = if (entry.granted) "Granted" else "Not granted",
                                    color = if (entry.granted) EmeraldGreen else MarvelDarkRed,
                                    style = MaterialTheme.typography.labelSmall,
                                    modifier = Modifier.padding(horizontal = 8.dp, vertical = 3.dp),
                                )
                            }
                        }

                        when (entry.category) {
                            "contacts" -> {
                                Text("Total Contacts: ${obj.optInt("count", 0)}", color = InkBlack, style = MaterialTheme.typography.bodyMedium)
                                val arr = obj.optJSONArray("entries")
                                if (arr != null && arr.length() > 0) {
                                    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                                        for (i in 0 until arr.length()) {
                                            val c = arr.optJSONObject(i)
                                            val line = if (c != null) "${c.optString("name")} (${c.optString("number")})" else arr.optString(i)
                                            Text("• $line", color = InkMuted, style = MaterialTheme.typography.bodySmall)
                                        }
                                    }
                                }
                            }
                            "location" -> {
                                if (obj.has("lat") && obj.has("lon")) {
                                    Text(
                                        text = "Coordinates: ${obj.optDouble("lat")}, ${obj.optDouble("lon")} (${obj.optString("provider", "gps")})",
                                        color = InkBlack,
                                        style = MaterialTheme.typography.bodyMedium,
                                    )
                                } else {
                                    Text(obj.optString("status", obj.toString()), color = InkMuted, style = MaterialTheme.typography.bodyMedium)
                                }
                            }
                            "gallery" -> {
                                Text("Photos Indexed: ${obj.optInt("count", 0)}", color = InkBlack, style = MaterialTheme.typography.bodyMedium)
                                val recent = obj.optJSONArray("recent")
                                if (recent != null && recent.length() > 0) {
                                    val itemsList = List(recent.length()) { idx -> recent.optJSONObject(idx) }.filterNotNull()
                                    LazyRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                        items(itemsList) { img ->
                                            val thumb = decodeJpegBase64Bitmap(img.optString("thumb_base64"))
                                            Column(
                                                horizontalAlignment = Alignment.CenterHorizontally,
                                                modifier = Modifier.width(72.dp),
                                            ) {
                                                if (thumb != null) {
                                                    Image(
                                                        bitmap = thumb,
                                                        contentDescription = img.optString("name"),
                                                        contentScale = ContentScale.Crop,
                                                        modifier = Modifier
                                                            .size(68.dp)
                                                            .clip(RoundedCornerShape(10.dp)),
                                                    )
                                                }
                                                Text(
                                                    text = img.optString("name"),
                                                    color = InkMuted,
                                                    style = MaterialTheme.typography.labelSmall,
                                                    maxLines = 1,
                                                )
                                            }
                                        }
                                    }
                                }
                            }
                            else -> {
                                Text(obj.toString(2), color = InkBlack, style = MaterialTheme.typography.bodySmall)
                            }
                        }
                    }
                }
            }
        }
    }
}
