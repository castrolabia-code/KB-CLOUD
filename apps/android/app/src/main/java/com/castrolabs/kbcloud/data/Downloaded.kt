package com.castrolabs.kbcloud.data

import android.content.ContentUris
import android.content.Context
import android.net.Uri
import android.os.Environment
import android.provider.MediaStore

/** A file this app saved in Downloads/KB-CLOUD: available without the server. */
data class Downloaded(val uri: Uri, val name: String, val size: Long?, val modifiedEpochSeconds: Long?) {
    companion object {
        private const val MAX = 500

        /**
         * The app's own downloads, newest first. With scoped storage (Android 10+) the query only returns
         * entries this app created, so no storage permission is needed; files the user deleted are not listed.
         */
        fun list(ctx: Context): List<Downloaded> {
            val coll = MediaStore.Downloads.EXTERNAL_CONTENT_URI
            val cols = arrayOf(
                MediaStore.MediaColumns._ID,
                MediaStore.MediaColumns.DISPLAY_NAME,
                MediaStore.MediaColumns.SIZE,
                MediaStore.MediaColumns.DATE_MODIFIED,
            )
            val where = "${MediaStore.MediaColumns.RELATIVE_PATH} = ? AND ${MediaStore.MediaColumns.IS_PENDING} = 0"
            val args = arrayOf(Environment.DIRECTORY_DOWNLOADS + "/KB-CLOUD/")
            val out = ArrayList<Downloaded>()
            ctx.contentResolver.query(coll, cols, where, args, "${MediaStore.MediaColumns.DATE_MODIFIED} DESC")?.use { c ->
                while (c.moveToNext() && out.size < MAX) {
                    out += Downloaded(
                        ContentUris.withAppendedId(coll, c.getLong(0)),
                        c.getString(1) ?: continue,
                        if (c.isNull(2)) null else c.getLong(2),
                        if (c.isNull(3)) null else c.getLong(3),
                    )
                }
            }
            return out
        }
    }
}
