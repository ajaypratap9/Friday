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
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.ajay.friday.R
import com.ajay.friday.data.DeliveryStage
import com.ajay.friday.data.MessageEntity
import com.ajay.friday.theme.AmberBg
import com.ajay.friday.theme.AmberPending
import com.ajay.friday.theme.HairlineBorder
import com.ajay.friday.theme.InkBlack
import com.ajay.friday.theme.InkMuted
import com.ajay.friday.theme.MarvelDarkRed
import com.ajay.friday.theme.MarvelRed
import com.ajay.friday.theme.MarvelSoftRed
import com.ajay.friday.theme.PureWhite

@Composable
fun ChatScreen(
    threadId: String,
    greetingTitle: String = "Hii Sir",
    messages: List<MessageEntity>,
    pendingOutboxCount: Int,
    attachmentName: String?,
    isReplying: Boolean,
    statusNotice: String,
    onDismissNotice: () -> Unit,
    onPickFile: () -> Unit,
    onClearAttachment: () -> Unit,
    onSendMessage: (String) -> Unit,
) {
    var draft by remember(threadId) { mutableStateOf("") }
    val listState = rememberLazyListState()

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
            // Subtle status pill only when queued offline or status error exists
            AnimatedVisibility(visible = pendingOutboxCount > 0 || statusNotice.isNotBlank()) {
                Surface(
                    color = if (pendingOutboxCount > 0) AmberBg else MarvelSoftRed,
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
                            text = if (pendingOutboxCount > 0) "$pendingOutboxCount message waiting to sync" else statusNotice,
                            color = if (pendingOutboxCount > 0) AmberPending else MarvelDarkRed,
                            style = MaterialTheme.typography.labelLarge,
                            modifier = Modifier.weight(1f),
                        )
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
                        Image(
                            painter = painterResource(id = R.drawable.friday_profile),
                            contentDescription = "FRIDAY profile picture",
                            contentScale = ContentScale.Crop,
                            modifier = Modifier
                                .size(96.dp)
                                .clip(CircleShape)
                                .border(2.dp, MarvelRed, CircleShape),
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
                            text = "How can I help you?",
                            color = InkMuted,
                            style = MaterialTheme.typography.bodyLarge,
                        )
                    }
                }
            } else {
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
                        AnimatedVisibility(
                            visible = true,
                            enter = fadeIn(tween(180)) + slideInVertically(tween(200)) { it / 6 },
                        ) {
                            ChatBubbleRow(msg = msg, isAi = isAi)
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
                    if (!attachmentName.isNullOrBlank()) {
                        Surface(
                            color = MarvelSoftRed,
                            shape = RoundedCornerShape(10.dp),
                            modifier = Modifier.padding(start = 6.dp, end = 6.dp, bottom = 6.dp),
                        ) {
                            Row(
                                modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(6.dp),
                            ) {
                                Text(
                                    text = attachmentName,
                                    color = MarvelDarkRed,
                                    style = MaterialTheme.typography.labelMedium,
                                )
                                IconButton(
                                    onClick = onClearAttachment,
                                    modifier = Modifier.size(18.dp),
                                ) {
                                    Icon(Icons.Rounded.Close, contentDescription = "Remove attachment", tint = MarvelDarkRed, modifier = Modifier.size(14.dp))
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
                            onClick = onPickFile,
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

                        val canSend = draft.isNotBlank() || !attachmentName.isNullOrBlank()
                        Surface(
                            color = if (canSend && !isReplying) MarvelRed else HairlineBorder,
                            shape = CircleShape,
                            modifier = Modifier.size(40.dp),
                        ) {
                            IconButton(
                                onClick = {
                                    if (canSend && !isReplying) {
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
private fun ChatBubbleRow(msg: MessageEntity, isAi: Boolean) {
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
                modifier = Modifier.widthIn(max = 320.dp),
            ) {
                Column(
                    modifier = Modifier.padding(horizontal = 14.dp, vertical = 10.dp),
                    verticalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    Text(text = msg.body, style = MaterialTheme.typography.bodyLarge, color = InkBlack)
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
                modifier = Modifier.widthIn(max = 300.dp),
            ) {
                Column(
                    modifier = Modifier.padding(horizontal = 14.dp, vertical = 10.dp),
                    verticalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    if (!msg.artifactId.isNullOrBlank()) {
                        Surface(
                            color = PureWhite.copy(alpha = 0.18f),
                            shape = RoundedCornerShape(8.dp),
                        ) {
                            Text(
                                text = msg.artifactId,
                                color = PureWhite,
                                style = MaterialTheme.typography.labelMedium,
                                modifier = Modifier.padding(horizontal = 8.dp, vertical = 3.dp),
                            )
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
