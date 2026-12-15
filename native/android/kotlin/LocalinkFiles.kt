package dev.mygo

import android.app.Activity
import android.content.ContentResolver
import android.content.Intent
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.ImageDecoder
import android.graphics.Matrix
import android.net.Uri
import android.os.Build
import android.os.ext.SdkExtensions
import android.provider.DocumentsContract
import android.provider.MediaStore
import android.provider.OpenableColumns
import android.system.ErrnoException
import android.system.Os
import android.system.OsConstants
import android.util.Base64
import androidx.exifinterface.media.ExifInterface
import org.json.JSONArray
import org.json.JSONObject
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.FileNotFoundException
import java.io.IOException
import java.io.InputStream
import kotlin.math.roundToInt

internal object LocalinkFiles {
    const val MAX_CHUNK = 4 * 1024 * 1024
    private const val READ = Intent.FLAG_GRANT_READ_URI_PERMISSION
    private const val THUMB_EDGE = 320
    private const val THUMB_BYTES = 64 * 1024

    fun contentUri(locator: String): Uri = Uri.parse(locator).also {
        require(it.scheme == ContentResolver.SCHEME_CONTENT) { "无效的内容 URI" }
    }

    fun decodeImagePreview(resolver: ContentResolver, locator: String, output: File, maxSide: Int) {
        val uri = Uri.parse(locator)
        val source = if (uri.scheme == ContentResolver.SCHEME_CONTENT) {
            ImageDecoder.createSource(resolver, uri)
        } else {
            ImageDecoder.createSource(File(locator))
        }
        val bitmap = ImageDecoder.decodeBitmap(source) { decoder, info, _ ->
            decoder.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
            decoder.setTargetColorSpace(android.graphics.ColorSpace.get(android.graphics.ColorSpace.Named.SRGB))
            val size = info.size
            val scale = minOf(1.0, maxSide.toDouble() / maxOf(size.width, size.height))
            if (scale < 1) {
                decoder.setTargetSize(maxOf(1, (size.width * scale).roundToInt()),
                    maxOf(1, (size.height * scale).roundToInt()))
            }
        }
        try {
            output.outputStream().use { stream ->
                if (!bitmap.compress(Bitmap.CompressFormat.PNG, 100, stream)) throw IOException("无法编码图片预览")
            }
        } finally {
            bitmap.recycle()
        }
    }

    fun pick(media: Boolean, reply: PluginReply) {
        val photoPicker = media && (Build.VERSION.SDK_INT >= 33 ||
            (Build.VERSION.SDK_INT >= 30 && SdkExtensions.getExtensionVersion(Build.VERSION_CODES.R) >= 2))
        val intent = if (photoPicker) {
            Intent(MediaStore.ACTION_PICK_IMAGES)
                .putExtra(MediaStore.EXTRA_PICK_IMAGES_MAX, MediaStore.getPickImagesMaxLimit())
        } else {
            Intent(Intent.ACTION_OPEN_DOCUMENT)
                .setType("*/*").addCategory(Intent.CATEGORY_OPENABLE)
                .addFlags(READ or Intent.FLAG_GRANT_PERSISTABLE_URI_PERMISSION)
                .putExtra(Intent.EXTRA_ALLOW_MULTIPLE, true)
                .apply {
                    if (media) putExtra(Intent.EXTRA_MIME_TYPES, arrayOf("image/*", "video/*"))
                }
        }
        PluginHost.startForResult(intent) { code, data ->
            if (code != Activity.RESULT_OK || data == null) {
                reply.success(JSONArray())
                return@startForResult
            }
            val resolver = PluginHost.context.contentResolver
            Thread {
                val acquired = mutableListOf<Uri>()
                try {
                    val refs = JSONArray()
                    for (uri in uris(data)) {
                        val ref = reference(resolver, uri)
                        val wasGranted = resolver.persistedUriPermissions.any { it.uri == uri && it.isReadPermission }
                        val persisted = wasGranted || runCatching {
                            resolver.takePersistableUriPermission(uri, READ)
                            acquired.add(uri)
                        }.isSuccess
                        refs.put(ref.put("persistentSAF", persisted && !photoPicker).put("temporary", !persisted))
                    }
                    reply.success(refs)
                } catch (e: Exception) {
                    acquired.forEach { runCatching { resolver.releasePersistableUriPermission(it, READ) } }
                    reply.failure(PluginFailure("Pick", e.localizedMessage ?: "无法读取所选文件"))
                }
            }.start()
        }
    }

    fun uris(intent: Intent): Set<Uri> = buildSet {
        intent.data?.let { add(it) }
        intent.clipData?.let { clip ->
            for (index in 0 until clip.itemCount) clip.getItemAt(index).uri?.let { add(it) }
        }
        @Suppress("DEPRECATION")
        when (intent.action) {
            Intent.ACTION_SEND -> intent.getParcelableExtra<Uri>(Intent.EXTRA_STREAM)?.let { add(it) }
            Intent.ACTION_SEND_MULTIPLE -> intent.getParcelableArrayListExtra<Uri>(Intent.EXTRA_STREAM)?.let { addAll(it) }
        }
    }.filter { it.scheme == ContentResolver.SCHEME_CONTENT }.toSet()

    fun reference(resolver: ContentResolver, uri: Uri, fallbackMime: String? = null): JSONObject {
        var name = uri.lastPathSegment?.substringAfterLast('/')?.takeIf { it.isNotBlank() } ?: "文件"
        runCatching {
            resolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use { cursor ->
                if (cursor.moveToFirst()) cursor.getString(0)?.takeIf { it.isNotBlank() }?.let { name = it }
            }
        }
        val mime = runCatching { resolver.getType(uri) }.getOrNull()
            ?: fallbackMime?.takeUnless { it == "*/*" } ?: "application/octet-stream"
        val ref = JSONObject().put("locator", uri.toString()).put("name", name).put("mime", mime)
        if (mime.startsWith("image/")) runCatching { describeImage(resolver, uri, ref) }
        return ref
    }

    private fun describeImage(resolver: ContentResolver, uri: Uri, ref: JSONObject) {
        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        resolver.openInputStream(uri)?.use { BitmapFactory.decodeStream(it, null, bounds) }
        val width = bounds.outWidth
        val height = bounds.outHeight
        if (width <= 0 || height <= 0) return

        val exif = runCatching { resolver.openInputStream(uri)?.use { ExifInterface(it) } }.getOrNull()
        val rotation = exif?.rotationDegrees ?: 0
        val flipped = exif?.isFlipped == true
        val swap = rotation % 180 != 0
        ref.put("width", if (swap) height else width).put("height", if (swap) width else height)

        val sample = BitmapFactory.Options()
        sample.inSampleSize = 1
        // Keep at least THUMB_EDGE pixels before the final filtered resize.
        while (maxOf(width, height).toLong() >= 2L * THUMB_EDGE * sample.inSampleSize) {
            sample.inSampleSize *= 2
        }
        val decoded = resolver.openInputStream(uri)?.use { BitmapFactory.decodeStream(it, null, sample) } ?: return
        try {
            val scale = minOf(1f, THUMB_EDGE.toFloat() / maxOf(decoded.width, decoded.height))
            val matrix = Matrix().apply {
                setScale(if (flipped) -scale else scale, scale)
                postRotate(rotation.toFloat())
            }
            val thumb = Bitmap.createBitmap(decoded, 0, 0, decoded.width, decoded.height, matrix, true)
            try {
                encodeThumbnail(thumb)?.let { ref.put("thumbnail", it) }
            } finally {
                if (thumb !== decoded) thumb.recycle()
            }
        } finally {
            decoded.recycle()
        }
    }

    @Suppress("DEPRECATION")
    private fun encodeThumbnail(bitmap: Bitmap): String? {
        val format = if (Build.VERSION.SDK_INT >= 30) Bitmap.CompressFormat.WEBP_LOSSY else Bitmap.CompressFormat.WEBP
        val output = ByteArrayOutputStream()
        var current = bitmap
        try {
            while (true) {
                for (quality in intArrayOf(80, 60, 40)) {
                    output.reset()
                    if (current.compress(format, quality, output) && output.size() <= THUMB_BYTES) {
                        return Base64.encodeToString(output.toByteArray(), Base64.NO_WRAP)
                    }
                }
                if (current.width == 1 && current.height == 1) return null
                val smaller = Bitmap.createScaledBitmap(current, maxOf(1, current.width * 3 / 4),
                    maxOf(1, current.height * 3 / 4), true)
                if (current !== bitmap) current.recycle()
                current = smaller
            }
        } finally {
            if (current !== bitmap) current.recycle()
        }
    }

    fun stat(resolver: ContentResolver, uri: Uri): JSONObject {
        val modified = when (uri.authority) {
            MediaStore.AUTHORITY -> number(resolver, uri, MediaStore.MediaColumns.DATE_MODIFIED) * 1_000_000_000
            else -> number(resolver, uri, DocumentsContract.Document.COLUMN_LAST_MODIFIED) * 1_000_000
        }
        val file = resolver.openAssetFileDescriptor(uri, "r") ?: throw FileNotFoundException(uri.toString())
        val size = file.use {
            if (file.length >= 0) {
                file.length
            } else {
                val status = Os.fstat(file.fileDescriptor)
                if (OsConstants.S_ISREG(status.st_mode)) status.st_size
                else number(resolver, uri, OpenableColumns.SIZE)
            }
        }.takeIf { it >= 0 } ?: openStream(resolver, uri).use { stream ->
            val buffer = ByteArray(64 * 1024)
            var total = 0L
            while (true) {
                val count = stream.read(buffer)
                if (count < 0) break
                total += count
            }
            total
        }
        return JSONObject().put("size", size).put("mtimeNS", modified)
    }

    private fun number(resolver: ContentResolver, uri: Uri, column: String): Long = runCatching {
        resolver.query(uri, arrayOf(column), null, null, null)?.use { cursor ->
            val index = cursor.getColumnIndex(column)
            if (index >= 0 && cursor.moveToFirst() && !cursor.isNull(index)) cursor.getLong(index) else null
        }
    }.getOrNull() ?: if (column == OpenableColumns.SIZE) -1L else 0L

    fun read(resolver: ContentResolver, uri: Uri, offset: Long, length: Int): String {
        require(offset >= 0 && length in 0..MAX_CHUNK)
        if (length == 0) return ""
        try {
            return readAt(resolver, uri, offset, length)
        } catch (e: ErrnoException) {
            if (e.errno != OsConstants.ESPIPE && e.errno != OsConstants.EINVAL) throw e
        }
        return openStream(resolver, uri).use { stream ->
            // FileInputStream.skip can also seek, which fails on a SAF pipe.
            val discard = ByteArray(minOf(offset, 64 * 1024L).toInt())
            var remaining = offset
            while (remaining > 0) {
                val n = stream.read(discard, 0, minOf(remaining, discard.size.toLong()).toInt())
                if (n < 0) return ""
                remaining -= n
            }
            encodeRead(length) { bytes, start, count -> stream.read(bytes, start, count) }
        }
    }

    private fun openStream(resolver: ContentResolver, uri: Uri): InputStream =
        resolver.openInputStream(uri) ?: throw FileNotFoundException(uri.toString())

    private fun readAt(resolver: ContentResolver, uri: Uri, offset: Long, length: Int): String {
        val file = resolver.openAssetFileDescriptor(uri, "r") ?: throw FileNotFoundException(uri.toString())
        file.use {
            val size = it.length
            if (size >= 0 && offset >= size) return ""
            val count = if (size < 0) length else minOf(length.toLong(), size - offset).toInt()
            val fileOffset = Math.addExact(it.startOffset, offset)
            return encodeRead(count) { bytes, start, remaining ->
                Os.pread(it.fileDescriptor, bytes, start, remaining, fileOffset + start)
            }
        }
    }

    private inline fun encodeRead(length: Int, read: (ByteArray, Int, Int) -> Int): String {
        val bytes = ByteArray(length)
        var filled = 0
        while (filled < length) {
            val n = read(bytes, filled, length - filled)
            if (n <= 0) break
            filled += n
        }
        return Base64.encodeToString(bytes, 0, filled, Base64.NO_WRAP)
    }
}
