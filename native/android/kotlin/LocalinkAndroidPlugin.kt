package dev.mygo

import android.Manifest
import android.app.Activity
import android.content.ActivityNotFoundException
import android.content.ContentResolver
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.net.wifi.WifiManager
import android.os.Build
import android.provider.Settings
import androidx.core.content.FileProvider
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.io.FileNotFoundException
import java.net.Inet4Address
import java.net.NetworkInterface
import java.util.concurrent.Executors

class LocalinkAndroidPlugin : MyGoPlugin {
    private val worker = Executors.newSingleThreadExecutor()
    private val previews = Executors.newSingleThreadExecutor()
    private val media by lazy { LocalinkMediaStore(PluginHost.context.contentResolver) }
    private var multicast: WifiManager.MulticastLock? = null

    override fun call(method: String, args: JSONObject, reply: PluginReply) {
        val context = PluginHost.context
        val resolver = context.contentResolver
        when (method) {
            "pickMedia", "pickDocuments" -> LocalinkFiles.pick(method == "pickMedia", reply)
            "scanQR" -> PluginHost.requestPermissions(arrayOf(Manifest.permission.CAMERA)) { granted ->
                if (!granted) {
                    reply.failure(PluginFailure("CameraPermission", "需要相机权限才能扫码"))
                } else {
                    PluginHost.startForResult(Intent(context, LocalinkScannerActivity::class.java)) { result, data ->
                        reply.success(if (result == Activity.RESULT_OK) data?.getStringExtra("pairingURL") ?: "" else "")
                    }
                }
            }
            "startTransfer" -> {
                TransferForegroundService.update(context, args.getString("summary"), args.getDouble("progress"))
                reply.success(null)
            }
            "stopTransfer" -> {
                context.stopService(Intent(context, TransferForegroundService::class.java))
                reply.success(null)
            }
            "acquireMulticast" -> {
                if (multicast == null) {
                    val wifi = context.getSystemService(Context.WIFI_SERVICE) as WifiManager
                    multicast = wifi.createMulticastLock("Localink discovery").apply {
                        setReferenceCounted(false)
                        acquire()
                    }
                }
                reply.success(null)
            }
            "releaseMulticast" -> {
                multicast?.release()
                multicast = null
                reply.success(null)
            }
            "deviceName" -> {
                val systemName = runCatching { Settings.Global.getString(resolver, Settings.Global.DEVICE_NAME) }.getOrNull()
                val name = listOfNotNull(systemName, Build.MODEL, Build.MANUFACTURER)
                    .map { it.trim() }
                    .firstOrNull { it.isNotEmpty() && !it.equals("localhost", true) &&
                        !it.equals("Localink Device", true) && !it.equals("unknown", true) }
                reply.success(name.orEmpty())
            }
            "networkInterfaces" -> reply.success(networkInterfaces())
            "decodeImagePreview" -> previews.execute {
                try {
                    LocalinkFiles.decodeImagePreview(resolver, args.getString("locator"),
                        File(args.getString("output")), args.getInt("maxSide"))
                    reply.success(null)
                } catch (e: Exception) {
                    reply.failure(PluginFailure("ImagePreview", e.localizedMessage ?: "无法预览图片"))
                }
            }
            "openFile" -> {
                val locator = args.getString("locator")
                val uri = if (Uri.parse(locator).scheme == ContentResolver.SCHEME_CONTENT) {
                    LocalinkFiles.contentUri(locator)
                } else {
                    val file = File(locator)
                    require(file.isAbsolute) { "无效的文件路径" }
                    if (!file.isFile) throw FileNotFoundException("文件已失效")
                    FileProvider.getUriForFile(context, context.packageName + ".mygo.files", file)
                }
                val open = Intent(Intent.ACTION_VIEW)
                    .setDataAndType(uri, args.getString("mime").ifBlank { "*/*" })
                    .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                val activity = PluginHost.activity ?: throw IllegalStateException("Localink is not visible")
                try {
                    activity.startActivity(open)
                    reply.success(null)
                } catch (_: ActivityNotFoundException) {
                    reply.failure(PluginFailure("NoViewer", "未找到可打开此文件的应用"))
                }
            }
            else -> worker.execute {
                try {
                    val result = when (method) {
                        "stat" -> LocalinkFiles.stat(resolver, LocalinkFiles.contentUri(args.getString("locator")))
                        "readChunk" -> LocalinkFiles.read(
                            resolver, LocalinkFiles.contentUri(args.getString("locator")),
                            args.getLong("offset"), args.getInt("length")
                        )
                        "releaseSAF" -> resolver.releasePersistableUriPermission(
                            LocalinkFiles.contentUri(args.getString("locator")), Intent.FLAG_GRANT_READ_URI_PERMISSION
                        ).let { null }
                        "beginMediaWrite" -> media.begin(args.getString("name"), args.getString("mime"))
                        "writeChunk" -> media.write(args.getString("handle"), args.getString("data")).let { null }
                        "commitMediaWrite" -> media.commit(args.getString("handle"))
                        "abortMediaWrite" -> media.abort(args.getString("handle")).let { null }
                        "consumeShares" -> LocalinkShareQueue.consume(context)
                        else -> throw PluginFailure("NoMethod", method)
                    }
                    reply.success(result)
                } catch (e: PluginFailure) {
                    reply.failure(e)
                } catch (e: FileNotFoundException) {
                    reply.failure(PluginFailure("NotFound", e.localizedMessage ?: "文件已失效"))
                } catch (e: Exception) {
                    reply.failure(PluginFailure("Failed", e.localizedMessage ?: e.javaClass.simpleName))
                }
            }
        }
    }

    private fun networkInterfaces(): JSONArray = JSONArray().apply {
        for (nic in NetworkInterface.getNetworkInterfaces()?.toList().orEmpty()) {
            if (!nic.isUp || nic.isLoopback) continue
            val prefixes = JSONArray()
            for (entry in nic.interfaceAddresses) {
                val address = entry.address as? Inet4Address ?: continue
                val length = entry.networkPrefixLength.toInt()
                if (length in 0..32) prefixes.put("${address.hostAddress}/$length")
            }
            if (prefixes.length() == 0) continue
            put(JSONObject().put("name", nic.name).put("index", nic.index)
                .put("multicast", nic.supportsMulticast()).put("prefixes", prefixes))
        }
    }
}
