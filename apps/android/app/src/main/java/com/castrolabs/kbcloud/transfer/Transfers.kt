package com.castrolabs.kbcloud.transfer

import android.content.Context
import android.content.Intent
import android.net.Uri
import androidx.work.BackoffPolicy
import androidx.work.Constraints
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.WorkInfo
import androidx.work.WorkManager
import androidx.work.workDataOf
import java.util.UUID
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json

/** What to transfer. Stored with the work request so a transfer survives the app being closed. */
@Serializable
data class TransferSpec(
    val kind: String, // upload | download
    val serverId: String,
    val area: String,
    /** Upload: destination folder. Download: the file's path. */
    val path: String,
    val name: String,
    /** Upload: the picked document. */
    val uri: String? = null,
    val size: Long? = null,
    /** Download: the entry's modification time, used to resume only an unchanged file. */
    val modified: String? = null,
    val policy: String = "Fail",
) {
    val isUpload get() = kind == UPLOAD

    companion object {
        const val UPLOAD = "upload"
        const val DOWNLOAD = "download"
    }
}

/** A transfer as the screens show it. */
data class TransferItem(
    val id: UUID,
    val spec: TransferSpec,
    val state: WorkInfo.State,
    val phase: String?,
    val done: Long,
    val total: Long,
    /** Failure code (an API ErrorCode, "local", "size_unknown", "unauthorized"…) or null. */
    val error: String?,
    /** Name it was saved as (may differ when renamed to avoid a clash). */
    val savedAs: String?,
    /** Download: where it was saved (content:// in Downloads), to open it. */
    val savedUri: String? = null,
) {
    val finished get() = state.isFinished
    val conflict get() = state == WorkInfo.State.FAILED && error == "file.exists"
}

/**
 * Upload and download queue on WorkManager: transfers continue with the app
 * in the background, wait for the network, and resume after interruptions
 * (uploads from the server's last confirmed byte, downloads from the bytes
 * already written). Cancelling is explicit and discards an upload's session.
 */
class Transfers(private val context: Context) {
    private val wm get() = WorkManager.getInstance(context)
    private val prefs = context.getSharedPreferences("transfers", Context.MODE_PRIVATE)
    private val hidden = MutableStateFlow(prefs.getStringSet("hidden", emptySet())!!.toSet())
    private val codec = Json { ignoreUnknownKeys = true }

    fun enqueue(spec: TransferSpec): UUID {
        if (spec.uri != null && spec.isUpload && !spec.uri.startsWith("file:")) {
            // Keep read access across restarts until the upload ends.
            runCatching { context.contentResolver.takePersistableUriPermission(Uri.parse(spec.uri), Intent.FLAG_GRANT_READ_URI_PERMISSION) }
        }
        val req = OneTimeWorkRequestBuilder<TransferWorker>()
            .setInputData(workDataOf(TransferWorker.SPEC to codec.encodeToString(TransferSpec.serializer(), spec)))
            .setConstraints(Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build())
            .setBackoffCriteria(BackoffPolicy.EXPONENTIAL, 15, TimeUnit.SECONDS)
            .addTag(TAG)
            .addTag(SPEC_TAG + codec.encodeToString(TransferSpec.serializer(), spec))
            .build()
        wm.enqueue(req)
        return req.id
    }

    val items: Flow<List<TransferItem>> by lazy { combine(wm.getWorkInfosByTagFlow(TAG), hidden) { infos, hide ->
        infos.filter { it.id.toString() !in hide }.mapNotNull { info ->
            val spec = info.tags.firstOrNull { it.startsWith(SPEC_TAG) }
                ?.let { runCatching { codec.decodeFromString(TransferSpec.serializer(), it.removePrefix(SPEC_TAG)) }.getOrNull() }
                ?: return@mapNotNull null
            val p = info.progress
            val out = info.outputData
            TransferItem(
                id = info.id,
                spec = spec,
                state = info.state,
                phase = p.getString(TransferWorker.PHASE),
                done = if (info.state == WorkInfo.State.SUCCEEDED) spec.size ?: 0 else p.getLong(TransferWorker.DONE, 0),
                total = p.getLong(TransferWorker.TOTAL, spec.size ?: 0),
                error = out.getString(TransferWorker.ERROR),
                savedAs = out.getString(TransferWorker.SAVED_AS),
                savedUri = out.getString(TransferWorker.URI),
            )
        }
    } }

    /** User cancel: the worker sees it and, for an upload, discards the server session. */
    fun cancel(item: TransferItem) {
        markCancelled(item.id)
        wm.cancelWorkById(item.id)
        // A queued upload never runs again: discard its server session and its private copy now.
        if (item.spec.isUpload) DiscardWorker.enqueue(context, item.spec)
    }

    /** Re-runs a failed transfer, optionally with a conflict policy (Rename or Replace). */
    fun retry(item: TransferItem, policy: String? = null) {
        hide(listOf(item.id))
        enqueue(if (policy != null) item.spec.copy(policy = policy) else item.spec)
    }

    /** Removes a failed transfer from the list, discarding any upload left on the server. */
    fun dismiss(item: TransferItem) {
        hide(listOf(item.id))
        if (item.spec.isUpload && item.state == WorkInfo.State.FAILED) {
            DiscardWorker.enqueue(context, item.spec)
        }
    }

    fun clearFinished(items: List<TransferItem>) {
        val done = items.filter { it.finished && !it.conflict }
        hide(done.map { it.id })
    }

    internal fun wasCancelled(id: UUID) = prefs.getStringSet("cancelled", emptySet())!!.contains(id.toString())

    private fun markCancelled(id: UUID) {
        val s = prefs.getStringSet("cancelled", emptySet())!!.toMutableSet().apply { add(id.toString()) }
        prefs.edit().putStringSet("cancelled", s).apply()
    }

    private fun hide(ids: List<UUID>) {
        val s = hidden.value + ids.map { it.toString() }
        prefs.edit().putStringSet("hidden", s).apply()
        hidden.value = s
    }

    companion object {
        const val TAG = "transfer"
        private const val SPEC_TAG = "spec:"
        internal val CODEC = Json { ignoreUnknownKeys = true }
    }
}
