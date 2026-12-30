package com.ajay.friday.ui

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.Chat
import androidx.compose.material.icons.automirrored.rounded.Logout
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.Devices
import androidx.compose.material.icons.rounded.GraphicEq
import androidx.compose.material.icons.rounded.LocationOn
import androidx.compose.material.icons.rounded.Memory
import androidx.compose.material.icons.rounded.Settings
import androidx.compose.material.icons.rounded.TaskAlt
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalDrawerSheet
import androidx.compose.material3.NavigationDrawerItem
import androidx.compose.material3.NavigationDrawerItemDefaults
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.scale
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.ajay.friday.FridayScreen
import com.ajay.friday.R
import com.ajay.friday.data.AdminSession
import com.ajay.friday.data.ChatThreadEntity
import com.ajay.friday.data.UserScopes
import com.ajay.friday.theme.HairlineBorder
import com.ajay.friday.theme.InkBlack
import com.ajay.friday.theme.InkMuted
import com.ajay.friday.theme.MarvelDarkRed
import com.ajay.friday.theme.MarvelRed
import com.ajay.friday.theme.MarvelSoftRed
import com.ajay.friday.theme.PureWhite

private data class DrawerNavOption(
    val label: String,
    val icon: ImageVector,
    val target: FridayScreen?,
    val isNewChat: Boolean = false,
)

@Composable
fun SidebarDrawerContent(
    activeScreen: FridayScreen,
    activeThreadId: String,
    threads: List<ChatThreadEntity>,
    session: AdminSession,
    isTeammateMode: Boolean = false,
    userScopes: UserScopes = session.scopes,
    pcWakeEnabled: Boolean = true,
    onTogglePcWake: (Boolean) -> Unit = {},
    showLocationShareControl: Boolean = false,
    locationShareSecondsLeft: Int = 0,
    onToggleLocationShare: (Boolean) -> Unit = {},
    onNewChat: () -> Unit,
    onSelectScreen: (FridayScreen) -> Unit,
    onSelectThread: (String) -> Unit,
    onSignOut: () -> Unit,
) {
    val view = LocalView.current
    val navOptions = if (isTeammateMode) {
        listOf(DrawerNavOption("New Chat", Icons.Rounded.Add, FridayScreen.CHAT, isNewChat = true))
    } else {
        listOf(
            DrawerNavOption("New Chat", Icons.Rounded.Add, FridayScreen.CHAT, isNewChat = true),
            DrawerNavOption("Tasks", Icons.Rounded.TaskAlt, FridayScreen.TASKS),
            DrawerNavOption("Devices", Icons.Rounded.Devices, FridayScreen.DEVICES),
            DrawerNavOption("Memory", Icons.Rounded.Memory, FridayScreen.MEMORY),
            DrawerNavOption("Settings", Icons.Rounded.Settings, FridayScreen.SETTINGS),
        )
    }

    ModalDrawerSheet(
        drawerContainerColor = PureWhite,
        modifier = Modifier
            .widthIn(max = 310.dp)
            .fillMaxHeight(),
    ) {
        Column(
            modifier = Modifier
                .fillMaxHeight()
                .statusBarsPadding()
                .navigationBarsPadding(),
        ) {
            // Drawer brand header
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 18.dp, vertical = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Image(
                    painter = painterResource(id = R.drawable.friday_profile),
                    contentDescription = "FRIDAY",
                    contentScale = ContentScale.Crop,
                    modifier = Modifier
                        .size(38.dp)
                        .clip(CircleShape)
                        .border(1.5.dp, MarvelRed, CircleShape),
                )
                Column {
                    Text("FRIDAY", color = InkBlack, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.Bold)
                    Text("Workspace", color = InkMuted, style = MaterialTheme.typography.labelMedium)
                }
            }

            // Primary navigation options: New Chat, Tasks, Devices, Memory, Settings
            Column(
                modifier = Modifier.padding(horizontal = 12.dp),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                navOptions.forEach { opt ->
                    val selected = !opt.isNewChat && opt.target == activeScreen
                    NavigationDrawerItem(
                        selected = selected,
                        onClick = {
                            if (opt.isNewChat) {
                                FridayHaptics.confirm(view)
                                onNewChat()
                            } else {
                                FridayHaptics.tap(view)
                                opt.target?.let(onSelectScreen)
                            }
                        },
                        icon = { Icon(opt.icon, contentDescription = null, modifier = Modifier.size(20.dp)) },
                        label = {
                            Text(
                                text = opt.label,
                                fontWeight = if (opt.isNewChat || selected) FontWeight.SemiBold else FontWeight.Medium,
                            )
                        },
                        colors = NavigationDrawerItemDefaults.colors(
                            selectedContainerColor = MarvelSoftRed,
                            selectedIconColor = MarvelRed,
                            selectedTextColor = MarvelDarkRed,
                            unselectedIconColor = if (opt.isNewChat) MarvelRed else InkMuted,
                            unselectedTextColor = if (opt.isNewChat) MarvelRed else InkBlack,
                        ),
                        shape = RoundedCornerShape(12.dp),
                        modifier = Modifier.height(41.dp),
                    )
                }
            }

            if (!isTeammateMode) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(38.dp)
                        .padding(horizontal = 20.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.SpaceBetween,
                ) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Icon(Icons.Rounded.GraphicEq, contentDescription = null, tint = MarvelRed, modifier = Modifier.size(18.dp))
                        Text("PC Wake Word", color = InkBlack, style = MaterialTheme.typography.labelLarge)
                    }
                    Switch(
                        checked = pcWakeEnabled,
                        onCheckedChange = {
                            FridayHaptics.toggle(view)
                            onTogglePcWake(it)
                        },
                        colors = SwitchDefaults.colors(checkedTrackColor = MarvelRed),
                        modifier = Modifier.scale(0.82f),
                    )
                }
            }

            if (showLocationShareControl) {
                val sharingActive = locationShareSecondsLeft > 0
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(38.dp)
                        .padding(horizontal = 20.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.SpaceBetween,
                ) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Icon(
                            Icons.Rounded.LocationOn,
                            contentDescription = null,
                            tint = if (sharingActive) MarvelRed else InkMuted,
                            modifier = Modifier.size(18.dp),
                        )
                        Text(
                            text = if (sharingActive) "Location (${locationShareSecondsLeft}s)" else "Share Location",
                            color = if (sharingActive) MarvelDarkRed else InkBlack,
                            style = MaterialTheme.typography.labelLarge,
                        )
                    }
                    Switch(
                        checked = sharingActive,
                        onCheckedChange = { turnOn ->
                            FridayHaptics.toggle(view)
                            onToggleLocationShare(turnOn)
                        },
                        colors = SwitchDefaults.colors(checkedTrackColor = MarvelRed),
                        modifier = Modifier.scale(0.82f),
                    )
                }
            }

            Spacer(Modifier.height(4.dp))
            HorizontalDivider(color = HairlineBorder)
            Spacer(Modifier.height(4.dp))

            Text(
                text = "Recent Chats",
                color = InkMuted,
                style = MaterialTheme.typography.labelMedium,
                modifier = Modifier.padding(horizontal = 20.dp, vertical = 2.dp),
            )

            // Recent chats list
            LazyColumn(
                modifier = Modifier
                    .weight(1f)
                    .padding(horizontal = 12.dp),
                verticalArrangement = Arrangement.spacedBy(2.dp),
            ) {
                if (threads.isEmpty()) {
                    item {
                        Text(
                            text = "No recent chats yet",
                            color = InkMuted,
                            style = MaterialTheme.typography.bodyMedium,
                            modifier = Modifier.padding(horizontal = 12.dp, vertical = 10.dp),
                        )
                    }
                } else {
                    items(threads, key = { it.threadId }) { thread ->
                        val isCurrent = activeScreen == FridayScreen.CHAT && thread.threadId == activeThreadId
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(RoundedCornerShape(10.dp))
                                .background(if (isCurrent) MarvelSoftRed else PureWhite)
                                .clickable {
                                    FridayHaptics.tap(view)
                                    onSelectThread(thread.threadId)
                                }
                                .padding(horizontal = 12.dp, vertical = 10.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            Icon(
                                imageVector = Icons.AutoMirrored.Rounded.Chat,
                                contentDescription = null,
                                tint = if (isCurrent) MarvelRed else InkMuted,
                                modifier = Modifier.size(16.dp),
                            )
                            Text(
                                text = thread.title.ifBlank { "Untitled chat" },
                                color = if (isCurrent) MarvelDarkRed else InkBlack,
                                style = MaterialTheme.typography.bodyMedium,
                                fontWeight = if (isCurrent) FontWeight.SemiBold else FontWeight.Normal,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                }
            }

            // Bottom pinned account footer
            Surface(
                color = PureWhite,
                border = BorderStroke(1.dp, HairlineBorder),
                modifier = Modifier.fillMaxWidth(),
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 16.dp, vertical = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.SpaceBetween,
                ) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                        modifier = Modifier.weight(1f),
                    ) {
                        val initials = session.displayName
                            .split(" ")
                            .filter { it.isNotBlank() }
                            .take(2)
                            .joinToString("") { it.first().uppercase() }
                            .ifBlank { "A" }
                        Box(
                            modifier = Modifier
                                .size(36.dp)
                                .clip(CircleShape)
                                .background(MarvelRed),
                            contentAlignment = Alignment.Center,
                        ) {
                            Text(initials, color = PureWhite, style = MaterialTheme.typography.labelLarge)
                        }
                        Column(Modifier.weight(1f)) {
                            Text(
                                text = session.displayName,
                                color = InkBlack,
                                style = MaterialTheme.typography.labelLarge,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                            Text(
                                text = "${session.username} • ${session.role.uppercase()}",
                                color = MarvelDarkRed,
                                style = MaterialTheme.typography.labelMedium,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                    IconButton(
                        onClick = {
                            FridayHaptics.warning(view)
                            onSignOut()
                        },
                        modifier = Modifier.semantics { contentDescription = "Sign out" },
                    ) {
                        Icon(
                            imageVector = Icons.AutoMirrored.Rounded.Logout,
                            contentDescription = null,
                            tint = InkMuted,
                        )
                    }
                }
            }
        }
    }
}
