package com.castrolabs.kbcloud.transfer

import android.content.ContentResolver
import android.content.Context
import android.net.Uri
import com.castrolabs.kbcloud.core.UploadSource
import java.io.File
import java.io.FileInputStream
import java.io.IOException
import java.io.InputStream
import java.time.Instant
import java.util.UUID

/**
 * Private copies of files shared to the app from other apps (gallery, file
 * managers…). Their temporary read grant ends with the share, but an upload
 * may run later or resume tomorrow, so the content is copied first into the
 * app's own storage and removed as soon as the upload ends or is given up.
 */
object Outbox {
    private fun root(ctx: Context) = File(ctx.filesDir, "outbox")

    fun isOutbox(ctx: Context, uri: Uri) = uri.scheme == "file" && uri.path?.startsWith(root(ctx).path + "/") == true

    /** Copies a shared document; returns a file:// URI for [TransferSpec.uri]. Leaves nothing behind on failure. */
    fun copy(ctx: Context, resolver: ContentResolver, uri: Uri, name: String, size: Long): Uri {
        val dir = File(root(ctx), UUID.randomUUID().toString())
        if (!dir.mkdirs()) throw IOException("cannot create outbox")
        val f = File(dir, name.replace('/', '_'))
        try {
            // Keep the reserve the system needs: refuse if the copy would leave under 200 MB free.
            if (size + (200L shl 20) > dir.usableSpace) throw IOException("not enough space on this phone")
            (resolver.openInputStream(uri) ?: throw IOException("not readable")).use { input ->
                f.outputStream().use { input.copyTo(it, 1 shl 20) }
            }
            if (f.length() != size) throw IOException("copy incomplete")
            return Uri.fromFile(f)
        } catch (e: Exception) {
            dir.deleteRecursively()
            throw e
        }
    }

    fun delete(ctx: Context, uri: Uri) {
        if (isOutbox(ctx, uri)) File(uri.path!!).parentFile?.deleteRecursively()
    }
}

/** An outbox copy as an upload source. */
class FileUploadSource(private val f: File, override val modified: String? = Instant.ofEpochMilli(f.lastModified()).toString()) : UploadSource {
    override val name: String = f.name
    override val size: Long = f.length()
    override fun open(offset: Long): InputStream = FileInputStream(f).also { s ->
        var left = offset
        while (left > 0) { val n = s.skip(left); if (n <= 0) { s.close(); throw IOException("file shorter than expected") }; left -= n }
    }
}
