package com.ajay.friday.call

import android.Manifest
import android.annotation.SuppressLint
import android.content.Context
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.ImageFormat
import android.graphics.Matrix
import android.graphics.Rect
import android.graphics.SurfaceTexture
import android.graphics.YuvImage
import android.hardware.camera2.CameraCaptureSession
import android.hardware.camera2.CameraCharacteristics
import android.hardware.camera2.CameraDevice
import android.hardware.camera2.CameraManager
import android.media.Image
import android.media.ImageReader
import android.os.Handler
import android.os.HandlerThread
import android.util.Size
import android.view.Surface
import android.view.TextureView
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.content.ContextCompat
import java.io.ByteArrayOutputStream
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicLong

/**
 * Full-screen live Camera2 preview for video calls (WhatsApp/FaceTime-like UI)
 * plus ~1 FPS compressed JPEG snapshot callback to feed Gemini Live Vision duplex frames.
 * Degrades cleanly without crashing in Robolectric or devices without camera access.
 */
@Composable
fun LiveCameraPreview(
    mode: CameraFeedMode,
    modifier: Modifier = Modifier,
    onSampledFrame: (ByteArray) -> Unit = {},
) {
    val context = LocalContext.current
    val latestOnFrame by rememberUpdatedState(onSampledFrame)
    val hasPerm = ContextCompat.checkSelfPermission(context, Manifest.permission.CAMERA) ==
        PackageManager.PERMISSION_GRANTED

    if (!hasPerm || mode == CameraFeedMode.OFF) {
        Box(
            modifier = modifier.background(Color(0xFF1E222D)),
            contentAlignment = Alignment.Center,
        ) {
            Text(
                text = if (!hasPerm) "Camera permission required" else "Camera Off",
                color = Color.White,
                style = MaterialTheme.typography.bodyMedium,
            )
        }
        return
    }

    var errorText by remember(mode) { mutableStateOf("") }
    val holder = remember(mode) { Camera2SessionHolder(context.applicationContext, mode) { latestOnFrame(it) } }

    DisposableEffect(mode) {
        onDispose {
            holder.close()
        }
    }

    Box(modifier = modifier.background(Color.Black)) {
        key(mode) {
            AndroidView(
                factory = { ctx ->
                    TextureView(ctx).apply {
                        surfaceTextureListener = object : TextureView.SurfaceTextureListener {
                            override fun onSurfaceTextureAvailable(surface: SurfaceTexture, width: Int, height: Int) {
                                holder.start(this@apply, surface, width, height) { err -> errorText = err }
                            }

                            override fun onSurfaceTextureSizeChanged(surface: SurfaceTexture, width: Int, height: Int) {
                                holder.applyTransform(this@apply, width, height)
                            }

                            override fun onSurfaceTextureDestroyed(surface: SurfaceTexture): Boolean {
                                holder.close()
                                return true
                            }

                            override fun onSurfaceTextureUpdated(surface: SurfaceTexture) = Unit
                        }
                    }
                },
                modifier = Modifier.fillMaxSize(),
            )
        }
        if (errorText.isNotBlank()) {
            Text(
                text = errorText,
                color = Color.White,
                style = MaterialTheme.typography.labelMedium,
                modifier = Modifier.align(Alignment.Center),
            )
        }
    }
}

private class Camera2SessionHolder(
    private val context: Context,
    private val mode: CameraFeedMode,
    private val onFrame: (ByteArray) -> Unit,
) {
    companion object {
        @Volatile
        private var pendingCloseLatch: CountDownLatch? = null
    }

    private var bgThread: HandlerThread? = null
    private var bgHandler: Handler? = null
    private var cameraDevice: CameraDevice? = null
    private var captureSession: CameraCaptureSession? = null
    private var imageReader: ImageReader? = null
    private var previewSize: Size = Size(1280, 720)
    private var sensorOrientation: Int = 0
    @Volatile
    private var closed = false
    private val myCloseLatch = CountDownLatch(1)
    private val lastFrameSentMs = AtomicLong(0L)

    @SuppressLint("MissingPermission")
    fun start(
        textureView: TextureView,
        surfaceTexture: SurfaceTexture,
        viewWidth: Int,
        viewHeight: Int,
        onError: (String) -> Unit,
    ) {
        val prevLatch = pendingCloseLatch
        bgThread = HandlerThread("friday-cam2-${mode.name}").apply { start() }
        val handler = Handler(bgThread!!.looper)
        bgHandler = handler

        handler.post {
            // Wait deterministically for the previous camera lens HAL to finish closing before opening new lens
            runCatching { prevLatch?.await(800, TimeUnit.MILLISECONDS) }
            if (closed) return@post

            runCatching {
                val mgr = context.getSystemService(Context.CAMERA_SERVICE) as? CameraManager
                    ?: run {
                        onError("Camera unavailable")
                        return@post
                    }
                val ids = mgr.cameraIdList
                if (ids.isEmpty()) {
                    onError("No camera sensor found")
                    return@post
                }
                val wantFacing = if (mode == CameraFeedMode.REAR) {
                    CameraCharacteristics.LENS_FACING_BACK
                } else {
                    CameraCharacteristics.LENS_FACING_FRONT
                }
                val chosenId = ids.firstOrNull { id ->
                    val chars = mgr.getCameraCharacteristics(id)
                    chars.get(CameraCharacteristics.LENS_FACING) == wantFacing
                } ?: ids.first()

                val chars = mgr.getCameraCharacteristics(chosenId)
                sensorOrientation = chars.get(CameraCharacteristics.SENSOR_ORIENTATION) ?: 0
                val map = chars.get(CameraCharacteristics.SCALER_STREAM_CONFIGURATION_MAP)
                val sizes = map?.getOutputSizes(SurfaceTexture::class.java)?.toList().orEmpty()
                previewSize = sizes.firstOrNull { it.width in 720..1280 && it.height in 480..960 }
                    ?: sizes.firstOrNull()
                    ?: Size(640, 480)

                surfaceTexture.setDefaultBufferSize(previewSize.width, previewSize.height)
                textureView.post { applyTransform(textureView, viewWidth, viewHeight) }

                imageReader = ImageReader.newInstance(640, 480, ImageFormat.YUV_420_888, 2).apply {
                    setOnImageAvailableListener({ reader ->
                        val img = runCatching { reader.acquireLatestImage() }.getOrNull() ?: return@setOnImageAvailableListener
                        try {
                            val now = System.currentTimeMillis()
                            if (now - lastFrameSentMs.get() >= 1000L) {
                                lastFrameSentMs.set(now)
                                yuvToJpeg(img)?.let(onFrame)
                            }
                        } finally {
                            img.close()
                        }
                    }, handler)
                }

                mgr.openCamera(chosenId, object : CameraDevice.StateCallback() {
                    override fun onOpened(camera: CameraDevice) {
                        if (closed) {
                            camera.close()
                            myCloseLatch.countDown()
                            return
                        }
                        cameraDevice = camera
                        runCatching {
                            val previewSurface = Surface(surfaceTexture)
                            val readerSurface = imageReader!!.surface
                            val req = camera.createCaptureRequest(CameraDevice.TEMPLATE_PREVIEW).apply {
                                addTarget(previewSurface)
                                addTarget(readerSurface)
                            }
                            @Suppress("DEPRECATION")
                            camera.createCaptureSession(
                                listOf(previewSurface, readerSurface),
                                object : CameraCaptureSession.StateCallback() {
                                    override fun onConfigured(session: CameraCaptureSession) {
                                        if (closed) {
                                            session.close()
                                            return
                                        }
                                        captureSession = session
                                        runCatching {
                                            session.setRepeatingRequest(req.build(), null, handler)
                                        }
                                    }

                                    override fun onConfigureFailed(session: CameraCaptureSession) {
                                        onError("Camera session config failed")
                                    }
                                },
                                handler,
                            )
                        }.onFailure {
                            onError(it.message ?: "Camera error")
                        }
                    }

                    override fun onClosed(camera: CameraDevice) {
                        myCloseLatch.countDown()
                    }

                    override fun onDisconnected(camera: CameraDevice) {
                        camera.close()
                        myCloseLatch.countDown()
                    }

                    override fun onError(camera: CameraDevice, error: Int) {
                        camera.close()
                        myCloseLatch.countDown()
                        onError("Camera error $error")
                    }
                }, handler)
            }.onFailure {
                onError(it.message ?: "Camera unavailable")
            }
        }
    }

    fun applyTransform(textureView: TextureView, viewWidth: Int, viewHeight: Int) {
        if (viewWidth <= 0 || viewHeight <= 0) return
        val matrix = Matrix()
        val cx = viewWidth / 2f
        val cy = viewHeight / 2f
        val bw = previewSize.height.toFloat().coerceAtLeast(1f)
        val bh = previewSize.width.toFloat().coerceAtLeast(1f)
        val scale = maxOf(viewWidth / bw, viewHeight / bh)
        matrix.setScale(scale * (bw / viewWidth), scale * (bh / viewHeight), cx, cy)
        textureView.setTransform(matrix)
    }

    private fun yuvToJpeg(image: Image): ByteArray? = runCatching {
        val w = image.width
        val h = image.height
        val yPlane = image.planes[0]
        val uPlane = image.planes[1]
        val vPlane = image.planes[2]
        val yBuf = yPlane.buffer
        val uBuf = uPlane.buffer
        val vBuf = vPlane.buffer
        val nv21 = ByteArray(w * h * 3 / 2)
        val yRowStride = yPlane.rowStride
        var outIdx = 0
        for (row in 0 until h) {
            yBuf.position(row * yRowStride)
            yBuf.get(nv21, outIdx, w)
            outIdx += w
        }
        val uvRowStride = vPlane.rowStride
        val uvPixelStride = vPlane.pixelStride
        for (row in 0 until h / 2) {
            for (col in 0 until w / 2) {
                val vuPos = row * uvRowStride + col * uvPixelStride
                nv21[outIdx++] = vBuf.get(vuPos)
                nv21[outIdx++] = uBuf.get(vuPos)
            }
        }
        val yuv = YuvImage(nv21, ImageFormat.NV21, w, h, null)
        val rawBaos = ByteArrayOutputStream()
        yuv.compressToJpeg(Rect(0, 0, w, h), 65, rawBaos)
        val decoded = BitmapFactory.decodeByteArray(rawBaos.toByteArray(), 0, rawBaos.size()) ?: return null
        val rotMatrix = Matrix().apply { postRotate(sensorOrientation.toFloat()) }
        val rotated = Bitmap.createBitmap(decoded, 0, 0, decoded.width, decoded.height, rotMatrix, true)
        if (rotated != decoded) decoded.recycle()
        val finalBaos = ByteArrayOutputStream()
        rotated.compress(Bitmap.CompressFormat.JPEG, 60, finalBaos)
        rotated.recycle()
        finalBaos.toByteArray()
    }.getOrNull()

    fun close() {
        if (closed) return
        closed = true
        pendingCloseLatch = myCloseLatch
        val cam = cameraDevice
        cameraDevice = null
        runCatching { captureSession?.close() }
        captureSession = null
        if (cam != null) {
            runCatching { cam.close() }.onFailure { myCloseLatch.countDown() }
        } else {
            myCloseLatch.countDown()
        }
        runCatching { imageReader?.close() }
        imageReader = null
        runCatching { bgThread?.quitSafely() }
        bgThread = null
        bgHandler = null
    }
}
