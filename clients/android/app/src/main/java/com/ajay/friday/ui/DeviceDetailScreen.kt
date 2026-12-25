package com.ajay.friday.ui

import android.content.Intent
import android.net.Uri
import android.provider.Settings
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material.icons.rounded.Contacts
import androidx.compose.material.icons.rounded.GpsFixed
import androidx.compose.material.icons.rounded.LocationOn
import androidx.compose.material.icons.rounded.Map
import androidx.compose.material.icons.rounded.Notifications
import androidx.compose.material.icons.rounded.NotificationsActive
import androidx.compose.material.icons.rounded.Phone
import androidx.compose.material.icons.rounded.PhotoLibrary
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Tune
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.PrimaryScrollableTabRow
import androidx.compose.material3.Surface
import androidx.compose.material3.Tab
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import com.ajay.friday.data.DeviceEntity
import com.ajay.friday.sync.RemoteDeviceTelemetryReport
import com.ajay.friday.sync.RemoteGalleryItem
import com.ajay.friday.sync.RemoteGalleryPage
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
    galleryPage: RemoteGalleryPage? = null,
    galleryItems: List<RemoteGalleryItem> = emptyList(),
    galleryLoading: Boolean = false,
    commandFeedback: String = "",
    isLoading: Boolean,
    errorText: String,
    isActiveChatTarget: Boolean,
    onBack: () -> Unit,
    onRefresh: () -> Unit,
    onLoadMoreGallery: () -> Unit = {},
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
            List(arr.length()) { idx -> arr.optString(idx) }.filter { it.isNotBlank() }
        }.getOrDefault(emptyList())
    }
    val telemetryMap = remember(report) {
        report?.telemetry.orEmpty().associateBy { it.category }
    }
    var selectedTab by remember { mutableIntStateOf(0) }
    var contactQuery by remember { mutableStateOf("") }
    var zoomedPhoto by remember { mutableStateOf<RemoteGalleryItem?>(null) }

    val tabTitles = listOf("Controls", "Notifications", "Contacts", "Gallery", "Location")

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
                onOpenNotificationSettings = {
                    runCatching {
                        context.startActivity(
                            Intent(Settings.ACTION_NOTIFICATION_LISTENER_SETTINGS).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                        )
                    }
                },
            )
            1 -> DeviceNotificationsTab(
                notifJson = telemetryMap["notifications"]?.payloadJson,
                granted = telemetryMap["notifications"]?.granted == true,
                onSyncNow = {
                    onSendUtilityCommand("refresh_telemetry")
                },
                onOpenNotificationSettings = {
                    runCatching {
                        context.startActivity(
                            Intent(Settings.ACTION_NOTIFICATION_LISTENER_SETTINGS).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                        )
                    }
                },
            )
            2 -> DeviceContactsTab(
                contactsJson = telemetryMap["contacts"]?.payloadJson,
                granted = telemetryMap["contacts"]?.granted == true,
                query = contactQuery,
                onQueryChange = { contactQuery = it },
                onSyncContacts = {
                    onSendUtilityCommand("refresh_telemetry")
                },
            )
            3 -> DeviceGalleryTab(
                galleryPage = galleryPage,
                items = galleryItems,
                galleryTelemetryJson = telemetryMap["gallery"]?.payloadJson,
                isLoading = galleryLoading,
                onSyncGallery = {
                    onSendUtilityCommand("sync_gallery")
                },
                onLoadMore = onLoadMoreGallery,
                onSelectPhoto = { zoomedPhoto = it },
            )
            4 -> DeviceLocationTab(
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

    zoomedPhoto?.let { photo ->
        val bmp = remember(photo.thumbBase64) { decodeJpegBase64Bitmap(photo.thumbBase64) }
        Dialog(onDismissRequest = { zoomedPhoto = null }) {
            Surface(
                color = PureWhite,
                shape = RoundedCornerShape(18.dp),
                modifier = Modifier.fillMaxWidth(),
            ) {
                Column(
                    modifier = Modifier.padding(14.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                ) {
                    Text(
                        text = photo.filename,
                        color = InkBlack,
                        style = MaterialTheme.typography.titleSmall,
                        fontWeight = FontWeight.Bold,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    if (bmp != null) {
                        Image(
                            bitmap = bmp,
                            contentDescription = photo.filename,
                            contentScale = ContentScale.Fit,
                            modifier = Modifier
                                .fillMaxWidth()
                                .heightIn(min = 200.dp, max = 480.dp)
                                .clip(RoundedCornerShape(12.dp)),
                        )
                    }
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        if (photo.takenUtc > 0L) {
                            Text(
                                text = DateFormat.getDateTimeInstance().format(Date(photo.takenUtc)),
                                color = InkMuted,
                                style = MaterialTheme.typography.labelSmall,
                            )
                        } else {
                            Spacer(Modifier.width(1.dp))
                        }
                        TextButton(onClick = { zoomedPhoto = null }) { Text("Close", color = MarvelRed) }
                    }
                }
            }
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
    onOpenNotificationSettings: () -> Unit,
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
                        UtilityButton("Sync Gallery (30)") { onSendUtilityCommand("sync_gallery") }
                        UtilityButton("Ring / Find Device") { onSendUtilityCommand("ring_alert") }
                        UtilityButton("Check Mic Status") { onSendUtilityCommand("check_mic") }
                        UtilityButton("Audio Route Check") { onSendUtilityCommand("check_audio_route") }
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
                Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text("Live Notification Access", color = InkBlack, style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.Bold)
                    Text(
                        "Enable Notification Access in Android system settings on ${liveDev.displayName} so real-time WhatsApp/SMS/app alerts sync automatically.",
                        color = InkMuted,
                        style = MaterialTheme.typography.bodySmall,
                    )
                    OutlinedButton(
                        onClick = onOpenNotificationSettings,
                        border = BorderStroke(1.dp, MarvelRed),
                        shape = RoundedCornerShape(12.dp),
                    ) {
                        Icon(Icons.Rounded.NotificationsActive, contentDescription = null, tint = MarvelRed, modifier = Modifier.size(16.dp))
                        Spacer(Modifier.width(6.dp))
                        Text("Open Notification Access", color = MarvelRed)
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

@Composable
private fun DeviceNotificationsTab(
    notifJson: String?,
    granted: Boolean,
    onSyncNow: () -> Unit,
    onOpenNotificationSettings: () -> Unit,
) {
    val obj = remember(notifJson) { runCatching { JSONObject(notifJson.orEmpty()) }.getOrNull() ?: JSONObject() }
    val listenerEnabled = obj.optBoolean("listener_enabled", false)
    val status = obj.optString("status", if (granted) "Notification feed ready" else "Not granted")
    val entries = remember(notifJson) {
        val arr = obj.optJSONArray("entries") ?: JSONArray()
        List(arr.length()) { idx -> arr.optJSONObject(idx) }.filterNotNull()
    }

    LazyColumn(
        modifier = Modifier
            .fillMaxSize()
            .padding(horizontal = 16.dp, vertical = 12.dp)
            .semantics { contentDescription = "Device gallery list" },
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        item {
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
                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            Icon(Icons.Rounded.Notifications, contentDescription = null, tint = MarvelRed, modifier = Modifier.size(18.dp))
                            Text("Real-Time Notifications", color = InkBlack, style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.Bold)
                        }
                        TextButton(onClick = onSyncNow) {
                            Text("Refresh", color = MarvelRed)
                        }
                    }
                    Text(status, color = InkMuted, style = MaterialTheme.typography.bodySmall)
                    if (!listenerEnabled) {
                        OutlinedButton(
                            onClick = onOpenNotificationSettings,
                            border = BorderStroke(1.dp, MarvelRed),
                            shape = RoundedCornerShape(12.dp),
                        ) {
                            Text("Enable Live Listener Access", color = MarvelRed)
                        }
                    }
                }
            }
        }

        if (entries.isEmpty()) {
            item {
                Surface(
                    color = PureWhite,
                    shape = RoundedCornerShape(16.dp),
                    border = BorderStroke(1.dp, HairlineBorder),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Text(
                        text = "No captured notifications buffered yet.",
                        color = InkMuted,
                        style = MaterialTheme.typography.bodyMedium,
                        modifier = Modifier.padding(16.dp),
                    )
                }
            }
        } else {
            items(entries) { n ->
                Surface(
                    color = PureWhite,
                    shape = RoundedCornerShape(14.dp),
                    border = BorderStroke(1.dp, HairlineBorder),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.SpaceBetween,
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Surface(color = MarvelSoftRed, shape = RoundedCornerShape(999.dp)) {
                                Text(
                                    text = n.optString("app", n.optString("package", "App")),
                                    color = MarvelDarkRed,
                                    style = MaterialTheme.typography.labelSmall,
                                    modifier = Modifier.padding(horizontal = 8.dp, vertical = 2.dp),
                                )
                            }
                            val ts = n.optLong("timestamp", 0L)
                            if (ts > 0L) {
                                Text(
                                    text = DateFormat.getTimeInstance(DateFormat.SHORT).format(Date(ts)),
                                    color = InkMuted,
                                    style = MaterialTheme.typography.labelSmall,
                                )
                            }
                        }
                        if (n.optString("title").isNotBlank()) {
                            Text(n.optString("title"), color = InkBlack, style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.SemiBold)
                        }
                        if (n.optString("text").isNotBlank()) {
                            Text(n.optString("text"), color = InkMuted, style = MaterialTheme.typography.bodyMedium)
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun DeviceContactsTab(
    contactsJson: String?,
    granted: Boolean,
    query: String,
    onQueryChange: (String) -> Unit,
    onSyncContacts: () -> Unit,
) {
    val obj = remember(contactsJson) { runCatching { JSONObject(contactsJson.orEmpty()) }.getOrNull() ?: JSONObject() }
    val count = obj.optInt("count", 0)
    val allEntries = remember(contactsJson) {
        val arr = obj.optJSONArray("entries") ?: JSONArray()
        List(arr.length()) { idx -> arr.optJSONObject(idx) }.filterNotNull()
    }
    val filtered = remember(allEntries, query) {
        val q = query.trim().lowercase()
        if (q.isEmpty()) allEntries else allEntries.filter { c ->
            c.optString("name").lowercase().contains(q) || c.optString("number").lowercase().contains(q)
        }
    }

    LazyColumn(
        modifier = Modifier
            .fillMaxSize()
            .padding(horizontal = 16.dp, vertical = 12.dp)
            .semantics { contentDescription = "Device gallery list" },
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        item {
            Surface(
                color = PureWhite,
                shape = RoundedCornerShape(16.dp),
                border = BorderStroke(1.dp, HairlineBorder),
                modifier = Modifier.fillMaxWidth(),
            ) {
                Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            Icon(Icons.Rounded.Contacts, contentDescription = null, tint = MarvelRed, modifier = Modifier.size(18.dp))
                            Text(
                                text = if (granted) "Contacts ($count total)" else "Contacts Permission Not Granted",
                                color = InkBlack,
                                style = MaterialTheme.typography.titleSmall,
                                fontWeight = FontWeight.Bold,
                            )
                        }
                        TextButton(onClick = onSyncContacts) { Text("Sync", color = MarvelRed) }
                    }
                    OutlinedTextField(
                        value = query,
                        onValueChange = onQueryChange,
                        placeholder = { Text("Search contacts by name or number") },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth(),
                    )
                }
            }
        }

        items(filtered) { c ->
            Surface(
                color = PureWhite,
                shape = RoundedCornerShape(14.dp),
                border = BorderStroke(1.dp, HairlineBorder),
                modifier = Modifier.fillMaxWidth(),
            ) {
                Row(
                    modifier = Modifier.padding(14.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.SpaceBetween,
                ) {
                    Column(Modifier.weight(1f)) {
                        Text(c.optString("name"), color = InkBlack, style = MaterialTheme.typography.bodyLarge, fontWeight = FontWeight.Medium)
                        Text(c.optString("number"), color = InkMuted, style = MaterialTheme.typography.bodySmall)
                    }
                    Icon(Icons.Rounded.Phone, contentDescription = null, tint = MarvelRed, modifier = Modifier.size(18.dp))
                }
            }
        }
    }
}

@Composable
private fun DeviceGalleryTab(
    galleryPage: RemoteGalleryPage?,
    items: List<RemoteGalleryItem>,
    galleryTelemetryJson: String?,
    isLoading: Boolean,
    onSyncGallery: () -> Unit,
    onLoadMore: () -> Unit,
    onSelectPhoto: (RemoteGalleryItem) -> Unit,
) {
    val telObj = remember(galleryTelemetryJson) { runCatching { JSONObject(galleryTelemetryJson.orEmpty()) }.getOrNull() ?: JSONObject() }
    val total = maxOf(galleryPage?.total ?: 0, telObj.optInt("count", 0), items.size)
    val rows = remember(items) { items.chunked(3) }

    LazyColumn(
        modifier = Modifier
            .fillMaxSize()
            .padding(horizontal = 16.dp, vertical = 12.dp)
            .semantics { contentDescription = "Device gallery list" },
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        item {
            Surface(
                color = PureWhite,
                shape = RoundedCornerShape(16.dp),
                border = BorderStroke(1.dp, HairlineBorder),
                modifier = Modifier.fillMaxWidth(),
            ) {
                Row(
                    modifier = Modifier.padding(horizontal = 14.dp, vertical = 12.dp),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Icon(Icons.Rounded.PhotoLibrary, contentDescription = null, tint = MarvelRed, modifier = Modifier.size(18.dp))
                        Column {
                            Text("Recent Photos (${items.size} of $total)", color = InkBlack, style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.Bold)
                            Text("Sorted newest first • 30 per batch", color = InkMuted, style = MaterialTheme.typography.labelSmall)
                        }
                    }
                    TextButton(onClick = onSyncGallery) { Text("Sync", color = MarvelRed) }
                }
            }
        }

        if (items.isEmpty() && !isLoading) {
            item {
                Surface(
                    color = PureWhite,
                    shape = RoundedCornerShape(16.dp),
                    border = BorderStroke(1.dp, HairlineBorder),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        Text("No gallery photos synced yet.", color = InkMuted, style = MaterialTheme.typography.bodyMedium)
                        OutlinedButton(onClick = onSyncGallery, border = BorderStroke(1.dp, MarvelRed)) {
                            Text("Request Latest 30 Photos", color = MarvelRed)
                        }
                    }
                }
            }
        }

        items(rows) { rowPhotos ->
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                rowPhotos.forEach { photo ->
                    val thumb = remember(photo.thumbBase64) { decodeJpegBase64Bitmap(photo.thumbBase64) }
                    Box(
                        modifier = Modifier
                            .weight(1f)
                            .aspectRatio(1f)
                            .clip(RoundedCornerShape(12.dp))
                            .background(PureWhite)
                            .clickable { onSelectPhoto(photo) },
                        contentAlignment = Alignment.Center,
                    ) {
                        if (thumb != null) {
                            Image(
                                bitmap = thumb,
                                contentDescription = photo.filename,
                                contentScale = ContentScale.Crop,
                                modifier = Modifier.fillMaxSize(),
                            )
                        } else {
                            Text(photo.filename, color = InkMuted, style = MaterialTheme.typography.labelSmall, maxLines = 2, modifier = Modifier.padding(6.dp))
                        }
                    }
                }
                repeat(3 - rowPhotos.size) {
                    Spacer(Modifier.weight(1f))
                }
            }
        }

        if (isLoading) {
            item {
                Box(modifier = Modifier.fillMaxWidth().padding(12.dp), contentAlignment = Alignment.Center) {
                    CircularProgressIndicator(modifier = Modifier.size(24.dp), strokeWidth = 2.5.dp, color = MarvelRed)
                }
            }
        } else if (galleryPage?.hasMore == true) {
            item {
                Button(
                    onClick = onLoadMore,
                    colors = ButtonDefaults.buttonColors(containerColor = MarvelRed, contentColor = PureWhite),
                    shape = RoundedCornerShape(14.dp),
                    modifier = Modifier
                        .fillMaxWidth()
                        .defaultMinSize(minHeight = 46.dp),
                ) {
                    Text("Load More Photos (Next 30)", fontWeight = FontWeight.Bold)
                }
            }
        }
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
    val hasFix = obj.has("lat") && obj.has("lon")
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
                            text = obj.optString("status", if (granted) "Waiting for GPS fix" else "Location permission not granted"),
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
