package com.castrolabs.kbcloud.backup

import android.Manifest
import android.content.ContentUris
import android.content.Context
import android.content.pm.PackageManager
import android.database.sqlite.SQLiteDatabase
import android.database.sqlite.SQLiteOpenHelper
import android.net.Uri
import android.os.Build
import android.provider.MediaStore
import androidx.core.content.ContextCompat
import com.castrolabs.kbcloud.core.UploadSource
import java.io.IOException
import java.io.InputStream
import java.time.Instant

/** Photos and videos through MediaStore (scoped storage: only media permissions, never "all files"). */
class MediaStoreSource(private val context: Context) : MediaSource {
    private val resolver get() = context.contentResolver

    override fun albums(): List<Album> {
        val counts = LinkedHashMap<String, Pair<String, Int>>()
        for (video in listOf(false, true)) {
            query(video, arrayOf(MediaStore.MediaColumns.BUCKET_ID, MediaStore.MediaColumns.BUCKET_DISPLAY_NAME)) { c ->
                val id = c.getString(0) ?: return@query
                val name = c.getString(1) ?: id
                counts[id] = name to ((counts[id]?.second ?: 0) + 1)
            }
        }
        return counts.map { (id, v) -> Album(id, v.first, v.second) }.sortedByDescending { it.count }
    }

    override fun items(videos: Boolean): List<MediaItem> {
        val out = ArrayList<MediaItem>()
        val cols = arrayOf(
            MediaStore.MediaColumns._ID, MediaStore.MediaColumns.DISPLAY_NAME, MediaStore.MediaColumns.SIZE,
            MediaStore.MediaColumns.DATE_TAKEN, MediaStore.MediaColumns.DATE_MODIFIED, MediaStore.MediaColumns.BUCKET_ID,
        )
        for (video in if (videos) listOf(false, true) else listOf(false)) {
            query(video, cols) { c ->
                val name = c.getString(1) ?: return@query
                out += MediaItem(
                    id = c.getLong(0), video = video, name = name, size = c.getLong(2),
                    taken = if (c.isNull(3)) 0 else c.getLong(3),
                    modified = c.getLong(4) * 1000, // MediaStore keeps seconds here
                    albumId = c.getString(5) ?: "",
                )
            }
        }
        return out
    }

    override fun open(item: MediaItem): UploadSource {
        var uri = ContentUris.withAppendedId(collection(item.video), item.id)
        // The untouched original, location included, when the user allowed it (otherwise Android removes the GPS data).
        if (granted(context, Manifest.permission.ACCESS_MEDIA_LOCATION)) uri = MediaStore.setRequireOriginal(uri)
        return MediaUpload(context, uri, item)
    }

    private fun collection(video: Boolean): Uri =
        if (video) MediaStore.Video.Media.EXTERNAL_CONTENT_URI else MediaStore.Images.Media.EXTERNAL_CONTENT_URI

    private fun query(video: Boolean, cols: Array<String>, row: (android.database.Cursor) -> Unit) {
        resolver.query(collection(video), cols, null, null, null)?.use { c -> while (c.moveToNext()) row(c) }
    }

    companion object {
        /** Permissions to ask for: media only (Android 13+ splits photos and videos). */
        fun permissions(): Array<String> = buildList {
            if (Build.VERSION.SDK_INT >= 33) { add(Manifest.permission.READ_MEDIA_IMAGES); add(Manifest.permission.READ_MEDIA_VIDEO) }
            else add(Manifest.permission.READ_EXTERNAL_STORAGE)
            if (Build.VERSION.SDK_INT >= 34) add(Manifest.permission.READ_MEDIA_VISUAL_USER_SELECTED)
            add(Manifest.permission.ACCESS_MEDIA_LOCATION)
        }.toTypedArray()

        fun granted(ctx: Context, p: String) = ContextCompat.checkSelfPermission(ctx, p) == PackageManager.PERMISSION_GRANTED

        /** Full access to photos; false when none, or only the photos the user picked (Android 14+). */
        fun fullAccess(ctx: Context) =
            if (Build.VERSION.SDK_INT >= 33) granted(ctx, Manifest.permission.READ_MEDIA_IMAGES)
            else granted(ctx, Manifest.permission.READ_EXTERNAL_STORAGE)

        fun partialAccess(ctx: Context) =
            Build.VERSION.SDK_INT >= 34 && !fullAccess(ctx) && granted(ctx, Manifest.permission.READ_MEDIA_VISUAL_USER_SELECTED)
    }
}

/** A photo or video read from MediaStore; its time is sent so the server keeps it. */
private class MediaUpload(private val context: Context, private val uri: Uri, item: MediaItem) : UploadSource {
    override val name = item.name
    override val size = item.size
    override val modified: String = Instant.ofEpochMilli(item.date).toString()

    override fun open(offset: Long): InputStream {
        val input = context.contentResolver.openInputStream(uri) ?: throw IOException("not readable")
        var left = offset
        while (left > 0) {
            val n = input.skip(left)
            if (n <= 0) { input.close(); throw IOException("file shorter than expected") }
            left -= n
        }
        return input
    }
}

/** Backed-up items in a small private database (thousands of rows; preferences would not do). */
class SqliteLedger(context: Context) : Ledger, SQLiteOpenHelper(context, "backup.db", null, 1) {
    override fun onCreate(db: SQLiteDatabase) {
        db.execSQL("CREATE TABLE done (key TEXT PRIMARY KEY, remote TEXT NOT NULL, at INTEGER NOT NULL)")
    }

    override fun onUpgrade(db: SQLiteDatabase, oldVersion: Int, newVersion: Int) = Unit

    override fun keys(): Set<String> = readableDatabase.rawQuery("SELECT key FROM done", null).use { c ->
        HashSet<String>(c.count).apply { while (c.moveToNext()) add(c.getString(0)) }
    }

    override fun mark(key: String, remotePath: String) {
        writableDatabase.execSQL("INSERT OR REPLACE INTO done (key, remote, at) VALUES (?, ?, ?)", arrayOf<Any>(key, remotePath, System.currentTimeMillis()))
    }

    override fun count(): Int = readableDatabase.rawQuery("SELECT COUNT(*) FROM done", null).use { c -> if (c.moveToFirst()) c.getInt(0) else 0 }

    /** Changing the destination starts over: the other folder has none of the photos yet. */
    fun clear() = writableDatabase.execSQL("DELETE FROM done")
}
