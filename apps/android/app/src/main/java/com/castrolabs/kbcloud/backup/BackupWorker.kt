package com.castrolabs.kbcloud.backup

import android.content.Context
import android.content.pm.ServiceInfo
import android.provider.MediaStore
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.work.Constraints
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.ExistingWorkPolicy
import androidx.work.ForegroundInfo
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.PeriodicWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.Worker
import androidx.work.WorkerParameters
import androidx.work.workDataOf
import com.castrolabs.kbcloud.KbApp
import com.castrolabs.kbcloud.R
import com.castrolabs.kbcloud.core.ApiException
import com.castrolabs.kbcloud.t
import com.castrolabs.kbcloud.transfer.TransferWorker
import java.time.Duration
import java.util.concurrent.TimeUnit
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json

/** The outcome of the last pass, as the backup screen shows it. */
@Serializable
data class BackupStatus(
    val at: Long = 0,
    val uploaded: Int = 0,
    val alreadyThere: Int = 0,
    val unreadable: Int = 0,
    val remaining: Int = 0,
    /** An API ErrorCode, "permission" or "unauthorized"; null when the pass went fine. */
    val error: String? = null,
)

/** Settings and last status, in private preferences. */
class BackupStore(private val context: Context) {
    private val prefs = context.getSharedPreferences("backup", Context.MODE_PRIVATE)
    private val codec = Json { ignoreUnknownKeys = true }

    var config: BackupConfig
        get() = prefs.getString("config", null)?.let { runCatching { codec.decodeFromString(BackupConfig.serializer(), it) }.getOrNull() } ?: BackupConfig()
        set(v) = prefs.edit().putString("config", codec.encodeToString(BackupConfig.serializer(), v)).apply()

    var status: BackupStatus
        get() = prefs.getString("status", null)?.let { runCatching { codec.decodeFromString(BackupStatus.serializer(), it) }.getOrNull() } ?: BackupStatus()
        set(v) = prefs.edit().putString("status", codec.encodeToString(BackupStatus.serializer(), v)).apply()

    /** Saves new settings and reschedules. A new destination starts the record over (nothing is deleted anywhere). */
    fun update(next: BackupConfig) {
        val prev = config
        if (prev.serverId != next.serverId || prev.areaId != next.areaId || prev.basePath != next.basePath) {
            SqliteLedger(context).use { it.clear() }
            status = BackupStatus()
        }
        config = next
        Backup.schedule(context)
    }
}

/** Schedules backup passes: periodically, soon after a new photo, and on demand. */
object Backup {
    const val PERIODIC = "photo-backup"
    const val ON_NEW = "photo-backup-new"
    const val NOW = "photo-backup-now"

    private fun constraints(cfg: BackupConfig) = Constraints.Builder()
        .setRequiredNetworkType(if (cfg.mobileData) NetworkType.CONNECTED else NetworkType.UNMETERED)
        .setRequiresCharging(cfg.chargingOnly)
        .setRequiresBatteryNotLow(true)

    fun schedule(context: Context) {
        val wm = WorkManager.getInstance(context)
        val cfg = BackupStore(context).config
        if (!cfg.enabled || !cfg.ready) {
            wm.cancelUniqueWork(PERIODIC)
            wm.cancelUniqueWork(ON_NEW)
            return
        }
        wm.enqueueUniquePeriodicWork(
            PERIODIC, ExistingPeriodicWorkPolicy.UPDATE,
            PeriodicWorkRequestBuilder<BackupWorker>(6, TimeUnit.HOURS).setConstraints(constraints(cfg).build()).build(),
        )
        watchNewMedia(context, cfg)
    }

    /** A pass a little after photos or videos are added (the trigger fires once; the worker arms it again). */
    internal fun watchNewMedia(context: Context, cfg: BackupConfig) {
        val c = constraints(cfg)
            .addContentUriTrigger(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, true)
            .addContentUriTrigger(MediaStore.Video.Media.EXTERNAL_CONTENT_URI, true)
            .setTriggerContentUpdateDelay(Duration.ofSeconds(30))
            .setTriggerContentMaxDelay(Duration.ofMinutes(10))
            .build()
        WorkManager.getInstance(context).enqueueUniqueWork(
            ON_NEW, ExistingWorkPolicy.REPLACE,
            OneTimeWorkRequestBuilder<BackupWorker>().setConstraints(c).setInputData(workDataOf(BackupWorker.REARM to true)).build(),
        )
    }

    /** "Back up now": still waits for the allowed network and charging, as configured. */
    fun now(context: Context) {
        val cfg = BackupStore(context).config
        WorkManager.getInstance(context).enqueueUniqueWork(
            NOW, ExistingWorkPolicy.KEEP,
            OneTimeWorkRequestBuilder<BackupWorker>().setConstraints(constraints(cfg).build())
                .setInputData(workDataOf(BackupWorker.MANUAL to true)).build(),
        )
    }
}

class BackupWorker(context: Context, params: WorkerParameters) : Worker(context, params) {
    private val app = context.applicationContext as KbApp
    private val store = BackupStore(context)
    private val notifyId = 0x6b6201

    override fun doWork(): Result {
        val cfg = store.config
        try {
            if (!cfg.ready || !cfg.enabled && !inputData.getBoolean(MANUAL, false)) return Result.success()
            if (!MediaStoreSource.fullAccess(applicationContext) && !MediaStoreSource.partialAccess(applicationContext)) {
                store.status = store.status.copy(at = System.currentTimeMillis(), error = "permission")
                return Result.success()
            }
            if (!BackupRunner.running.compareAndSet(false, true)) return Result.success()
            try {
                return pass(cfg)
            } finally {
                BackupRunner.running.set(false)
            }
        } finally {
            if (inputData.getBoolean(REARM, false) && cfg.enabled && cfg.ready) Backup.watchNewMedia(applicationContext, cfg)
        }
    }

    private fun pass(cfg: BackupConfig): Result {
        TransferWorker.ensureChannel(applicationContext)
        runCatching { setForegroundAsync(foreground(0, 0)).get(10, TimeUnit.SECONDS) }
        val api = app.api(cfg.serverId) ?: return failed("unauthorized")
        return try {
            if (api.currentUser == null && !api.resume()) return failed("unauthorized")
            val r = SqliteLedger(applicationContext).use { ledger ->
                BackupRunner(api, cfg, MediaStoreSource(applicationContext), ledger).run(
                    progress = { done, total, _ -> setProgressAsync(workDataOf(DONE to done, TOTAL to total)); post(foreground(done, total).notification) },
                    stopped = { isStopped },
                )
            }
            store.status = BackupStatus(System.currentTimeMillis(), r.uploaded, r.alreadyThere, r.unreadable, r.remaining)
            if (r.remaining > 0 && !isStopped) Result.retry() else Result.success()
        } catch (e: ApiException) {
            if (e.transient && runAttemptCount < 10) Result.retry() else failed(e.code)
        } finally {
            NotificationManagerCompat.from(applicationContext).cancel(notifyId)
        }
    }

    /** Records the problem and tells the user once; the next pass tries again. */
    private fun failed(code: String): Result {
        store.status = store.status.copy(at = System.currentTimeMillis(), error = code)
        post(
            NotificationCompat.Builder(applicationContext, TransferWorker.CHANNEL)
                .setSmallIcon(R.drawable.ic_notification)
                .setContentTitle(t("android.backup.notifyFailed"))
                .setAutoCancel(true)
                .setContentIntent(TransferWorker.launchIntent(applicationContext))
                .build(),
            notifyId + 1,
        )
        return Result.success()
    }

    private fun foreground(done: Int, total: Int) = ForegroundInfo(
        notifyId,
        NotificationCompat.Builder(applicationContext, TransferWorker.CHANNEL)
            .setSmallIcon(R.drawable.ic_notification)
            .setContentTitle(t("android.backup.notifyRunning"))
            .setContentText(if (total > 0) t("android.backup.progress", "done" to done, "total" to total) else "")
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setSilent(true)
            .setProgress(total, done, total == 0)
            .build(),
        ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC,
    )

    private fun post(n: android.app.Notification, id: Int = notifyId) {
        if (!MediaStoreSource.granted(applicationContext, android.Manifest.permission.POST_NOTIFICATIONS) && android.os.Build.VERSION.SDK_INT >= 33) return
        try {
            NotificationManagerCompat.from(applicationContext).notify(id, n)
        } catch (e: SecurityException) {
            // notifications were turned off meanwhile
        }
    }

    companion object {
        const val MANUAL = "manual"
        const val REARM = "rearm"
        const val DONE = "done"
        const val TOTAL = "total"
    }
}
