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
import androidx.compose.foundation.gestures.detectTransformGestures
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
import androidx.compose.material.icons.automirrored.rounded.Backspace
import androidx.compose.material.icons.automirrored.rounded.Send
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.ArrowDownward
import androidx.compose.material.icons.rounded.ArrowUpward
import androidx.compose.material.icons.rounded.Fullscreen
import androidx.compose.material.icons.rounded.Language
import androidx.compose.material.icons.rounded.PlayArrow
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Remove
import androidx.compose.material.icons.rounded.Stop
import androidx.compose.material.icons.rounded.TouchApp
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.IntSize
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

/** Maps a screen tap inside a zoomed + panned viewport container back to [0..1, 0..1] image coords. */
fun mapZoomedTapToNormalized(
    tap: Offset,
    containerSize: IntSize,
    zoomScale: Float,
    panOffset: Offset,
): Pair<Float, Float>? {
    if (containerSize.width <= 0 || containerSize.height <= 0 || zoomScale <= 0f) return null
    val cx = containerSize.width / 2f
    val cy = containerSize.height / 2f
    val ix = ((tap.x - cx - panOffset.x) / zoomScale) + cx
    val iy = ((tap.y - cy - panOffset.y) / zoomScale) + cy
    return (ix / containerSize.width.toFloat()).coerceIn(0f, 1f) to
        (iy / containerSize.height.toFloat()).coerceIn(0f, 1f)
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
    onScrollUp: () -> Unit = {},
    onSendKey: (String) -> Unit = {},
    onNavigateUrl: (String) -> Unit,
    onGoBackPage: () -> Unit,
    onRefreshPage: () -> Unit = {},
    onStartInteractiveBrowser: () -> Unit = {},
) {
    val bmp = remember(frame?.frameJpegBase64) {
        frame?.frameJpegBase64?.let { decodeJpegBase64Bitmap(it) }
    }
    val isTakeoverActive = frame?.takeoverState == "takeover_paused"
    val isEnded = frame?.taskState == "succeeded" || frame?.taskState == "failed" || frame?.taskState == "cancelled"
    var urlInput by remember(frame?.currentUrl, originUrl) {
        mutableStateOf(frame?.currentUrl?.takeIf { it.isNotBlank() } ?: originUrl)
    }
    var typeDraft by remember { mutableStateOf("") }
    var zoomScale by remember { mutableFloatStateOf(1f) }
    var panOffset by remember { mutableStateOf(Offset.Zero) }
    var tapHint by remember { mutableStateOf("") }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(Color(0xFF0E1118))
            .statusBarsPadding()
            .navigationBarsPadding(),
    ) {
        // Aligned fullscreen browser bar with Zoom & Take Over badge
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .background(Color(0xFF161B26))
                .padding(horizontal = 8.dp, vertical = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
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
                    text = frame?.statusText?.takeIf { it.isNotBlank() } ?: "Connected • Drag/pinch to zoom",
                    color = Color(0xFF9CA3AF),
                    style = MaterialTheme.typography.labelSmall,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            if (zoomScale > 1.01f) {
                Surface(
                    color = Color(0xFF252D3F),
                    shape = RoundedCornerShape(999.dp),
                    modifier = Modifier.clickable {
                        zoomScale = 1f
                        panOffset = Offset.Zero
                    },
                ) {
                    Text(
                        text = "${"%.1f".format(zoomScale)}x ✕",
                        color = PureWhite,
                        style = MaterialTheme.typography.labelSmall,
                        modifier = Modifier.padding(horizontal = 8.dp, vertical = 4.dp),
                    )
                }
            }
            Surface(
                color = when {
                    isEnded -> Color(0xFF374151)
                    isTakeoverActive -> MarvelSoftRed
                    else -> EmeraldSoft
                },
                shape = RoundedCornerShape(999.dp),
            ) {
                Text(
                    text = when {
                        isEnded -> "Ended"
                        isTakeoverActive -> "Your Control"
                        else -> "AI Active"
                    },
                    color = when {
                        isEnded -> PureWhite
                        isTakeoverActive -> MarvelDarkRed
                        else -> EmeraldGreen
                    },
                    style = MaterialTheme.typography.labelMedium,
                    fontWeight = FontWeight.Bold,
                    modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp),
                )
            }
        }

        if (!isTeammateMode) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(Color(0xFF1C2230))
                    .padding(horizontal = 8.dp, vertical = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                IconButton(
                    onClick = onGoBackPage,
                    enabled = isTakeoverActive,
                    modifier = Modifier.size(36.dp),
                ) {
                    Icon(Icons.AutoMirrored.Rounded.ArrowBack, contentDescription = "Browser back", tint = if (isTakeoverActive) PureWhite else Color(0xFF6B7280), modifier = Modifier.size(18.dp))
                }
                IconButton(
                    onClick = onRefreshPage,
                    enabled = isTakeoverActive,
                    modifier = Modifier.size(36.dp),
                ) {
                    Icon(Icons.Rounded.Refresh, contentDescription = "Reload page", tint = if (isTakeoverActive) PureWhite else Color(0xFF6B7280), modifier = Modifier.size(18.dp))
                }
                OutlinedTextField(
                    value = urlInput,
                    onValueChange = { urlInput = it },
                    singleLine = true,
                    enabled = isTakeoverActive,
                    placeholder = { Text("https://...", color = Color(0xFF9CA3AF)) },
                    colors = OutlinedTextFieldDefaults.colors(
                        focusedTextColor = PureWhite,
                        unfocusedTextColor = PureWhite,
                        disabledTextColor = Color(0xFFD1D5DB),
                        focusedContainerColor = Color(0xFF121722),
                        unfocusedContainerColor = Color(0xFF121722),
                        disabledContainerColor = Color(0xFF121722),
                        focusedBorderColor = MarvelRed,
                        unfocusedBorderColor = Color(0xFF374151),
                        cursorColor = PureWhite,
                    ),
                    modifier = Modifier.weight(1f),
                    shape = RoundedCornerShape(10.dp),
                )
                Button(
                    onClick = { if (urlInput.isNotBlank()) onNavigateUrl(urlInput.trim()) },
                    enabled = isTakeoverActive,
                    colors = ButtonDefaults.buttonColors(containerColor = MarvelRed, contentColor = PureWhite),
                    shape = RoundedCornerShape(10.dp),
                    modifier = Modifier.defaultMinSize(minHeight = 44.dp),
                ) {
                    Text("Go")
                }
            }
        }

        // Pinch-to-zoom + pan interactive viewport canvas
        Box(
            modifier = Modifier
                .weight(1f)
                .fillMaxWidth()
                .clipToBounds()
                .background(Color(0xFF0A0C10))
                .pointerInput(Unit) {
                    detectTransformGestures { _, pan, zoom, _ ->
                        val nextScale = (zoomScale * zoom).coerceIn(1f, 3.5f)
                        zoomScale = nextScale
                        panOffset = if (nextScale <= 1.02f) {
                            Offset.Zero
                        } else {
                            Offset(
                                x = (panOffset.x + pan.x).coerceIn(-size.width * 0.9f, size.width * 0.9f),
                                y = (panOffset.y + pan.y).coerceIn(-size.height * 0.9f, size.height * 0.9f),
                            )
                        }
                    }
                },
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
                        .graphicsLayer(
                            scaleX = zoomScale,
                            scaleY = zoomScale,
                            translationX = panOffset.x,
                            translationY = panOffset.y,
                        )
                        .pointerInput(isTakeoverActive, isTeammateMode, zoomScale, panOffset) {
                            detectTapGestures { offset ->
                                if (isTeammateMode) return@detectTapGestures
                                if (!isTakeoverActive) {
                                    tapHint = "Tap 'Take Over' below to click & type directly."
                                    return@detectTapGestures
                                }
                                mapZoomedTapToNormalized(offset, size, zoomScale, panOffset)?.let { (nx, ny) ->
                                    tapHint = ""
                                    onTapNormalized(nx, ny)
                                }
                            }
                        },
                )
            } else {
                Column(
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(10.dp),
                    modifier = Modifier.padding(24.dp),
                ) {
                    Icon(Icons.Rounded.Language, contentDescription = null, tint = Color(0xFF6B7280), modifier = Modifier.size(44.dp))
                    Text(
                        text = if (isEnded) "Browser session ended" else "Connecting to live browser viewport...",
                        color = PureWhite,
                        style = MaterialTheme.typography.titleSmall,
                    )
                    if (!isTeammateMode) {
                        Button(
                            onClick = onStartInteractiveBrowser,
                            colors = ButtonDefaults.buttonColors(containerColor = MarvelRed, contentColor = PureWhite),
                            shape = RoundedCornerShape(12.dp),
                        ) {
                            Text("Launch Interactive Browser")
                        }
                    }
                }
            }

            // Floating zoom controls in bottom-right corner of viewport
            Row(
                modifier = Modifier
                    .align(Alignment.BottomEnd)
                    .padding(10.dp)
                    .background(Color(0xCC161B26), RoundedCornerShape(999.dp))
                    .padding(horizontal = 4.dp, vertical = 2.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                IconButton(
                    onClick = {
                        zoomScale = (zoomScale - 0.5f).coerceAtLeast(1f)
                        if (zoomScale <= 1.02f) panOffset = Offset.Zero
                    },
                    modifier = Modifier.size(32.dp),
                ) {
                    Icon(Icons.Rounded.Remove, contentDescription = "Zoom out", tint = PureWhite, modifier = Modifier.size(16.dp))
                }
                Text(
                    text = "${"%.1f".format(zoomScale)}x",
                    color = PureWhite,
                    style = MaterialTheme.typography.labelSmall,
                    modifier = Modifier.padding(horizontal = 4.dp),
                )
                IconButton(
                    onClick = { zoomScale = (zoomScale + 0.5f).coerceAtMost(3.5f) },
                    modifier = Modifier.size(32.dp),
                ) {
                    Icon(Icons.Rounded.Add, contentDescription = "Zoom in", tint = PureWhite, modifier = Modifier.size(16.dp))
                }
            }
        }

        val bannerMsg = tapHint.ifBlank { notice }
        if (bannerMsg.isNotBlank()) {
            Text(
                text = bannerMsg,
                color = Color(0xFFFCA5A5),
                style = MaterialTheme.typography.labelMedium,
                modifier = Modifier.padding(horizontal = 14.dp, vertical = 4.dp),
            )
        }

        // Clean aligned controls dock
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
                            horizontalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            OutlinedTextField(
                                value = typeDraft,
                                onValueChange = { typeDraft = it },
                                placeholder = { Text("Type text into clicked field...") },
                                singleLine = true,
                                shape = RoundedCornerShape(12.dp),
                                modifier = Modifier.weight(1f),
                            )
                            IconButton(
                                onClick = { onSendKey("Backspace") },
                                modifier = Modifier.size(40.dp),
                            ) {
                                Icon(Icons.AutoMirrored.Rounded.Backspace, contentDescription = "Backspace", tint = InkBlack)
                            }
                            IconButton(
                                onClick = {
                                    if (typeDraft.isNotBlank()) {
                                        onSendType(typeDraft + "\n")
                                        typeDraft = ""
                                    } else {
                                        onSendKey("Enter")
                                    }
                                },
                                modifier = Modifier.size(40.dp),
                            ) {
                                Icon(Icons.AutoMirrored.Rounded.Send, contentDescription = "Send input", tint = MarvelRed)
                            }
                        }
                    }

                    FlowRow(
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        if (isEnded) {
                            Button(
                                onClick = onStartInteractiveBrowser,
                                colors = ButtonDefaults.buttonColors(containerColor = MarvelRed, contentColor = PureWhite),
                                shape = RoundedCornerShape(12.dp),
                                modifier = Modifier.defaultMinSize(minHeight = 44.dp),
                            ) {
                                Icon(Icons.Rounded.PlayArrow, contentDescription = null, modifier = Modifier.size(18.dp))
                                Spacer(Modifier.width(6.dp))
                                Text("New Interactive Browser")
                            }
                        } else if (!isTakeoverActive) {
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
                                onClick = onScrollUp,
                                border = BorderStroke(1.dp, HairlineBorder),
                                shape = RoundedCornerShape(12.dp),
                                modifier = Modifier.defaultMinSize(minHeight = 44.dp),
                            ) {
                                Icon(Icons.Rounded.ArrowUpward, contentDescription = "Scroll up", modifier = Modifier.size(16.dp), tint = InkBlack)
                                Spacer(Modifier.width(3.dp))
                                Text("Up", color = InkBlack)
                            }
                            OutlinedButton(
                                onClick = onScrollDown,
                                border = BorderStroke(1.dp, HairlineBorder),
                                shape = RoundedCornerShape(12.dp),
                                modifier = Modifier.defaultMinSize(minHeight = 44.dp),
                            ) {
                                Icon(Icons.Rounded.ArrowDownward, contentDescription = "Scroll down", modifier = Modifier.size(16.dp), tint = InkBlack)
                                Spacer(Modifier.width(3.dp))
                                Text("Down", color = InkBlack)
                            }
                        }
                        if (!isEnded) {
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
}
