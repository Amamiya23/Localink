package dev.mygo

import android.app.Activity
import android.app.AlertDialog
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Bundle
import androidx.core.content.FileProvider
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.util.UUID

class ShareReceiverActivity : Activity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val incoming = intent
        if (incoming.action !in setOf(Intent.ACTION_SEND, Intent.ACTION_SEND_MULTIPLE)) {
            finish()
            return
        }
        LocalinkShareQueue.worker.execute {
            val result = runCatching { LocalinkShareQueue.enqueue(this, incoming) }
            runOnUiThread {
                if (isFinishing || isDestroyed) return@runOnUiThread
                result.onSuccess {
                    val handoff = Intent(Intent.ACTION_VIEW, Uri.parse("localink://share-handoff"), this, MyGoActivity::class.java)
                        .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP or Intent.FLAG_ACTIVITY_SINGLE_TOP)
                    startActivity(handoff)
                    finish()
                }.onFailure { error ->
                    AlertDialog.Builder(this).setMessage(error.localizedMessage ?: "无法接收该分享")
                        .setPositiveButton(android.R.string.ok) { _, _ -> finish() }
                        .setOnCancelListener { finish() }
                        .show()
                }
            }
        }
    }
}

internal object LocalinkShareQueue {
    val worker = java.util.concurrent.Executors.newSingleThreadExecutor()
    private const val MAX_STAGED = 500L * 1024 * 1024
    private const val TTL_MS = 24L * 60 * 60 * 1000

    @Synchronized
    fun enqueue(context: Context, intent: Intent) {
        val root = root(context)
        cleanup(root)
        val entry = File(root, UUID.randomUUID().toString()).apply { check(mkdir()) }
        val resolver = context.contentResolver
        val text = intent.getCharSequenceExtra(Intent.EXTRA_TEXT)?.toString()
            ?: intent.clipData?.let { clip ->
                (0 until clip.itemCount).mapNotNull { clip.getItemAt(it).text?.toString() }.joinToString("\n")
            }.orEmpty()
        val acquired = mutableListOf<Uri>()
        try {
            val files = JSONArray()
            var available = MAX_STAGED - root.walkTopDown().filter { it.isFile }.sumOf { it.length() }
            for (uri in LocalinkFiles.uris(intent)) {
                val ref = LocalinkFiles.reference(resolver, uri, intent.type)
                val persisted = resolver.persistedUriPermissions.any { it.uri == uri && it.isReadPermission }
                val canPersist = (intent.flags and Intent.FLAG_GRANT_PERSISTABLE_URI_PERMISSION) != 0
                val granted = !persisted && canPersist && runCatching {
                    resolver.takePersistableUriPermission(uri, Intent.FLAG_GRANT_READ_URI_PERMISSION)
                    acquired.add(uri)
                }.isSuccess
                if (persisted || granted) {
                    ref.put("persistentSAF", uri.authority != "media")
                } else {
                    // The grant on a third-party share is generally valid only
                    // while this Activity is alive. Keep just one disk staging
                    // file for such grants, with no full-file memory allocation.
                    val mime = ref.getString("mime")
                    val suffix = android.webkit.MimeTypeMap.getSingleton().getExtensionFromMimeType(mime)
                    val file = File(entry, UUID.randomUUID().toString() + if (suffix == null) "" else ".$suffix")
                    val input = checkNotNull(resolver.openInputStream(uri)) { "无法读取分享文件" }
                    input.use { source ->
                        file.outputStream().use { output ->
                            val buffer = ByteArray(64 * 1024)
                            while (true) {
                                val count = source.read(buffer)
                                if (count < 0) break
                                check(available >= count) { "分享暂存空间不足" }
                                output.write(buffer, 0, count)
                                available -= count
                            }
                        }
                    }
                    val locator = FileProvider.getUriForFile(context, context.packageName + ".mygo.files", file)
                    ref.put("locator", locator.toString()).put("temporary", true)
                }
                files.put(ref)
            }
            check(text.isNotBlank() || files.length() > 0) { "没有可接收的内容" }
            val manifest = File(entry, "pending.tmp")
            manifest.writeText(JSONObject().put("text", text).put("files", files).toString())
            check(manifest.renameTo(File(entry, "pending.json")))
        } catch (e: Exception) {
            entry.deleteRecursively()
            acquired.forEach { runCatching { resolver.releasePersistableUriPermission(it, Intent.FLAG_GRANT_READ_URI_PERMISSION) } }
            throw e
        }
    }

    @Synchronized
    fun consume(context: Context): JSONArray {
        val root = root(context)
        cleanup(root)
        val items = JSONArray()
        for (entry in root.listFiles().orEmpty().sortedBy { it.lastModified() }) {
            val manifest = File(entry, "pending.json")
            if (!manifest.isFile) continue
            val enqueued = entry.lastModified()
            val item = JSONObject(manifest.readText())
            if (manifest.delete()) {
                items.put(item)
                if (!entry.delete()) entry.setLastModified(enqueued)
            }
        }
        return items
    }

    private fun root(context: Context) = File(context.cacheDir, "localink-shares").apply { mkdirs() }

    private fun cleanup(root: File) {
        val expiresBefore = System.currentTimeMillis() - TTL_MS
        root.listFiles().orEmpty().filter { it.lastModified() < expiresBefore }.forEach { it.deleteRecursively() }
    }
}
