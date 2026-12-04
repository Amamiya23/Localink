package dev.mygo

import android.content.ContentResolver
import android.content.ContentValues
import android.net.Uri
import android.os.Environment
import android.provider.MediaStore
import android.util.Base64
import java.io.OutputStream

internal class LocalinkMediaStore(private val resolver: ContentResolver) {
    private data class Pending(val uri: Uri, val output: OutputStream)
    private val pending = mutableMapOf<String, Pending>()

    fun begin(name: String, mime: String): String {
        val video = mime.startsWith("video/")
        require(video || mime.startsWith("image/")) { "相册仅支持图片和视频" }
        val collection = if (video) MediaStore.Video.Media.EXTERNAL_CONTENT_URI else MediaStore.Images.Media.EXTERNAL_CONTENT_URI
        val folder = if (video) Environment.DIRECTORY_MOVIES else Environment.DIRECTORY_PICTURES
        val values = ContentValues().apply {
            put(MediaStore.MediaColumns.DISPLAY_NAME, name.substringAfterLast('/').substringAfterLast('\\'))
            put(MediaStore.MediaColumns.MIME_TYPE, mime)
            put(MediaStore.MediaColumns.RELATIVE_PATH, "$folder/Localink")
            put(MediaStore.MediaColumns.IS_PENDING, 1)
        }
        val uri = checkNotNull(resolver.insert(collection, values)) { "无法创建相册条目" }
        try {
            val output = checkNotNull(resolver.openOutputStream(uri, "w")) { "无法打开相册条目" }
            return uri.toString().also { pending[it] = Pending(uri, output) }
        } catch (e: Exception) {
            resolver.delete(uri, null, null)
            throw e
        }
    }

    fun write(handle: String, encoded: String) {
        require(encoded.length <= ((LocalinkFiles.MAX_CHUNK + 2) / 3) * 4)
        val bytes = Base64.decode(encoded, Base64.DEFAULT)
        require(bytes.size <= LocalinkFiles.MAX_CHUNK)
        pending.getValue(handle).output.write(bytes)
    }

    fun commit(handle: String): String {
        val item = pending.getValue(handle)
        item.output.close()
        val publish = ContentValues().apply { put(MediaStore.MediaColumns.IS_PENDING, 0) }
        check(resolver.update(item.uri, publish, null, null) == 1) { "无法发布相册条目" }
        pending.remove(handle)
        return handle
    }

    fun abort(handle: String) {
        val item = pending.remove(handle) ?: return
        try {
            item.output.close()
        } finally {
            resolver.delete(item.uri, null, null)
        }
    }
}
