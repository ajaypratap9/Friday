package com.ajay.friday.ui

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.Download
import androidx.compose.material.icons.rounded.InstallMobile
import androidx.compose.material.icons.rounded.Security
import androidx.compose.material.icons.rounded.SystemUpdate
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.ajay.friday.theme.EmeraldGreen
import com.ajay.friday.theme.InkBlack
import com.ajay.friday.theme.InkMuted
import com.ajay.friday.theme.MarvelDarkRed
import com.ajay.friday.theme.MarvelRed
import com.ajay.friday.theme.MarvelSoftRed
import com.ajay.friday.theme.PureWhite
import com.ajay.friday.update.OtaApkMeta
import com.ajay.friday.update.OtaUiState
import java.io.File

/**
 * Clean red/white in-app OTA update card guiding users through
 * Available -> Download -> Install Now -> Allow 'Install from this source' -> Install.
 */
@Composable
fun InAppUpdateCard(
    state: OtaUiState,
    onDownload: (OtaApkMeta) -> Unit,
    onInstall: (OtaApkMeta, File) -> Unit,
    onDismiss: (Int) -> Unit,
    modifier: Modifier = Modifier,
) {
    if (state is OtaUiState.Idle) return

    val (title, subtitle, icon) = when (state) {
        is OtaUiState.Available -> Triple(
            "Update available • v${state.meta.versionName}",
            state.meta.releaseNotes.ifBlank { "Tap Download to get the latest FRIDAY build." },
            Icons.Rounded.SystemUpdate,
        )
        is OtaUiState.Downloading -> Triple(
            "Downloading v${state.meta.versionName}…",
            "Verifying package integrity automatically.",
            Icons.Rounded.Download,
        )
        is OtaUiState.ReadyToInstall -> Triple(
            "Ready to install • v${state.meta.versionName}",
            "Download verified. Tap Install Now to update.",
            Icons.Rounded.InstallMobile,
        )
        is OtaUiState.NeedsInstallPermission -> Triple(
            "Allow install permission",
            "Enable 'Install from this source' and return — update resumes automatically.",
            Icons.Rounded.Security,
        )
        is OtaUiState.Installing -> Triple(
            "Installing v${state.meta.versionName}…",
            "Confirm the Android installer prompt if shown.",
            Icons.Rounded.InstallMobile,
        )
        is OtaUiState.Failed -> Triple(
            "Update needs attention",
            state.message.ifBlank { "Tap Retry to finish updating." },
            Icons.Rounded.SystemUpdate,
        )
        OtaUiState.Idle -> return
    }

    val meta = when (state) {
        is OtaUiState.Available -> state.meta
        is OtaUiState.Downloading -> state.meta
        is OtaUiState.ReadyToInstall -> state.meta
        is OtaUiState.NeedsInstallPermission -> state.meta
        is OtaUiState.Installing -> state.meta
        is OtaUiState.Failed -> state.meta
        OtaUiState.Idle -> return
    }

    val dismissible = state is OtaUiState.Available || state is OtaUiState.Failed
    val accentColor = when (state) {
        is OtaUiState.ReadyToInstall -> EmeraldGreen
        else -> MarvelRed
    }

    Surface(
        color = PureWhite,
        shape = RoundedCornerShape(16.dp),
        border = BorderStroke(1.25.dp, accentColor.copy(alpha = 0.55f)),
        shadowElevation = 3.dp,
        modifier = modifier
            .fillMaxWidth()
            .padding(horizontal = 12.dp, vertical = 8.dp),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 12.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Surface(
                color = MarvelSoftRed,
                shape = RoundedCornerShape(10.dp),
                modifier = Modifier.size(36.dp),
            ) {
                Icon(
                    imageVector = icon,
                    contentDescription = null,
                    tint = accentColor,
                    modifier = Modifier.padding(8.dp),
                )
            }

            Column(modifier = Modifier.weight(1f)) {
                Text(
                    text = title,
                    color = InkBlack,
                    style = MaterialTheme.typography.titleSmall,
                    fontWeight = FontWeight.Bold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                Text(
                    text = subtitle,
                    color = if (state is OtaUiState.Failed) MarvelDarkRed else InkMuted,
                    style = MaterialTheme.typography.bodySmall,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
            }

            when (state) {
                is OtaUiState.Available -> Button(
                    onClick = { onDownload(state.meta) },
                    colors = ButtonDefaults.buttonColors(containerColor = MarvelRed, contentColor = PureWhite),
                    shape = RoundedCornerShape(10.dp),
                    contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                ) {
                    Text("Download", style = MaterialTheme.typography.labelLarge)
                }
                is OtaUiState.Downloading,
                is OtaUiState.Installing -> CircularProgressIndicator(
                    modifier = Modifier.size(22.dp),
                    strokeWidth = 2.5.dp,
                    color = MarvelRed,
                )
                is OtaUiState.ReadyToInstall -> Button(
                    onClick = { onInstall(state.meta, state.apkFile) },
                    colors = ButtonDefaults.buttonColors(containerColor = EmeraldGreen, contentColor = PureWhite),
                    shape = RoundedCornerShape(10.dp),
                    contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                ) {
                    Text("Install Now", style = MaterialTheme.typography.labelLarge)
                }
                is OtaUiState.NeedsInstallPermission -> Button(
                    onClick = { onInstall(state.meta, state.apkFile) },
                    colors = ButtonDefaults.buttonColors(containerColor = MarvelRed, contentColor = PureWhite),
                    shape = RoundedCornerShape(10.dp),
                    contentPadding = PaddingValues(horizontal = 10.dp, vertical = 6.dp),
                ) {
                    Text("Allow & Install", style = MaterialTheme.typography.labelMedium)
                }
                is OtaUiState.Failed -> Button(
                    onClick = { onDownload(state.meta) },
                    colors = ButtonDefaults.buttonColors(containerColor = MarvelRed, contentColor = PureWhite),
                    shape = RoundedCornerShape(10.dp),
                    contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                ) {
                    Text("Retry", style = MaterialTheme.typography.labelLarge)
                }
                OtaUiState.Idle -> Unit
            }

            if (dismissible) {
                Spacer(Modifier.width(0.dp))
                IconButton(
                    onClick = { onDismiss(meta.versionCode) },
                    modifier = Modifier.size(28.dp),
                ) {
                    Icon(
                        imageVector = Icons.Rounded.Close,
                        contentDescription = "Dismiss update notice",
                        tint = InkMuted,
                        modifier = Modifier.size(16.dp),
                    )
                }
            }
        }
    }
}
