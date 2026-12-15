package com.castrolabs.kbcloud.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.work.WorkInfo
import com.castrolabs.kbcloud.L
import com.castrolabs.kbcloud.t
import com.castrolabs.kbcloud.transfer.TransferItem

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun TransfersScreen(m: AppModel) {
    val items by m.transfers.items.collectAsState(initial = emptyList())
    var cancel by remember { mutableStateOf<TransferItem?>(null) }
    var replace by remember { mutableStateOf<TransferItem?>(null) }
    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(t("admin.files.transfers")) },
                navigationIcon = { TextButton(onClick = { m.back() }) { Text("←") } },
                actions = {
                    if (items.any { it.finished && !it.conflict }) {
                        TextButton(onClick = { m.transfers.clearFinished(items) }) { Text(t("web.upload.clear")) }
                    }
                },
            )
        },
    ) { pad ->
        LazyColumn(Modifier.padding(pad).fillMaxSize()) {
            item { Text(t("android.files.savedTo"), Modifier.padding(16.dp), style = MaterialTheme.typography.bodySmall) }
            items(items.sortedBy { it.finished }, key = { it.id }) { it ->
                TransferRow(it, onCancel = { cancel = it }, onReplace = { replace = it }, m = m)
                HorizontalDivider()
            }
        }
    }
    cancel?.let { item ->
        AlertDialog(
            onDismissRequest = { cancel = null },
            text = { Text(t("android.transfers.cancelConfirm", "name" to item.spec.name)) },
            confirmButton = { TextButton(onClick = { cancel = null; m.transfers.cancel(item) }) { Text(t("common.ok")) } },
            dismissButton = { TextButton(onClick = { cancel = null }) { Text(t("common.cancel")) } },
        )
    }
    replace?.let { item ->
        AlertDialog(
            onDismissRequest = { replace = null },
            text = { Text(t("web.upload.confirmReplace", "name" to item.spec.name)) },
            confirmButton = { TextButton(onClick = { replace = null; m.transfers.retry(item, "Replace") }) { Text(t("web.upload.replace")) } },
            dismissButton = { TextButton(onClick = { replace = null }) { Text(t("common.cancel")) } },
        )
    }
}

@Composable
private fun TransferRow(it: TransferItem, onCancel: () -> Unit, onReplace: () -> Unit, m: AppModel) {
    Column(Modifier.fillMaxWidth().padding(16.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
        Text((if (it.spec.isUpload) "↑ " else "↓ ") + it.spec.name, maxLines = 2, overflow = TextOverflow.Ellipsis)
        Text(status(it), style = MaterialTheme.typography.bodySmall, color = if (it.state == WorkInfo.State.FAILED) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant)
        if (!it.finished) {
            if (it.total > 0 && it.phase != null) LinearProgressIndicator(progress = { (it.done.toFloat() / it.total).coerceIn(0f, 1f) }, modifier = Modifier.fillMaxWidth())
            else LinearProgressIndicator(Modifier.fillMaxWidth())
        }
        Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
            if (!it.finished) TextButton(onClick = onCancel) { Text(t("common.cancel")) }
            if (it.conflict) {
                TextButton(onClick = { m.transfers.retry(it, "Rename") }) { Text(t("web.upload.keepBoth")) }
                TextButton(onClick = onReplace) { Text(t("web.upload.replace")) }
            }
            if (it.state == WorkInfo.State.FAILED && !it.conflict && it.error != "cancelled") {
                if (it.error == "unauthorized") Text(t("android.transfers.signInAgain"), style = MaterialTheme.typography.bodySmall)
                TextButton(onClick = { m.transfers.retry(it) }) { Text(t("web.upload.retry")) }
            }
            if (it.state == WorkInfo.State.FAILED) TextButton(onClick = { m.transfers.dismiss(it) }) { Text(t("common.close")) }
            if (it.state == WorkInfo.State.SUCCEEDED && !it.spec.isUpload && it.savedUri != null) {
                val ctx = androidx.compose.ui.platform.LocalContext.current
                TextButton(onClick = { openFile(ctx, it.savedUri, m) }) { Text(t("android.transfers.open")) }
            }
        }
    }
}

private fun status(it: TransferItem): String = when (it.state) {
    WorkInfo.State.ENQUEUED, WorkInfo.State.BLOCKED ->
        if (it.done > 0) t("android.notify.waiting") else t("web.upload.queued")
    WorkInfo.State.RUNNING -> when (it.phase) {
        "hashing" -> t("admin.files.hashing")
        "retrying" -> t("web.upload.retrying")
        else -> (if (it.spec.isUpload) t("web.upload.uploading") else t("admin.files.receiving")) + " · " +
            t("web.upload.progress", "sent" to bytes(it.done), "total" to bytes(it.total))
    }
    WorkInfo.State.SUCCEEDED -> (if (it.spec.isUpload) t("web.upload.done") else t("admin.files.downloaded")) +
        (it.savedAs?.takeIf { n -> n != it.spec.name }?.let { n -> if (it.spec.isUpload) " · " + t("admin.files.savedAs", "name" to n) else " · $n" } ?: "")
    WorkInfo.State.CANCELLED -> t("web.upload.cancelled")
    WorkInfo.State.FAILED -> when (it.error) {
        "cancelled" -> t("web.upload.cancelled")
        "file.exists" -> t("web.upload.conflict")
        "local" -> t("android.transfers.localError")
        "size_unknown" -> t("android.transfers.sizeUnknown")
        null -> t("web.upload.failed")
        else -> L.catalog.error(it.error)
    }
}

/** Opens a downloaded file with whatever app the phone has for its type. */
internal fun openFile(ctx: android.content.Context, uri: String, m: AppModel) {
    val u = android.net.Uri.parse(uri)
    val intent = android.content.Intent(android.content.Intent.ACTION_VIEW)
        .setDataAndType(u, ctx.contentResolver.getType(u) ?: "*/*")
        .addFlags(android.content.Intent.FLAG_GRANT_READ_URI_PERMISSION or android.content.Intent.FLAG_ACTIVITY_NEW_TASK)
    try {
        ctx.startActivity(intent)
    } catch (e: android.content.ActivityNotFoundException) {
        m.message = t("android.transfers.noApp")
    } catch (e: SecurityException) {
        m.message = t("android.transfers.noApp")
    }
}
