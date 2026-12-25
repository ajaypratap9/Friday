package com.ajay.friday.ui

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material.icons.rounded.ArrowUpward
import androidx.compose.material.icons.rounded.AttachFile
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.Description
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.ajay.friday.R
import com.ajay.friday.data.DeliveryStage
import com.ajay.friday.data.MessageEntity
import com.ajay.friday.sync.RemoteTakeoverFrame
import com.ajay.friday.theme.AmberBg
import com.ajay.friday.theme.AmberPending
import com.ajay.friday.theme.HairlineBorder
import com.ajay.friday.theme.InkBlack
import com.ajay.friday.theme.InkMuted
import com.ajay.friday.theme.MarvelDarkRed
import com.ajay.friday.theme.MarvelRed
import com.ajay.friday.theme.MarvelSoftRed
import com.ajay.friday.theme.PureWhite

data class AttachmentDraft(
    val name: String,
    val mimeType: String,
    val sizeBytes: Long = 0L,
    val base64Data: String = "",
    val textExcerpt: String = "",
    val imageBitmap: ImageBitmap? = null,
)

@Composable
fun ChatScreen(
    threadId: String,
    greetingTitle: String = "Hii Sir",
    greetingSubtitle: String = "How can I help you?",
    messages: List<MessageEntity>,
    pendingOutboxCount: Int,
    attachmentName: String?,
    pendingAttachment: AttachmentDraft? = null,
    sentAttachmentThumbs: Map<String, ImageBitmap> = emptyMap(),
    activeBrowserTaskId: String = "",
    activeBrowserFrame: RemoteTakeoverFrame? = null,
    activeBrowserOriginUrl: String = "",
    isAdmin: Boolean = true,
    canTakeover: Boolean = isAdmin,
    offlineMode: Boolean = false,
    isReplying: Boolean,
    statusNotice: String,
    onDismissNotice: () -> Unit,
    onRetryOrClearSync: () -> Unit = {},
    onPickFile: () -> Unit,
    onClearAttachment: () -> Unit,
    onSendMessage: (String) -> Unit,
    onOpenBrowserFullscreen: () -> Unit = {},
    onQuickTakeoverBrowser: () -> Unit = {},
) {
    var draft by remember(threadId) { mutableStateOf("") }
    val listState = rememberLazyListState()
    val view = LocalView.current

    LaunchedEffect(messages.size, isReplying) {
        if (messages.isNotEmpty()) {
            listState.animateScrollToItem(messages.size - 1)
        }
    }

    BoxWithConstraints(
        modifier = Modifier
            .fillMaxSize()
            .imePadding()
            .navigationBarsPadding(),
    ) {
        // Cap composer growth cleanly at <= half the available screen height
        val maxComposerHeight = (maxHeight * 0.48f).coerceAtLeast(120.dp)

        Column(modifier = Modifier.fillMaxSize()) {
            // Subtle status pill ONLY when offline mode has queued drafts, or an explicit error notice exists
            val showSyncBanner = offlineMode && pendingOutboxCount > 0
            AnimatedVisibility(visible = showSyncBanner || statusNotice.isNotBlank()) {
                Surface(
                    color = if (showSyncBanner) AmberBg else MarvelSoftRed,
                    shape = RoundedCornerShape(12.dp),
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 14.dp, vertical = 6.dp),
                ) {
                    Row(
                        modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.SpaceBetween,
                    ) {
                        Text(
                            text = if (showSyncBanner) "$pendingOutboxCount message waiting to sync" else statusNotice,
                            color = if (showSyncBanner) AmberPending else MarvelDarkRed,
                            style = MaterialTheme.typography.labelLarge,
                            modifier = Modifier.weight(1f),
                        )
                        if (showSyncBanner) {
                            TextButton(onClick = onRetryOrClearSync) {
                                Text("Clear", color = AmberPending, style = MaterialTheme.typography.labelMedium)
                            }
                        }
                        if (statusNotice.isNotBlank()) {
                            IconButton(onClick = onDismissNotice, modifier = Modifier.size(24.dp)) {
                                Icon(Icons.Rounded.Close, contentDescription = "Dismiss notice", tint = MarvelDarkRed, modifier = Modifier.size(16.dp))
                            }
                        }
                    }
                }
            }

            // Center empty state OR message stream
            if (messages.isEmpty() && !isReplying) {
                Box(
                    modifier = Modifier
                        .weight(1f)
                        .fillMaxWidth()
                        .padding(horizontal = 24.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    Column(
                        horizontalAlignment = Alignment.CenterHorizontally,
                        verticalArrangement = Arrangement.Center,
                    ) {
                        LoopingVideoAvatar(
                            rawResId = R.raw.friday_live,
                            size = 116.dp,
                            contentDescriptionText = "FRIDAY profile picture",
                        )
                        Spacer(Modifier.height(18.dp))
                        Text(
                            text = greetingTitle,
                            color = InkBlack,
                            style = MaterialTheme.typography.titleLarge,
                            fontWeight = FontWeight.Bold,
                        )
                        Spacer(Modifier.height(6.dp))
                        Text(
                            text = greetingSubtitle.ifBlank { "How can I help you?" },
                            color = InkMuted,
                            style = MaterialTheme.typography.bodyLarge,
                        )
                    }
                }
            } else {
                val animatedIds = remember(threadId) { mutableStateMapOf<String, Boolean>() }
                val initialIds = remember(threadId) {
                    messages.mapTo(mutableSetOf()) { it.messageId }
                }
                LazyColumn(
                    state = listState,
                    modifier = Modifier
                        .weight(1f)
                        .fillMaxWidth()
                        .padding(horizontal = 14.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    item { Spacer(Modifier.height(4.dp)) }
                    items(messages, key = { it.messageId }) { msg ->
                        val isAi = msg.senderDevice.startsWith("friday-ai")
                        val shouldType = isAi &&
                            !initialIds.contains(msg.messageId) &&
                            animatedIds[msg.messageId] != true &&
                            (System.currentTimeMillis() - msg.createdUtc) < 15_000L
                        AnimatedVisibility(
                            visible = true,
                            enter = fadeIn(tween(180)) + slideInVertically(tween(200)) { it / 6 },
                        ) {
                            ChatBubbleRow(
                                msg = msg,
                                isAi = isAi,
                                animateReveal = shouldType,
                                onRevealComplete = { animatedIds[msg.messageId] = true },
                                sentThumb = sentAttachmentThumbs[msg.clientId],
                            )
                        }
                    }
                    if (activeBrowserTaskId.isNotBlank()) {
                        item(key = "live-browser-$activeBrowserTaskId") {
                            LiveBrowserChatCard(
                                frame = activeBrowserFrame,
                                taskId = activeBrowserTaskId,
                                originUrl = activeBrowserOriginUrl,
                                isAdmin = isAdmin,
                                canTakeover = canTakeover,
                                onOpenFullscreen = onOpenBrowserFullscreen,
                                onQuickTakeover = onQuickTakeoverBrowser,
                            )
                        }
                    }
                    if (isReplying) {
                        item {
                            ThinkingRow()
                        }
                    }
                    item { Spacer(Modifier.height(4.dp)) }
                }
            }

            // Muse AI style expanding bottom composer
            Surface(
                color = PureWhite,
                shape = RoundedCornerShape(24.dp),
                border = BorderStroke(1.dp, HairlineBorder),
                shadowElevation = 2.dp,
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 12.dp, vertical = 10.dp),
            ) {
                Column(modifier = Modifier.padding(horizontal = 8.dp, vertical = 6.dp)) {
                    val activePreviewName = pendingAttachment?.name ?: attachmentName
                    if (!activePreviewName.isNullOrBlank()) {
                        Surface(
                            color = MarvelSoftRed,
                            shape = RoundedCornerShape(14.dp),
                            border = BorderStroke(1.dp, MarvelRed.copy(alpha = 0.25f)),
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(start = 4.dp, end = 4.dp, bottom = 8.dp),
                        ) {
                            Row(
                                modifier = Modifier.padding(8.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(10.dp),
                            ) {
                                if (pendingAttachment?.imageBitmap != null) {
                                    Image(
                                        bitmap = pendingAttachment.imageBitmap,
                                        contentDescription = "Attachment thumbnail",
                                        contentScale = ContentScale.Crop,
                                        modifier = Modifier
                                            .size(52.dp)
                                            .clip(RoundedCornerShape(10.dp)),
                                    )
                                } else {
                                    Surface(
                                        color = MarvelRed,
                                        shape = RoundedCornerShape(10.dp),
                                        modifier = Modifier.size(44.dp),
                                    ) {
                                        Box(contentAlignment = Alignment.Center) {
                                            Icon(
                                                imageVector = Icons.Rounded.Description,
                                                contentDescription = null,
                                                tint = PureWhite,
                                                modifier = Modifier.size(22.dp),
                                            )
                                        }
                                    }
                                }
                                Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                                    Text(
                                        text = activePreviewName,
                                        color = MarvelDarkRed,
                                        style = MaterialTheme.typography.labelLarge,
                                        fontWeight = FontWeight.Bold,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                    val sub = buildString {
                                        val kb = (pendingAttachment?.sizeBytes ?: 0L) / 1024L
                                        val mimeLabel = pendingAttachment?.mimeType?.substringAfterLast('/')?.uppercase().orEmpty()
                                        if (mimeLabel.isNotBlank()) append(mimeLabel)
                                        if (kb > 0) append(" • ${kb} KB")
                                        val ex = pendingAttachment?.textExcerpt?.replace("\n", " ")?.take(48).orEmpty()
                                        if (ex.isNotBlank()) append(" — $ex")
                                    }.ifBlank { "Attached file ready to inspect" }
                                    Text(
                                        text = sub,
                                        color = InkMuted,
                                        style = MaterialTheme.typography.labelSmall,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                }
                                IconButton(
                                    onClick = {
                                        FridayHaptics.tap(view)
                                        onClearAttachment()
                                    },
                                    modifier = Modifier.size(26.dp),
                                ) {
                                    Icon(Icons.Rounded.Close, contentDescription = "Remove attachment", tint = MarvelDarkRed, modifier = Modifier.size(16.dp))
                                }
                            }
                        }
                    }

                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.Bottom,
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        IconButton(
                            onClick = {
                                FridayHaptics.tap(view)
                                onPickFile()
                            },
                            modifier = Modifier
                                .size(40.dp)
                                .semantics { contentDescription = "Attach file" },
                        ) {
                            Icon(
                                imageVector = Icons.Rounded.AttachFile,
                                contentDescription = null,
                                tint = InkMuted,
                            )
                        }

                        Box(
                            modifier = Modifier
                                .weight(1f)
                                .heightIn(min = 42.dp, max = maxComposerHeight)
                                .verticalScroll(rememberScrollState())
                                .padding(vertical = 10.dp, horizontal = 4.dp),
                            contentAlignment = Alignment.CenterStart,
                        ) {
                            if (draft.isEmpty()) {
                                Text(
                                    text = "Message FRIDAY...",
                                    color = InkMuted,
                                    style = MaterialTheme.typography.bodyLarge,
                                )
                            }
                            BasicTextField(
                                value = draft,
                                onValueChange = { draft = it },
                                textStyle = MaterialTheme.typography.bodyLarge.copy(color = InkBlack),
                                cursorBrush = SolidColor(MarvelRed),
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .semantics { contentDescription = "Chat message input" },
                            )
                        }

                        val canSend = draft.isNotBlank() || !attachmentName.isNullOrBlank() || pendingAttachment != null
                        Surface(
                            color = if (canSend && !isReplying) MarvelRed else HairlineBorder,
                            shape = CircleShape,
                            modifier = Modifier.size(40.dp),
                        ) {
                            IconButton(
                                onClick = {
                                    if (canSend && !isReplying) {
                                        FridayHaptics.confirm(view)
                                        onSendMessage(draft.trim())
                                        draft = ""
                                    }
                                },
                                enabled = canSend && !isReplying,
                                modifier = Modifier.semantics { contentDescription = "Send message to outbox" },
                            ) {
                                if (isReplying) {
                                    CircularProgressIndicator(
                                        color = MarvelRed,
                                        strokeWidth = 2.dp,
                                        modifier = Modifier.size(16.dp),
                                    )
                                } else {
                                    Icon(
                                        imageVector = Icons.Rounded.ArrowUpward,
                                        contentDescription = null,
                                        tint = if (canSend) PureWhite else InkMuted,
                                        modifier = Modifier.size(20.dp),
                                    )
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun ChatBubbleRow(
    msg: MessageEntity,
    isAi: Boolean,
    animateReveal: Boolean = false,
    onRevealComplete: () -> Unit = {},
    sentThumb: ImageBitmap? = null,
) {
    var shownBody by remember(msg.messageId, animateReveal, msg.body) {
        mutableStateOf(if (animateReveal && msg.body.length > 16) "" else msg.body)
    }
    LaunchedEffect(msg.messageId, animateReveal, msg.body) {
        if (animateReveal && msg.body.length > 16) {
            val total = msg.body.length
            val chunk = maxOf(3, total / 55)
            var idx = chunk
            while (idx < total) {
                shownBody = msg.body.substring(0, idx)
                kotlinx.coroutines.delay(14L)
                idx += chunk
            }
            shownBody = msg.body
            onRevealComplete()
        } else {
            shownBody = msg.body
        }
    }

    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = if (isAi) Arrangement.Start else Arrangement.End,
        verticalAlignment = Alignment.Top,
    ) {
        if (isAi) {
            Image(
                painter = painterResource(id = R.drawable.friday_profile),
                contentDescription = null,
                contentScale = ContentScale.Crop,
                modifier = Modifier
                    .size(28.dp)
                    .clip(CircleShape)
                    .border(1.dp, MarvelRed.copy(alpha = 0.6f), CircleShape),
            )
            Spacer(Modifier.width(8.dp))
            Surface(
                color = PureWhite,
                shape = RoundedCornerShape(18.dp),
                border = BorderStroke(1.dp, HairlineBorder),
                modifier = Modifier.fillMaxWidth(0.92f),
            ) {
                Column(
                    modifier = Modifier.padding(horizontal = 14.dp, vertical = 12.dp),
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    RichMarkdownContent(markdown = shownBody, textColor = InkBlack)
                    val modelTag = msg.senderDevice.removePrefix("friday-ai").trim(' ', '(', ')')
                    if (modelTag.isNotBlank()) {
                        Text(text = modelTag, style = MaterialTheme.typography.labelMedium, color = InkMuted)
                    }
                }
            }
        } else {
            Surface(
                color = MarvelRed,
                shape = RoundedCornerShape(18.dp),
                modifier = Modifier.widthIn(max = 310.dp),
            ) {
                Column(
                    modifier = Modifier.padding(horizontal = 14.dp, vertical = 10.dp),
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    if (sentThumb != null) {
                        Image(
                            bitmap = sentThumb,
                            contentDescription = "Attached preview",
                            contentScale = ContentScale.Crop,
                            modifier = Modifier
                                .fillMaxWidth()
                                .height(150.dp)
                                .clip(RoundedCornerShape(12.dp)),
                        )
                    }
                    if (!msg.artifactId.isNullOrBlank()) {
                        Surface(
                            color = PureWhite.copy(alpha = 0.18f),
                            shape = RoundedCornerShape(8.dp),
                        ) {
                            Row(
                                modifier = Modifier.padding(horizontal = 8.dp, vertical = 4.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(6.dp),
                            ) {
                                Icon(Icons.Rounded.Description, contentDescription = null, tint = PureWhite, modifier = Modifier.size(14.dp))
                                Text(
                                    text = msg.artifactId,
                                    color = PureWhite,
                                    style = MaterialTheme.typography.labelMedium,
                                )
                            }
                        }
                    }
                    if (msg.body.isNotBlank()) {
                        Text(text = msg.body, style = MaterialTheme.typography.bodyLarge, color = PureWhite)
                    }
                    if (msg.deliveryStage == DeliveryStage.QUEUED_LOCAL.name) {
                        Text(
                            text = "Queued",
                            color = PureWhite.copy(alpha = 0.8f),
                            style = MaterialTheme.typography.labelMedium,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun ThinkingRow() {
    val alpha by rememberInfiniteTransition(label = "think").animateFloat(
        initialValue = 0.35f,
        targetValue = 1.0f,
        animationSpec = infiniteRepeatable(tween(700), RepeatMode.Reverse),
        label = "thinkAlpha",
    )
    Row(
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Image(
            painter = painterResource(id = R.drawable.friday_profile),
            contentDescription = null,
            contentScale = ContentScale.Crop,
            modifier = Modifier
                .size(28.dp)
                .alpha(alpha)
                .clip(CircleShape)
                .border(1.dp, MarvelRed, CircleShape),
        )
        Text("FRIDAY is thinking...", color = InkMuted, style = MaterialTheme.typography.bodyMedium)
    }
}
