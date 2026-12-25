package com.ajay.friday.ui

import android.graphics.BitmapFactory
import android.util.Base64
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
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
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material.icons.automirrored.rounded.Send
import androidx.compose.material.icons.rounded.ArrowDownward
import androidx.compose.material.icons.rounded.Fullscreen
import androidx.compose.material.icons.rounded.Language
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material.icons.rounded.Stop
import androidx.compose.material.icons.rounded.TouchApp
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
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
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.ajay.friday.sync.RemoteTakeoverFrame
import com.ajay.friday.theme.EmeraldGreen
import com.ajay.friday.theme.EmeraldSoft
import com.ajay.friday.theme.HairlineBorder
import com.ajay.friday.theme.InkBlack
import com.ajay.friday.theme.InkMuted
import com.ajay.friday.theme.MarvelDarkRed
import com.ajay.friday.theme.MarvelRed
import com.ajay.friday.theme.MarvelSoftRed
import com.ajay.friday.theme.PureWhite

fun decodeJpegBase64Bitmap(b64: String): ImageBitmap? {
    if (b64.isBlank()) return null
    return runCatching {
        val raw = Base64.decode(b64, Base64.DEFAULT)
        BitmapFactory.decodeByteArray(raw, 0, raw.size)?.asImageBitmap()
    }.getOrNull()
}

/**
 * Muse-AI inspired live updating browser card rendered directly inside Chat.
 */
@Composable
fun LiveBrowserChatCard(
    frame: RemoteTakeoverFrame?,
    taskId: String,
    originUrl: String,
    isAdmin: Boolean,
    onOpenFullscreen: () -> Unit,
    onQuickTakeover: () -> Unit,
) {
    val bmp = remember(frame?.frameJpegBase64) {
        frame?.frameJpegBase64?.let { decodeJpegBase64Bitmap(it) }
    }
    val pulse by rememberInfiniteTransition(label = "browserLive").animateFloat(
        initialValue = 0.4f,
        targetValue = 1.0f,
        animationSpec = infiniteRepeatable(tween(800), RepeatMode.Reverse),
        label = "liveDot",
    )
    val urlText = frame?.currentUrl?.takeIf { it.isNotBlank() } ?: originUrl.ifBlank { "Starting browser..." }
    val statusText = frame?.statusText?.takeIf { it.isNotBlank() } ?: "Launching live session..."
    val isLive = frame?.taskState != "succeeded" && frame?.taskState != "failed" && frame?.taskState != "cancelled"

    Surface(
        color = PureWhite,
        shape = RoundedCornerShape(18.dp),
        border = BorderStroke(1.dp, MarvelRed.copy(alpha = 0.35f)),
        shadowElevation = 2.dp,
        modifier = Modifier
            .fillMaxWidth()
            .clickable { onOpenFullscreen() }
            .semantics { contentDescription = "Live browser preview card" },
    ) {
        Column {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(Color(0xFF151822))
                    .padding(horizontal = 12.dp, vertical = 9.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Box(
                    modifier = Modifier
                        .size(8.dp)
                        .alpha(if (isLive) pulse else 1f)
                        .clip(CircleShape)
                        .background(if (isLive) MarvelRed else EmeraldGreen),
                )
                Text(
                    text = if (isLive) "LIVE BROWSER" else "BROWSER FINISHED",
                    color = PureWhite,
                    style = MaterialTheme.typography.labelSmall,
                    fontWeight = FontWeight.Bold,
                )
                Text(
                    text = urlText,
                    color = Color(0xFFD1D5DB),
                    style = MaterialTheme.typography.labelSmall,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                Icon(
                    imageVector = Icons.Rounded.Fullscreen,
                    contentDescription = "Fullscreen browser",
                    tint = PureWhite,
                    modifier = Modifier.size(18.dp),
                )
            }

            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(190.dp)
                    .background(Color(0xFF0E1016)),
                contentAlignment = Alignment.Center,
            ) {
                if (bmp != null) {
                    Image(
                        bitmap = bmp,
                        contentDescription = "Live browser viewport",
                        contentScale = ContentScale.Crop,
                        modifier = Modifier.fillMaxSize(),
                    )
                } else {
                    Column(
                        horizontalAlignment = Alignment.CenterHorizontally,
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        Icon(Icons.Rounded.Language, contentDescription = null, tint = Color(0xFF9CA3AF), modifier = Modifier.size(30.dp))
                        Text(statusText, color = Color(0xFFD1D5DB), style = MaterialTheme.typography.bodySmall)
                    }
                }
            }

            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 12.dp, vertical = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Column(Modifier.weight(1f)) {
                    Text(
                        text = statusText,
                        color = InkBlack,
                        style = MaterialTheme.typography.bodyMedium,
                        fontWeight = FontWeight.Medium,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    Text(
                        text = "Task $taskId • Tap card for fullscreen",
                        color = InkMuted,
                        style = MaterialTheme.typography.labelSmall,
                    )
                }
                if (isAdmin) {
                    Button(
                        onClick = onQuickTakeover,
                        colors = ButtonDefaults.buttonColors(containerColor = MarvelRed, contentColor = PureWhite),
                        shape = RoundedCornerShape(10.dp),
                        modifier = Modifier.defaultMinSize(minHeight = 36.dp),
                    ) {
                        Icon(Icons.Rounded.TouchApp, contentDescription = null, modifier = Modifier.size(15.dp))
                        Spacer(Modifier.width(4.dp))
                        Text("Take Over", style = MaterialTheme.typography.labelMedium)
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun LiveBrowserScreen(
    taskId: String,
    frame: RemoteTakeoverFrame?,
    originUrl: String,
    isTeammateMode: Boolean,
    notice: String,
    onBackToChat: () -> Unit,
    onPauseTakeover: () -> Unit,
    onResumeTakeover: () -> Unit,
    onStopTakeover: () -> Unit,
    onTapNormalized: (Float, Float) -> Unit,
    onSendType: (String) -> Unit,
    onScrollDown: () -> Unit,
    onNavigateUrl: (String) -> Unit,
    onGoBackPage: () -> Unit,
) {
    val bmp = remember(frame?.frameJpegBase64) {
        frame?.frameJpegBase64?.let { decodeJpegBase64Bitmap(it) }
    }
    val isTakeoverActive = frame?.takeoverState == "takeover_paused"
    var urlInput by remember(frame?.currentUrl, originUrl) {
        mutableStateOf(frame?.currentUrl?.takeIf { it.isNotBlank() } ?: originUrl)
    }
    var typeDraft by remember { mutableStateOf("") }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(Color(0xFF0E1118))
            .statusBarsPadding()
            .navigationBarsPadding(),
    ) {
        // Fullscreen browser bar
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .background(Color(0xFF161B26))
                .padding(horizontal = 8.dp, vertical = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            IconButton(onClick = onBackToChat) {
                Icon(Icons.AutoMirrored.Rounded.ArrowBack, contentDescription = "Close fullscreen browser", tint = PureWhite)
            }
            Column(Modifier.weight(1f)) {
                Text(
                    text = frame?.currentUrl?.takeIf { it.isNotBlank() } ?: originUrl.ifBlank { "Live Browser" },
                    color = PureWhite,
                    style = MaterialTheme.typography.labelLarge,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                Text(
                    text = frame?.statusText?.takeIf { it.isNotBlank() } ?: "Connected",
                    color = Color(0xFF9CA3AF),
                    style = MaterialTheme.typography.labelSmall,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            Surface(
                color = if (isTakeoverActive) MarvelSoftRed else EmeraldSoft,
                shape = RoundedCornerShape(999.dp),
            ) {
                Text(
                    text = if (isTakeoverActive) "Your Control" else "AI Active",
                    color = if (isTakeoverActive) MarvelDarkRed else EmeraldGreen,
                    style = MaterialTheme.typography.labelMedium,
                    fontWeight = FontWeight.Bold,
                    modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp),
                )
            }
        }

        if (!isTeammateMode && isTakeoverActive) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(Color(0xFF1C2230))
                    .padding(horizontal = 10.dp, vertical = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                OutlinedTextField(
                    value = urlInput,
                    onValueChange = { urlInput = it },
                    singleLine = true,
                    placeholder = { Text("https://...", color = Color(0xFF9CA3AF)) },
                    modifier = Modifier.weight(1f),
                    shape = RoundedCornerShape(10.dp),
                )
                Button(
                    onClick = { if (urlInput.isNotBlank()) onNavigateUrl(urlInput.trim()) },
                    colors = ButtonDefaults.buttonColors(containerColor = MarvelRed, contentColor = PureWhite),
                    shape = RoundedCornerShape(10.dp),
                ) {
                    Text("Go")
                }
            }
        }

        // Interactive live viewport canvas
        Box(
            modifier = Modifier
                .weight(1f)
                .fillMaxWidth()
                .background(Color(0xFF0A0C10)),
            contentAlignment = Alignment.Center,
        ) {
            if (bmp != null) {
                val aspect = (bmp.width.toFloat() / bmp.height.toFloat()).coerceIn(0.4f, 2.2f)
                Image(
                    bitmap = bmp,
                    contentDescription = "Interactive browser viewport",
                    contentScale = ContentScale.FillBounds,
                    modifier = Modifier
                        .fillMaxWidth()
                        .aspectRatio(aspect)
                        .pointerInput(isTakeoverActive, isTeammateMode) {
                            detectTapGestures { offset ->
                                if (!isTeammateMode && isTakeoverActive && size.width > 0 && size.height > 0) {
                                    onTapNormalized(
                                        (offset.x / size.width.toFloat()).coerceIn(0f, 1f),
                                        (offset.y / size.height.toFloat()).coerceIn(0f, 1f),
                                    )
                                }
                            }
                        },
                )
            } else {
                Column(
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Icon(Icons.Rounded.Language, contentDescription = null, tint = Color(0xFF6B7280), modifier = Modifier.size(44.dp))
                    Text(
                        text = "Waiting for live browser frames...",
                        color = Color(0xFF9CA3AF),
                        style = MaterialTheme.typography.bodyMedium,
                    )
                }
            }
        }

        if (notice.isNotBlank()) {
            Text(
                text = notice,
                color = Color(0xFFFCA5A5),
                style = MaterialTheme.typography.labelMedium,
                modifier = Modifier.padding(horizontal = 14.dp, vertical = 4.dp),
            )
        }

        // Controls dock
        Surface(
            color = PureWhite,
            modifier = Modifier.fillMaxWidth(),
        ) {
            Column(
                modifier = Modifier.padding(horizontal = 12.dp, vertical = 10.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                if (isTeammateMode) {
                    Text(
                        text = "Watch-only mode • Browser Take Over is Admin-only",
                        color = InkMuted,
                        style = MaterialTheme.typography.labelLarge,
                    )
                } else {
                    if (isTakeoverActive) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            OutlinedTextField(
                                value = typeDraft,
                                onValueChange = { typeDraft = it },
                                placeholder = { Text("Type text into focused field & press Send") },
                                singleLine = true,
                                shape = RoundedCornerShape(12.dp),
                                modifier = Modifier.weight(1f),
                            )
                            IconButton(
                                onClick = {
                                    if (typeDraft.isNotBlank()) {
                                        onSendType(typeDraft + "\n")
                                        typeDraft = ""
                                    }
                                },
                            ) {
                                Icon(Icons.AutoMirrored.Rounded.Send, contentDescription = "Send input", tint = MarvelRed)
                            }
                        }
                    }

                    FlowRow(
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        if (!isTakeoverActive) {
                            Button(
                                onClick = onPauseTakeover,
                                colors = ButtonDefaults.buttonColors(containerColor = MarvelRed, contentColor = PureWhite),
                                shape = RoundedCornerShape(12.dp),
                                modifier = Modifier.defaultMinSize(minHeight = 44.dp),
                            ) {
                                Icon(Icons.Rounded.TouchApp, contentDescription = null, modifier = Modifier.size(18.dp))
                                Spacer(Modifier.width(6.dp))
                                Text("Take Over")
                            }
                        } else {
                            Button(
                                onClick = onResumeTakeover,
                                colors = ButtonDefaults.buttonColors(containerColor = EmeraldGreen, contentColor = PureWhite),
                                shape = RoundedCornerShape(12.dp),
                                modifier = Modifier.defaultMinSize(minHeight = 44.dp),
                            ) {
                                Icon(Icons.Rounded.PlayArrow, contentDescription = null, modifier = Modifier.size(18.dp))
                                Spacer(Modifier.width(4.dp))
                                Text("Resume AI")
                            }
                            OutlinedButton(
                                onClick = onScrollDown,
                                border = BorderStroke(1.dp, HairlineBorder),
                                shape = RoundedCornerShape(12.dp),
                                modifier = Modifier.defaultMinSize(minHeight = 44.dp),
                            ) {
                                Icon(Icons.Rounded.ArrowDownward, contentDescription = null, modifier = Modifier.size(16.dp), tint = InkBlack)
                                Spacer(Modifier.width(4.dp))
                                Text("Scroll", color = InkBlack)
                            }
                            OutlinedButton(
                                onClick = onGoBackPage,
                                border = BorderStroke(1.dp, HairlineBorder),
                                shape = RoundedCornerShape(12.dp),
                                modifier = Modifier.defaultMinSize(minHeight = 44.dp),
                            ) {
                                Text("Back", color = InkBlack)
                            }
                        }
                        OutlinedButton(
                            onClick = onStopTakeover,
                            border = BorderStroke(1.dp, MarvelRed),
                            shape = RoundedCornerShape(12.dp),
                            modifier = Modifier.defaultMinSize(minHeight = 44.dp),
                        ) {
                            Icon(Icons.Rounded.Stop, contentDescription = null, modifier = Modifier.size(16.dp), tint = MarvelDarkRed)
                            Spacer(Modifier.width(4.dp))
                            Text("Stop", color = MarvelDarkRed)
                        }
                    }
                }
            }
        }
    }
}
