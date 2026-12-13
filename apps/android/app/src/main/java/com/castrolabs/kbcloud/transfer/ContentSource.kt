package com.castrolabs.kbcloud.transfer

import android.content.ContentResolver
import android.net.Uri
import android.provider.DocumentsContract
import android.provider.OpenableColumns
import com.castrolabs.kbcloud.core.UploadSource
import java.io.IOException
import java.io.InputStream
import java.time.Instant

/** A document picked with the system file picker, read through its content:// URI. */
class ContentSource(private val resolver: ContentResolver, private val uri: Uri) : UploadSource {
    override val name: String
    override val size: Long
    override val modified: String?

    init {
        var n: String? = null
        var s = -1L
        var m: String? = null
        resolver.query(uri, null, null, null, null)?.use { c ->
            if (c.moveToFirst()) {
                c.getColumnIndex(OpenableColumns.DISPLAY_NAME).takeIf { it >= 0 && !c.isNull(it) }?.let { n = c.getString(it) }
                c.getColumnIndex(OpenableColumns.SIZE).takeIf { it >= 0 && !c.isNull(it) }?.let { s = c.getLong(it) }
                c.getColumnIndex(DocumentsContract.Document.COLUMN_LAST_MODIFIED).takeIf { it >= 0 && !c.isNull(it) }?.let {
                    val ms = c.getLong(it)
                    if (ms > 0) m = Instant.ofEpochMilli(ms).toString()
                }
            }
        } ?: throw IOException("document not readable")
        if (s < 0) throw SizeUnknownException()
        name = n ?: uri.lastPathSegment ?: "file"
        size = s
        modified = m
    }

    override fun open(offset: Long): InputStream {
        val input = resolver.openInputStream(uri) ?: throw IOException("document not readable")
        var left = offset
        while (left > 0) {
            val skipped = input.skip(left)
            if (skipped <= 0) {
                if (input.read() < 0) { input.close(); throw IOException("document shorter than expected") }
                left--
            } else left -= skipped
        }
        return input
    }
}

class SizeUnknownException : IOException("document size unknown")
