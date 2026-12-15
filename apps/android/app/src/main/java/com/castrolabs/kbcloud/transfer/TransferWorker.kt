package com.castrolabs.kbcloud.transfer

import android.Manifest
import android.app.NotificationChannel
import android.app.NotificationManager
import android.content.ContentValues
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.content.pm.ServiceInfo
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.os.SystemClock
import android.provider.MediaStore
import android.webkit.MimeTypeMap
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.content.ContextCompat
import androidx.work.ForegroundInfo
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.Constraints
import androidx.work.NetworkType
import androidx.work.WorkManager
import androidx.work.Worker
import androidx.work.WorkerParameters
import androidx.work.workDataOf
import com.castrolabs.kbcloud.KbApp
import com.castrolabs.kbcloud.R
import com.castrolabs.kbcloud.core.ApiException
import com.castrolabs.kbcloud.core.ConflictPolicy
import com.castrolabs.kbcloud.core.KbApi
import com.castrolabs.kbcloud.core.TransferProgress
import com.castrolabs.kbcloud.t
import java.io.IOException
import java.util.concurrent.CancellationException

/** Runs one upload or download (see [Transfers]). Blocking I/O on WorkManager's executor. */
class TransferWorker(context: Context, params: WorkerParameters) : Worker(context, params) {
    private val app = context.applicationContext as KbApp
    private val spec = Transfers.CODEC.decodeFromString(TransferSpec.serializer(), params.inputData.getString(SPEC)!!)
    private val notifyId = id.hashCode()
    private var lastReport = 0L

    override fun doWork(): Result {
        ensureChannel(applicationContext)
        // Not allowed in some background states, and never worth blocking the transfer for: keep going.
        runCatching { setForegroundAsync(foregroundInfo(0, spec.size ?: 0, "")).get(10, java.util.concurrent.TimeUnit.SECONDS) }
        val api = app.api(spec.serverId) ?: return fail("unauthorized")
        return try {
            if (api.currentUser == null && !api.resume()) return fail("unauthorized")
            if (spec.isUpload) upload(api) else download(api)
        } catch (e: CancellationException) {
            if (app.transfers.wasCancelled(id)) {
                if (spec.isUpload) discardUpload(api, spec) else discardDownload()
                finishUri()
            }
            Result.failure(workDataOf(ERROR to "cancelled"))
        } catch (e: ApiException) {
            when {
                e.transient && runAttemptCount < MAX_ATTEMPTS && !isStopped -> Result.retry()
                e.code == "unauthorized" -> fail("unauthorized")
                else -> fail(e.code)
            }
        } catch (e: SizeUnknownException) {
            fail("size_unknown")
        } catch (e: NetworkReadException) {
            if (runAttemptCount < MAX_ATTEMPTS) Result.retry() else fail("service_unavailable")
        } catch (e: IOException) {
            fail("local")
        } catch (e: SecurityException) {
            fail("local") // the picked document's permission was revoked
        }
    }

    private fun upload(api: KbApi): Result {
        val uri = Uri.parse(spec.uri)
        val src = if (Outbox.isOutbox(applicationContext, uri)) java.io.File(uri.path!!).let { f -> spec.modified?.let { m -> FileUploadSource(f, m) } ?: FileUploadSource(f) } else ContentSource(applicationContext.contentResolver, uri)
        val r = api.upload(src, spec.area, spec.path, ConflictPolicy.valueOf(spec.policy), ::report) { isStopped }
        finishUri()
        notifyDone(t("client.tray.uploaded", "name" to r.entry.name))
        return Result.success(workDataOf(SAVED_AS to r.entry.name))
    }

    private fun download(api: KbApi): Result {
        val resolver = applicationContext.contentResolver
        val prefs = applicationContext.getSharedPreferences("downloads", Context.MODE_PRIVATE)
        val key = id.toString()
        var target = prefs.getString(key, null)?.let(Uri::parse)?.takeIf { sizeOf(it) != null }
        if (target == null) {
            target = createPending(spec.name)
            prefs.edit().putString(key, target.toString()).apply()
        }
        val have = sizeOf(target) ?: 0L
        api.openDownload(spec.area, spec.path, have, spec.modified).use { res ->
            val resumed = res.code == 206
            var done = if (resumed) have else 0L
            val total = spec.size ?: (done + (res.body.contentLength().takeIf { it >= 0 } ?: 0))
            val out = resolver.openOutputStream(target, if (resumed) "wa" else "wt") ?: throw IOException("cannot write")
            out.use {
                val input = res.body.byteStream()
                val buf = ByteArray(256 * 1024)
                while (true) {
                    if (isStopped) throw CancellationException("stopped")
                    val n = try { input.read(buf) } catch (e: IOException) { throw NetworkReadException(e) }
                    if (n < 0) break
                    out.write(buf, 0, n)
                    done += n
                    report(TransferProgress("receiving", done, total))
                }
            }
            if (spec.size != null && done != spec.size) throw NetworkReadException(IOException("short download"))
        }
        resolver.update(target, ContentValues().apply { put(MediaStore.MediaColumns.IS_PENDING, 0) }, null, null)
        prefs.edit().remove(key).apply()
        val saved = resolver.query(target, arrayOf(MediaStore.MediaColumns.DISPLAY_NAME), null, null, null)?.use { c ->
            if (c.moveToFirst()) c.getString(0) else null
        } ?: spec.name
        notifyDone(t("client.tray.downloaded", "name" to saved))
        return Result.success(workDataOf(SAVED_AS to saved, URI to target.toString()))
    }

    private fun createPending(name: String): Uri {
        val ext = name.substringAfterLast('.', "").lowercase()
        val values = ContentValues().apply {
            put(MediaStore.MediaColumns.DISPLAY_NAME, name)
            put(MediaStore.MediaColumns.MIME_TYPE, MimeTypeMap.getSingleton().getMimeTypeFromExtension(ext) ?: "application/octet-stream")
            put(MediaStore.MediaColumns.RELATIVE_PATH, Environment.DIRECTORY_DOWNLOADS + "/KB-CLOUD")
            put(MediaStore.MediaColumns.IS_PENDING, 1) // hidden from other apps until complete
        }
        return applicationContext.contentResolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values) ?: throw IOException("cannot create download")
    }

    private fun sizeOf(uri: Uri): Long? =
        runCatching { applicationContext.contentResolver.openFileDescriptor(uri, "r")?.use { it.statSize } }.getOrNull()

    /** A cancelled download leaves nothing behind: the partial file is removed. */
    private fun discardDownload() {
        val prefs = applicationContext.getSharedPreferences("downloads", Context.MODE_PRIVATE)
        prefs.getString(id.toString(), null)?.let { runCatching { applicationContext.contentResolver.delete(Uri.parse(it), null, null) } }
        prefs.edit().remove(id.toString()).apply()
    }

    private fun finishUri() {
        if (spec.isUpload && spec.uri != null) releaseSource(applicationContext, spec.uri)
    }

    private fun report(p: TransferProgress) {
        val now = SystemClock.elapsedRealtime()
        if (now - lastReport < 500 && p.done < p.total) return
        lastReport = now
        setProgressAsync(workDataOf(PHASE to p.phase, DONE to p.done, TOTAL to p.total))
        post(notifyId, notification(p.done, p.total, p.phase))
    }

    private fun fail(code: String): Result {
        if (code != "file.exists") finishUri() // a name clash keeps access: the user may choose keep both / replace
        notifyDone(t("android.notify.failed", "name" to spec.name))
        return Result.failure(workDataOf(ERROR to code))
    }

    private fun title() = t(if (spec.isUpload) "android.notify.uploading" else "android.notify.downloading", "name" to spec.name)

    private fun notification(done: Long, total: Long, phase: String) =
        NotificationCompat.Builder(applicationContext, CHANNEL)
            .setSmallIcon(R.drawable.ic_notification)
            .setContentTitle(title())
            .setContentText(if (phase == "retrying") t("android.notify.waiting") else "")
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setSilent(true)
            .setProgress(if (total > 0) 1000 else 0, if (total > 0) (done * 1000 / total).toInt() else 0, total <= 0)
            .build()

    private fun foregroundInfo(done: Long, total: Long, phase: String) =
        ForegroundInfo(notifyId, notification(done, total, phase), ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC)

    private fun notifyDone(text: String) {
        val n = NotificationCompat.Builder(applicationContext, CHANNEL)
            .setSmallIcon(R.drawable.ic_notification)
            .setContentTitle(text)
            .setAutoCancel(true)
            .setContentIntent(launchIntent(applicationContext))
            .build()
        post(notifyId xor 0x5f5f, n)
    }

    /** Notifications are optional: without the permission (Android 13+) transfers simply run silently. */
    private fun post(id: Int, n: android.app.Notification) {
        if (Build.VERSION.SDK_INT >= 33 &&
            ContextCompat.checkSelfPermission(applicationContext, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
        ) return
        try {
            NotificationManagerCompat.from(applicationContext).notify(id, n)
        } catch (e: SecurityException) {
            // revoked meanwhile: nothing to show
        }
    }

    /** A read from the server failed mid-stream: the network, not this phone. */
    private class NetworkReadException(cause: IOException) : IOException(cause)

    companion object {
        const val SPEC = "spec"
        const val PHASE = "phase"
        const val DONE = "done"
        const val TOTAL = "total"
        const val ERROR = "error"
        const val SAVED_AS = "savedAs"
        const val URI = "uri"
        const val CHANNEL = "transfers"
        private const val MAX_ATTEMPTS = 30

        fun ensureChannel(context: Context) {
            val nm = context.getSystemService(NotificationManager::class.java)
            if (nm.getNotificationChannel(CHANNEL) == null) {
                nm.createNotificationChannel(NotificationChannel(CHANNEL, t("android.notify.channel"), NotificationManager.IMPORTANCE_LOW))
            }
        }

        fun launchIntent(context: Context) = android.app.PendingIntent.getActivity(
            context, 0,
            context.packageManager.getLaunchIntentForPackage(context.packageName),
            android.app.PendingIntent.FLAG_IMMUTABLE or android.app.PendingIntent.FLAG_UPDATE_CURRENT,
        )
    }
}

/** The upload no longer needs its source: drop the read grant, or delete the private copy. */
internal fun releaseSource(ctx: Context, uriText: String) {
    val uri = Uri.parse(uriText)
    if (Outbox.isOutbox(ctx, uri)) Outbox.delete(ctx, uri)
    else runCatching { ctx.contentResolver.releasePersistableUriPermission(uri, Intent.FLAG_GRANT_READ_URI_PERMISSION) }
}

/** Discards server-side sessions of an upload the user gave up on (so no partial data lingers). */
internal fun discardUpload(api: KbApi, spec: TransferSpec) {
    runCatching {
        api.listUploads()
            .filter { it.areaId == spec.area && it.path == spec.path && it.name == spec.name && (spec.size == null || it.size == spec.size) }
            .forEach { api.abortUpload(it.id) }
    }
}

class DiscardWorker(context: Context, params: WorkerParameters) : Worker(context, params) {
    override fun doWork(): Result {
        val spec = Transfers.CODEC.decodeFromString(TransferSpec.serializer(), inputData.getString(TransferWorker.SPEC)!!)
        if (runAttemptCount == 0) spec.uri?.let { releaseSource(applicationContext, it) }
        val api = (applicationContext as KbApp).api(spec.serverId) ?: return Result.success()
        return try {
            if (api.currentUser == null && !api.resume()) return Result.success()
            discardUpload(api, spec)
            Result.success()
        } catch (e: ApiException) {
            if (e.transient && runAttemptCount < 10) Result.retry() else Result.success()
        }
    }

    companion object {
        fun enqueue(context: Context, spec: TransferSpec) {
            WorkManager.getInstance(context).enqueue(
                OneTimeWorkRequestBuilder<DiscardWorker>()
                    .setInputData(workDataOf(TransferWorker.SPEC to Transfers.CODEC.encodeToString(TransferSpec.serializer(), spec)))
                    .setConstraints(Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build())
                    .build(),
            )
        }
    }
}
