package com.castrolabs.kbcloud.ui

import android.Manifest
import android.content.pm.PackageManager
import android.os.Build
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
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
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import com.castrolabs.kbcloud.core.FileEntry
import com.castrolabs.kbcloud.t
import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun FilesScreen(m: AppModel) {
    val items by m.transfers.items.collectAsState(initial = emptyList())
    val active = items.count { !it.finished }
    var menu by remember { mutableStateOf(false) }
    var confirmForget by remember { mutableStateOf(false) }
    var newFolder by remember { mutableStateOf(false) }
    var selected by remember { mutableStateOf<FileEntry?>(null) }
    var confirmTrash by remember { mutableStateOf<FileEntry?>(null) }
    val askNotify = rememberNotificationPermission()

    val pick = rememberLauncherForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) { uris ->
        if (uris.isNotEmpty()) {
            askNotify()
            m.upload(uris)
        }
    }

    Scaffold(
        topBar = {
            TopAppBar(
                title = {
                    Box {
                        TextButton(onClick = { menu = true }) {
                            Text((m.server?.name ?: t("client.server")) + " ▾", maxLines = 1, overflow = TextOverflow.Ellipsis)
                        }
                        DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                            m.servers.forEach { s ->
                                DropdownMenuItem(
                                    text = { Text((if (s.serverId == m.server?.serverId) "✓ " else "    ") + s.name) },
                                    onClick = { menu = false; m.switchTo(s) },
                                )
                            }
                            HorizontalDivider()
                            DropdownMenuItem(text = { Text(t("android.files.addServer")) }, onClick = { menu = false; m.addServer() })
                            DropdownMenuItem(text = { Text(t("auth.signOut")) }, onClick = { menu = false; m.signOut() })
                            DropdownMenuItem(text = { Text(t("android.files.forget")) }, onClick = { menu = false; confirmForget = true })
                        }
                    }
                },
                actions = {
                    TextButton(onClick = { m.showTransfers() }) {
                        Text(t("admin.files.transfers") + if (active > 0) " ($active)" else "")
                    }
                },
            )
        },
    ) { pad ->
        Column(Modifier.padding(pad).fillMaxSize()) {
            if (m.busy) LinearProgressIndicator(Modifier.fillMaxWidth())
            Column(Modifier.padding(horizontal = 16.dp)) { Feedback(m) }
            when {
                m.offline -> Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    Text(t("errors.service_unavailable"))
                    Button(onClick = { m.retry() }) { Text(t("common.retry")) }
                }
                m.root == null -> Roots(m)
                else -> Folder(m, onSelect = { selected = it })
            }
            val l = m.listing
            if (m.root != null && l != null) {
                Row(Modifier.fillMaxWidth().padding(12.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    if (l.canWrite) {
                        Button(onClick = { pick.launch(arrayOf("*/*")) }, enabled = !m.busy) { Text(t("web.upload.upload")) }
                        OutlinedButton(onClick = { newFolder = true }, enabled = !m.busy) { Text(t("web.files.newFolder")) }
                    } else {
                        Text(t("web.files.readOnly"), style = MaterialTheme.typography.bodySmall)
                    }
                }
            }
        }
    }

    selected?.let { e ->
        AlertDialog(
            onDismissRequest = { selected = null },
            title = { Text(e.name) },
            text = { Text(listOfNotNull(bytes(e.size), dateTime(e.modified)).joinToString(" · ")) },
            confirmButton = {
                TextButton(onClick = { selected = null; askNotify(); m.download(e) }) { Text(t("web.files.download")) }
            },
            dismissButton = {
                Row {
                    if (m.listing?.canWrite == true) TextButton(onClick = { selected = null; confirmTrash = e }) { Text(t("web.files.toTrash")) }
                    TextButton(onClick = { selected = null }) { Text(t("common.close")) }
                }
            },
        )
    }
    confirmTrash?.let { e ->
        AlertDialog(
            onDismissRequest = { confirmTrash = null },
            text = { Text(t("web.files.confirmTrash", "name" to e.name)) },
            confirmButton = { TextButton(onClick = { confirmTrash = null; m.trash(e) }) { Text(t("web.files.toTrash")) } },
            dismissButton = { TextButton(onClick = { confirmTrash = null }) { Text(t("common.cancel")) } },
        )
    }
    if (newFolder) {
        var name by remember { mutableStateOf("") }
        AlertDialog(
            onDismissRequest = { newFolder = false },
            title = { Text(t("web.files.newFolder")) },
            text = { OutlinedTextField(name, { name = it }, label = { Text(t("web.files.folderName")) }, singleLine = true) },
            confirmButton = {
                TextButton(onClick = { newFolder = false; m.mkdir(name) }, enabled = name.isNotBlank()) { Text(t("web.files.create")) }
            },
            dismissButton = { TextButton(onClick = { newFolder = false }) { Text(t("common.cancel")) } },
        )
    }
    if (confirmForget) {
        AlertDialog(
            onDismissRequest = { confirmForget = false },
            text = { Text(t("android.files.forgetConfirm", "name" to (m.server?.name ?: ""))) },
            confirmButton = { TextButton(onClick = { confirmForget = false; m.forget() }) { Text(t("android.files.forget")) } },
            dismissButton = { TextButton(onClick = { confirmForget = false }) { Text(t("common.cancel")) } },
        )
    }
}

@Composable
private fun Roots(m: AppModel) {
    val roots = m.roots ?: return
    LazyColumn(Modifier.fillMaxSize()) {
        item { Header(t("web.files.locations")) }
        if (roots.isEmpty()) item { Text(t("web.files.noAccess"), Modifier.padding(16.dp)) }
        items(roots, key = { it.areaId + "/" + it.path }) { r ->
            Row(
                Modifier.fillMaxWidth().combinedClickableCompat(enabled = r.isAvailable && !m.busy) { m.open(r) }.padding(16.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text("🗄", Modifier.width(36.dp))
                Column(Modifier.weight(1f)) {
                    Text(r.name, style = MaterialTheme.typography.titleMedium)
                    Text(
                        listOfNotNull(r.areaName.takeIf { it != r.name }, t("storage.status.${r.status}"), if (r.canWrite) null else t("web.files.readOnly")).joinToString(" · "),
                        style = MaterialTheme.typography.bodySmall,
                        color = if (r.isAvailable) MaterialTheme.colorScheme.onSurfaceVariant else MaterialTheme.colorScheme.error,
                    )
                }
            }
            HorizontalDivider()
        }
    }
}

@Composable
private fun androidx.compose.foundation.layout.ColumnScope.Folder(m: AppModel, onSelect: (FileEntry) -> Unit) {
    val l = m.listing ?: return
    val r = m.root ?: return
    LazyColumn(Modifier.weight(1f).fillMaxWidth()) {
        item { Header(r.name + (l.path.removePrefix(r.path).takeIf { it.isNotEmpty() }?.let { " / " + it.trimStart('/').replace("/", " / ") } ?: "")) }
        item {
            Row(Modifier.fillMaxWidth().combinedClickableCompat(enabled = !m.busy) { m.up() }.padding(16.dp)) {
                Text("↰", Modifier.width(36.dp))
                Text(t("android.files.upFolder"))
            }
            HorizontalDivider()
        }
        if (l.entries.isEmpty()) item { Text(t("web.files.emptyFolder"), Modifier.padding(16.dp)) }
        items(l.entries, key = { it.path }) { e ->
            Row(
                Modifier.fillMaxWidth()
                    .combinedClickableCompat(enabled = !m.busy && !e.link) { if (e.isDir) m.open(e) else onSelect(e) }
                    .padding(horizontal = 16.dp, vertical = 12.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(if (e.link) "🔗" else if (e.isDir) "📁" else "📄", Modifier.width(36.dp))
                Column(Modifier.weight(1f)) {
                    Text(e.name, maxLines = 2, overflow = TextOverflow.Ellipsis)
                    Text(
                        if (e.link) t("web.files.linkHint") else listOfNotNull(if (e.isDir) null else bytes(e.size), dateTime(e.modified)).joinToString(" · "),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
            HorizontalDivider()
        }
        if (l.total > l.entries.size) {
            item {
                TextButton(onClick = { m.loadMore() }, enabled = !m.busy, modifier = Modifier.padding(8.dp)) {
                    Text(t("web.files.loadMore", "shown" to l.entries.size, "total" to l.total))
                }
            }
        }
    }
}

@Composable
private fun Header(text: String) {
    Text(text, Modifier.padding(16.dp), style = MaterialTheme.typography.titleSmall, color = MaterialTheme.colorScheme.primary)
}

@OptIn(ExperimentalFoundationApi::class)
private fun Modifier.combinedClickableCompat(enabled: Boolean, onClick: () -> Unit) =
    combinedClickable(enabled = enabled, onClick = onClick, onLongClick = onClick)

/** Asks once (Android 13+) for the notification permission used to show transfer progress. */
@Composable
fun rememberNotificationPermission(): () -> Unit {
    val ctx = LocalContext.current
    val launcher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { }
    return {
        if (Build.VERSION.SDK_INT >= 33 &&
            ContextCompat.checkSelfPermission(ctx, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
        ) launcher.launch(Manifest.permission.POST_NOTIFICATIONS)
    }
}

private val units = listOf("B", "KB", "MB", "GB", "TB")

fun bytes(n: Long?): String? {
    if (n == null) return null
    var v = n.toDouble()
    var i = 0
    while (v >= 1024 && i < units.size - 1) { v /= 1024; i++ }
    return if (i == 0) "$n B" else String.format(if (v < 10) "%.1f %s" else "%.0f %s", v, units[i])
}

fun dateTime(iso: String?): String? = iso?.let {
    runCatching {
        OffsetDateTime.parse(it).atZoneSameInstant(ZoneId.systemDefault())
            .format(DateTimeFormatter.ofLocalizedDateTime(FormatStyle.SHORT))
    }.getOrNull()
}
