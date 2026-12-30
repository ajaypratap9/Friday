package com.ajay.friday.call

import android.content.Context
import android.media.AudioAttributes
import android.media.MediaPlayer
import android.os.Build
import android.os.VibrationEffect
import android.os.Vibrator
import android.os.VibratorManager
import com.ajay.friday.R

/**
 * Plays FRIDAY's custom incoming-call ringtone (`R.raw.sunflower_spiderman`) and synced ring
 * haptics while an incoming call invite is actively ringing, stopping immediately upon answer/decline.
 */
object CallRingtoneController {
    @Volatile
    private var mediaPlayer: MediaPlayer? = null

    @Volatile
    private var ringing = false

    fun isPlaying() = runCatching { mediaPlayer?.isPlaying == true }.getOrDefault(false)

    @Synchronized
    fun startRinging(context: Context) {
        if (ringing) return
        ringing = true
        val appCtx = context.applicationContext
        runCatching {
            val afd = appCtx.resources.openRawResourceFd(R.raw.sunflower_spiderman)
            val player = MediaPlayer().apply {
                setAudioAttributes(
                    AudioAttributes.Builder()
                        .setUsage(AudioAttributes.USAGE_NOTIFICATION_RINGTONE)
                        .setContentType(AudioAttributes.CONTENT_TYPE_MUSIC)
                        .build()
                )
                setDataSource(afd.fileDescriptor, afd.startOffset, afd.length)
                afd.close()
                isLooping = true
                setVolume(0.95f, 0.95f)
                prepare()
                start()
            }
            mediaPlayer = player
        }
        runCatching {
            val vibrator = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                (appCtx.getSystemService(Context.VIBRATOR_MANAGER_SERVICE) as? VibratorManager)?.defaultVibrator
            } else {
                @Suppress("DEPRECATION")
                appCtx.getSystemService(Context.VIBRATOR_SERVICE) as? Vibrator
            }
            if (vibrator?.hasVibrator() == true) {
                val pattern = longArrayOf(0L, 320L, 180L, 260L, 650L)
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
                    vibrator.vibrate(VibrationEffect.createWaveform(pattern, 0))
                } else {
                    @Suppress("DEPRECATION")
                    vibrator.vibrate(pattern, 0)
                }
            }
        }
    }

    @Synchronized
    fun stopRinging(context: Context? = null) {
        ringing = false
        val player = mediaPlayer
        mediaPlayer = null
        if (player != null) {
            runCatching { if (player.isPlaying) player.stop() }
            runCatching { player.release() }
        }
        if (context != null) {
            val appCtx = context.applicationContext
            runCatching {
                val vibrator = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
                    (appCtx.getSystemService(Context.VIBRATOR_MANAGER_SERVICE) as? VibratorManager)?.defaultVibrator
                } else {
                    @Suppress("DEPRECATION")
                    appCtx.getSystemService(Context.VIBRATOR_SERVICE) as? Vibrator
                }
                vibrator?.cancel()
            }
        }
    }
}
