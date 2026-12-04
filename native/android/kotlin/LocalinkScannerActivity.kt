package dev.mygo

import android.content.Intent
import android.graphics.Color
import android.graphics.drawable.GradientDrawable
import android.net.Uri
import android.os.Bundle
import android.os.SystemClock
import android.util.Log
import android.util.Size
import android.view.Gravity
import android.view.MotionEvent
import android.view.View
import android.widget.Button
import android.widget.FrameLayout
import android.widget.LinearLayout
import android.widget.TextView
import android.widget.Toast
import androidx.activity.ComponentActivity
import androidx.camera.core.Camera
import androidx.camera.core.CameraSelector
import androidx.camera.core.FocusMeteringAction
import androidx.camera.core.ImageAnalysis
import androidx.camera.core.ImageProxy
import androidx.camera.core.Preview
import androidx.camera.core.UseCaseGroup
import androidx.camera.core.resolutionselector.AspectRatioStrategy
import androidx.camera.core.resolutionselector.ResolutionSelector
import androidx.camera.core.resolutionselector.ResolutionStrategy
import androidx.camera.lifecycle.ProcessCameraProvider
import androidx.camera.view.PreviewView
import androidx.core.content.ContextCompat
import androidx.core.view.ViewCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.doOnLayout
import com.google.zxing.BarcodeFormat
import com.google.zxing.BinaryBitmap
import com.google.zxing.DecodeHintType
import com.google.zxing.MultiFormatReader
import com.google.zxing.PlanarYUVLuminanceSource
import com.google.zxing.ReaderException
import com.google.zxing.common.GlobalHistogramBinarizer
import com.google.zxing.common.HybridBinarizer
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean
import kotlin.math.roundToInt

class LocalinkScannerActivity : ComponentActivity() {
    private val executor = Executors.newSingleThreadExecutor()
    private val decoder = MultiFormatReader().apply {
        setHints(mapOf(
            DecodeHintType.POSSIBLE_FORMATS to listOf(BarcodeFormat.QR_CODE),
            DecodeHintType.TRY_HARDER to true,
            DecodeHintType.ALSO_INVERTED to true,
            DecodeHintType.CHARACTER_SET to "UTF-8"
        ))
    }
    private val scanComplete = AtomicBoolean()
    private var provider: ProcessCameraProvider? = null
    private var luminance = ByteArray(0)
    private var nextInvalidHintAt = 0L
    private lateinit var status: TextView
    private val restorePrompt = Runnable { status.text = SCAN_PROMPT }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val preview = PreviewView(this)
        val layout = FrameLayout(this)
        layout.addView(preview, FrameLayout.LayoutParams(-1, -1))
        addGuide(layout)
        addControls(layout)
        setContentView(layout)

        val future = ProcessCameraProvider.getInstance(this)
        future.addListener({
            preview.doOnLayout {
                if (!isFinishing && !isDestroyed) {
                    try {
                        bindCamera(future.get(), preview)
                    } catch (error: Exception) {
                        Log.w(TAG, "Could not open pairing camera", error)
                        Toast.makeText(this, "无法打开相机", Toast.LENGTH_SHORT).show()
                        finish()
                    }
                }
            }
        }, ContextCompat.getMainExecutor(this))
    }

    private fun addGuide(layout: FrameLayout) {
        val guide = View(this).apply {
            background = GradientDrawable().apply {
                cornerRadius = dp(12).toFloat()
                setStroke(dp(2), WHITE_A10)
            }
        }
        val params = FrameLayout.LayoutParams(0, 0, Gravity.CENTER)
        layout.addView(guide, params)
        layout.addOnLayoutChangeListener { _, left, top, right, bottom, _, _, _, _ ->
            val side = (minOf(right - left, bottom - top) * GUIDE_FRACTION).roundToInt()
            if (params.width != side) {
                params.width = side
                params.height = side
                guide.layoutParams = params
            }
        }
    }

    private fun addControls(layout: FrameLayout) {
        status = TextView(this).apply {
            text = SCAN_PROMPT
            textSize = 14f
            gravity = Gravity.CENTER
            setTextColor(Color.WHITE)
            setPadding(dp(12), dp(8), dp(12), dp(8))
            background = GradientDrawable().apply {
                cornerRadius = dp(8).toFloat()
                setColor(BLACK_A10)
            }
            accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
        }
        val cancel = Button(this).apply {
            setText(android.R.string.cancel)
            setOnClickListener { finish() }
        }
        val controls = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            gravity = Gravity.CENTER_HORIZONTAL
            addView(status, LinearLayout.LayoutParams(-2, -2))
            addView(cancel, LinearLayout.LayoutParams(-2, -2).apply { topMargin = dp(8) })
        }
        val params = FrameLayout.LayoutParams(-2, -2, Gravity.BOTTOM or Gravity.CENTER_HORIZONTAL)
        params.setMargins(dp(16), 0, dp(16), dp(16))
        layout.addView(controls, params)
        ViewCompat.setOnApplyWindowInsetsListener(layout) { _, insets ->
            params.bottomMargin = dp(16) + insets.getInsets(WindowInsetsCompat.Type.navigationBars()).bottom
            controls.layoutParams = params
            insets
        }
    }

    private fun bindCamera(cameraProvider: ProcessCameraProvider, preview: PreviewView) {
        provider = cameraProvider
        val surface = Preview.Builder().build().apply { setSurfaceProvider(preview.surfaceProvider) }
        val resolution = ResolutionSelector.Builder()
            .setAspectRatioStrategy(AspectRatioStrategy.RATIO_16_9_FALLBACK_AUTO_STRATEGY)
            .setResolutionStrategy(ResolutionStrategy(
                Size(1280, 720), ResolutionStrategy.FALLBACK_RULE_CLOSEST_HIGHER_THEN_LOWER
            ))
            .build()
        val analysis = ImageAnalysis.Builder()
            .setBackpressureStrategy(ImageAnalysis.STRATEGY_KEEP_ONLY_LATEST)
            .setOutputImageFormat(ImageAnalysis.OUTPUT_IMAGE_FORMAT_YUV_420_888)
            .setResolutionSelector(resolution)
            .build()
        analysis.setAnalyzer(executor, ::analyze)
        val useCases = UseCaseGroup.Builder().addUseCase(surface).addUseCase(analysis)
        preview.viewPort?.let { useCases.setViewPort(it) }
        val camera = cameraProvider.bindToLifecycle(this, CameraSelector.DEFAULT_BACK_CAMERA, useCases.build())

        var initialFocus = true
        preview.previewStreamState.observe(this) { state ->
            if (initialFocus && state == PreviewView.StreamState.STREAMING) {
                initialFocus = false
                focus(camera, preview, preview.width / 2f, preview.height / 2f)
            }
        }
        preview.setOnTouchListener { view, event ->
            if (event.actionMasked == MotionEvent.ACTION_UP) {
                view.performClick()
                focus(camera, preview, event.x, event.y)
            }
            true
        }
    }

    private fun focus(camera: Camera, preview: PreviewView, x: Float, y: Float) {
        val point = preview.meteringPointFactory.createPoint(x, y)
        val action = FocusMeteringAction.Builder(point, FocusMeteringAction.FLAG_AF).build()
        if (camera.cameraInfo.isFocusMeteringSupported(action)) {
            camera.cameraControl.startFocusAndMetering(action)
        }
    }

    private fun analyze(image: ImageProxy) {
        try {
            if (scanComplete.get()) return
            copyLuminance(image)
            val width = image.width
            val height = image.height
            val crop = image.cropRect
            val side = (minOf(crop.width(), crop.height()) * GUIDE_FRACTION).roundToInt()
            val center = PlanarYUVLuminanceSource(
                luminance, width, height, crop.centerX() - side / 2, crop.centerY() - side / 2, side, side, false
            )
            val text = decode(BinaryBitmap(HybridBinarizer(center)))
                ?: decode(BinaryBitmap(GlobalHistogramBinarizer(center)))
                ?: decode(BinaryBitmap(HybridBinarizer(
                    PlanarYUVLuminanceSource(luminance, width, height, 0, 0, width, height, false)
                )))
                ?: return
            val url = Uri.parse(text)
            if (url.scheme != "localink" || url.encodedAuthority != "pair" ||
                !url.encodedPath.isNullOrEmpty() || url.encodedFragment != null ||
                PAIRING_FIELDS.any { url.getQueryParameter(it).isNullOrBlank() }
            ) {
                showInvalidCode()
                return
            }
            if (scanComplete.compareAndSet(false, true)) {
                runOnUiThread {
                    if (!isFinishing && !isDestroyed) {
                        setResult(RESULT_OK, Intent().putExtra("pairingURL", text))
                        finish()
                    }
                }
            }
        } catch (error: Exception) {
            Log.w(TAG, "Could not analyze pairing camera frame", error)
        } finally {
            image.close()
        }
    }

    private fun copyLuminance(image: ImageProxy) {
        val width = image.width
        val height = image.height
        if (luminance.size != width * height) luminance = ByteArray(width * height)
        val plane = image.planes[0]
        val buffer = plane.buffer
        buffer.rewind()
        val pixelStride = plane.pixelStride
        for (row in 0 until height) {
            val offset = row * plane.rowStride
            val dest = row * width
            if (pixelStride == 1) {
                buffer.position(offset)
                buffer.get(luminance, dest, width)
            } else {
                for (column in 0 until width) {
                    luminance[dest + column] = buffer.get(offset + column * pixelStride)
                }
            }
        }
    }

    private fun decode(bitmap: BinaryBitmap): String? = try {
        decoder.decodeWithState(bitmap).text
    } catch (_: ReaderException) {
        null
    } finally {
        decoder.reset()
    }

    private fun showInvalidCode() {
        val now = SystemClock.elapsedRealtime()
        if (now < nextInvalidHintAt) return
        nextInvalidHintAt = now + HINT_DURATION_MS
        runOnUiThread {
            if (!isFinishing && !isDestroyed && !scanComplete.get()) {
                status.text = "请扫描 Localink 配对二维码"
                status.removeCallbacks(restorePrompt)
                status.postDelayed(restorePrompt, HINT_DURATION_MS)
            }
        }
    }

    private fun dp(value: Int): Int = (value * resources.displayMetrics.density).roundToInt()

    override fun onDestroy() {
        status.removeCallbacks(restorePrompt)
        provider?.unbindAll()
        executor.shutdown()
        super.onDestroy()
    }

    private companion object {
        const val TAG = "LocalinkScanner"
        const val GUIDE_FRACTION = 0.75f
        const val SCAN_PROMPT = "对准另一台设备上的 Localink 二维码"
        const val HINT_DURATION_MS = 2000L
        const val WHITE_A10 = 0xccffffff.toInt()
        const val BLACK_A10 = 0xcc000000.toInt()
        val PAIRING_FIELDS = listOf("v", "ips", "port", "fp", "token")
    }
}
