package com.ajay.friday.ui

import android.media.MediaPlayer
import android.net.Uri
import android.view.Surface
import android.view.TextureView
import androidx.annotation.RawRes
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.scale
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import com.ajay.friday.R
import com.ajay.friday.theme.CanvasOffWhite
import com.ajay.friday.theme.InkBlack
import com.ajay.friday.theme.InkMuted
import com.ajay.friday.theme.MarvelRed
import com.ajay.friday.theme.PureWhite
import kotlinx.coroutines.delay

/**
 * Displays a circular muted looping MP4 avatar (`friday_live.mp4`) with `friday_profile`
 * crisp image underneath so transitions and test environments stay seamless.
 */
@Composable
fun LoopingVideoAvatar(
    @RawRes rawResId: Int = R.raw.friday_live,
    size: Dp = 112.dp,
    borderColor: Color = MarvelRed,
    contentDescriptionText: String = "FRIDAY profile picture",
) {
    val context = LocalContext.current
    var videoReady by remember(rawResId) { mutableStateOf(false) }
    val activePlayer = remember { mutableStateOf<MediaPlayer?>(null) }

    DisposableEffect(rawResId) {
        onDispose {
            runCatching { activePlayer.value?.stop() }
            runCatching { activePlayer.value?.release() }
            activePlayer.value = null
        }
    }

    Box(
        contentAlignment = Alignment.Center,
        modifier = Modifier
            .size(size)
            .clip(CircleShape)
            .border(2.dp, borderColor, CircleShape)
            .background(PureWhite)
            .semantics { this.contentDescription = contentDescriptionText },
    ) {
        Image(
            painter = painterResource(id = R.drawable.friday_profile),
            contentDescription = null,
            contentScale = ContentScale.Crop,
            modifier = Modifier.fillMaxSize(),
        )
        AndroidView(
            factory = { ctx ->
                TextureView(ctx).apply {
                    isOpaque = false
                    surfaceTextureListener = object : TextureView.SurfaceTextureListener {
                        override fun onSurfaceTextureAvailable(
                            surfaceTexture: android.graphics.SurfaceTexture,
                            width: Int,
                            height: Int,
                        ) {
                            runCatching {
                                val mp = MediaPlayer()
                                val uri = Uri.parse("android.resource://${ctx.packageName}/$rawResId")
                                mp.setDataSource(ctx, uri)
                                mp.setSurface(Surface(surfaceTexture))
                                mp.isLooping = true
                                mp.setVolume(0f, 0f)
                                mp.setVideoScalingMode(MediaPlayer.VIDEO_SCALING_MODE_SCALE_TO_FIT_WITH_CROPPING)
                                mp.setOnPreparedListener { player ->
                                    runCatching {
                                        player.start()
                                        videoReady = true
                                    }
                                }
                                mp.setOnErrorListener { _, _, _ ->
                                    videoReady = false
                                    true
                                }
                                mp.prepareAsync()
                                activePlayer.value = mp
                            }
                        }

                        override fun onSurfaceTextureSizeChanged(
                            surface: android.graphics.SurfaceTexture,
                            width: Int,
                            height: Int,
                        ) = Unit

                        override fun onSurfaceTextureDestroyed(surface: android.graphics.SurfaceTexture): Boolean {
                            videoReady = false
                            runCatching { activePlayer.value?.stop() }
                            runCatching { activePlayer.value?.release() }
                            activePlayer.value = null
                            return true
                        }

                        override fun onSurfaceTextureUpdated(surface: android.graphics.SurfaceTexture) = Unit
                    }
                }
            },
            modifier = Modifier
                .fillMaxSize()
                .alpha(if (videoReady) 1f else 0f),
        )
    }
}

/**
 * Crisp Light Marvel splash screen shown briefly on cold app start with FRIDAY logo and wordmark.
 */
@Composable
fun SplashScreenOverlay(
    appTitle: String = "FRIDAY",
    subtitle: String = "Personal AI Workspace",
    onFinished: () -> Unit,
) {
    var expanded by remember { mutableStateOf(false) }
    var dismissing by remember { mutableStateOf(false) }
    val scale by animateFloatAsState(
        targetValue = if (expanded) 1f else 0.90f,
        animationSpec = tween(durationMillis = 380, easing = FastOutSlowInEasing),
        label = "splashScale",
    )
    val alpha by animateFloatAsState(
        targetValue = if (dismissing) 0f else 1f,
        animationSpec = tween(durationMillis = 220),
        label = "splashAlpha",
    )

    LaunchedEffect(Unit) {
        expanded = true
        delay(820L)
        dismissing = true
        delay(220L)
        onFinished()
    }

    Surface(
        color = CanvasOffWhite,
        modifier = Modifier
            .fillMaxSize()
            .alpha(alpha),
    ) {
        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(32.dp)
                .scale(scale),
            verticalArrangement = Arrangement.Center,
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Box(
                contentAlignment = Alignment.Center,
                modifier = Modifier
                    .size(126.dp)
                    .clip(CircleShape)
                    .border(3.dp, MarvelRed, CircleShape)
                    .background(PureWhite),
            ) {
                Image(
                    painter = painterResource(id = R.drawable.friday_profile),
                    contentDescription = "FRIDAY Splash Logo",
                    contentScale = ContentScale.Crop,
                    modifier = Modifier.fillMaxSize(),
                )
            }
            Spacer(Modifier.height(22.dp))
            Text(
                text = appTitle,
                color = InkBlack,
                fontSize = 30.sp,
                fontWeight = FontWeight.ExtraBold,
                letterSpacing = 3.sp,
            )
            Spacer(Modifier.height(6.dp))
            Text(
                text = subtitle,
                color = InkMuted,
                style = MaterialTheme.typography.bodyMedium,
            )
        }
    }
}
