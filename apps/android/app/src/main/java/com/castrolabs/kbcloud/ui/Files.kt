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
import androidx.compose.material3.Card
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
import com.castrolabs.kbcloud.core.LinkMode
import com.castrolabs.kbcloud.core.Route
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
    var renaming by remember { mutableStateOf<FileEntry?>(null) }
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
                            DropdownMenuItem(text = { Text(t("android.backup.title")) }, onClick = { menu = false; m.showBackup() })
                            HorizontalDivider()
                            DropdownMenuItem(text = { Text(t("android.files.addServer")) }, onClick = { menu = false; m.addServer() })
                            DropdownMenuItem(text = { Text(t("auth.signOut")) }, onClick = { menu = false; m.signOut() })
                            DropdownMenuItem(text = { Text(t("android.files.forget")) }, onClick = { menu = false; confirmForget = true })
                        }
                    }
                },
                actions = {
                    if (m.root != null) TextButton(onClick = { m.showTrash() }, enabled = !m.busy) { Text(t("web.files.trash")) }
                    TextButton(onClick = { m.showTransfers() }) {
                        Text(t("admin.files.transfers") + if (active > 0) " ($active)" else "")
                    }
                },
            )
        },
    ) { pad ->
        Column(Modifier.padding(pad).fillMaxSize()) {
            if (m.busy) LinearProgressIndicator(Modifier.fillMaxWidth())
            Column(Modifier.padding(horizontal = 16.dp)) {
                ModeBadge(m)
                Feedback(m)
                if (m.shared.isNotEmpty()) ShareBanner(m) { askNotify(); m.uploadShared() }
                m.update?.let { UpdateBanner(m, it) }
            }
            when {
                m.offline -> Offline(m, pending = active)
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
        val canWrite = m.listing?.canWrite == true
        AlertDialog(
            onDismissRequest = { selected = null },
            title = { Text(e.name) },
            text = {
                Column {
                    Text(listOfNotNull(if (e.isDir) null else bytes(e.size), dateTime(e.modified)).joinToString(" · "))
                    if (!e.isDir) TextButton(onClick = { selected = null; askNotify(); m.download(e) }) { Text(t("web.files.download")) }
                    if (canWrite) {
                        TextButton(onClick = { selected = null; renaming = e }) { Text(t("web.files.rename")) }
                        TextButton(onClick = { selected = null; confirmTrash = e }) { Text(t("web.files.toTrash")) }
                    }
                }
            },
            confirmButton = { TextButton(onClick = { selected = null }) { Text(t("common.close")) } },
        )
    }
    renaming?.let { e ->
        var name by remember(e) { mutableStateOf(e.name) }
        AlertDialog(
            onDismissRequest = { renaming = null },
            title = { Text(t("web.files.rename")) },
            text = { OutlinedTextField(name, { name = it }, label = { Text(t("web.files.newName")) }, singleLine = true) },
            confirmButton = {
                TextButton(onClick = { renaming = null; m.rename(e, name) }, enabled = name.isNotBlank() && name.trim() != e.name) { Text(t("common.ok")) }
            },
            dismissButton = { TextButton(onClick = { renaming = null }) { Text(t("common.cancel")) } },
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
        m.usage?.let { u ->
            item {
                Text(
                    t("web.quota.mine", "used" to bytes(u.usedBytes), "quota" to (bytes(u.quotaBytes) ?: t("web.quota.noLimit"))),
                    Modifier.padding(horizontal = 16.dp),
                    style = MaterialTheme.typography.bodySmall,
                )
            }
        }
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
        item {
            // Photos and videos of this folder and its subfolders, by month (ADR-0024).
            Row(Modifier.fillMaxWidth().combinedClickableCompat(enabled = !m.busy) { m.showGallery() }.padding(16.dp)) {
                Text("🖼", Modifier.width(36.dp))
                Text(t("web.gallery.open"))
            }
            HorizontalDivider()
        }
        if (l.entries.isEmpty()) item { Text(t("web.files.emptyFolder"), Modifier.padding(16.dp)) }
        items(l.entries, key = { it.path }) { e ->
            Row(
                Modifier.fillMaxWidth()
                    .combinedClickable(enabled = !m.busy && !e.link, onClick = { if (e.isDir) m.open(e) else onSelect(e) }, onLongClick = { onSelect(e) })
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

/** Where the server is reached from: home network, away (VPN / domain) or not at all. */
@Composable
private fun ModeBadge(m: AppModel) {
    val mode = m.link ?: return
    val (text, color) = when (mode) {
        LinkMode.LAN -> t("android.mode.lan") to MaterialTheme.colorScheme.primary
        LinkMode.WAN -> t(if (m.route == Route.PUBLIC) "android.mode.wanPublic" else "android.mode.wanVpn") to MaterialTheme.colorScheme.tertiary
        LinkMode.OFFLINE -> t("android.mode.offline") to MaterialTheme.colorScheme.error
    }
    Text("● $text", Modifier.padding(vertical = 4.dp), style = MaterialTheme.typography.labelMedium, color = color)
}

/** No server address answers: what is on the phone stays usable; transfers wait and resume by themselves. */
@Composable
private fun androidx.compose.foundation.layout.ColumnScope.Offline(m: AppModel, pending: Int) {
    val ctx = LocalContext.current
    LazyColumn(Modifier.weight(1f).fillMaxWidth()) {
        item {
            Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Text(t("android.offline.title"), style = MaterialTheme.typography.titleMedium)
                Text(t("android.offline.hint"), style = MaterialTheme.typography.bodyMedium)
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Button(onClick = { m.retry() }, enabled = !m.busy) { Text(t("common.retry")) }
                    if (pending > 0) OutlinedButton(onClick = { m.showTransfers() }) { Text(t("android.offline.pending", "n" to pending)) }
                }
            }
        }
        item { Header(t("android.offline.downloaded")) }
        if (m.downloaded.isEmpty()) item { Text(t("android.offline.none"), Modifier.padding(horizontal = 16.dp)) }
        items(m.downloaded, key = { it.uri.toString() }) { d ->
            Row(
                Modifier.fillMaxWidth().combinedClickableCompat(enabled = true) { openFile(ctx, d.uri.toString(), m) }
                    .padding(horizontal = 16.dp, vertical = 12.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text("📄", Modifier.width(36.dp))
                Column(Modifier.weight(1f)) {
                    Text(d.name, maxLines = 2, overflow = TextOverflow.Ellipsis)
                    Text(
                        listOfNotNull(bytes(d.size), d.modifiedEpochSeconds?.let { java.time.Instant.ofEpochSecond(it).toString() }?.let(::dateTime)).joinToString(" · "),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
            HorizontalDivider()
        }
    }
}

/** Shown while files shared from another app wait for a destination folder. */
@Composable
private fun ShareBanner(m: AppModel, onUpload: () -> Unit) {
    val canHere = m.root != null && m.listing?.canWrite == true
    androidx.compose.material3.Card(Modifier.fillMaxWidth().padding(vertical = 6.dp)) {
        Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(t("android.share.pick", "n" to m.shared.size))
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Button(onClick = onUpload, enabled = canHere && !m.busy) { Text(t("android.share.here")) }
                OutlinedButton(onClick = { m.cancelShare() }) { Text(t("common.cancel")) }
            }
        }
    }
}

@Composable
private fun Header(text: String) {
    Text(text, Modifier.padding(16.dp), style = MaterialTheme.typography.titleSmall, color = MaterialTheme.colorScheme.primary)
}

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

/** A newer version (ADR-0038): the user decides; the APK comes from their own server and is verified first. */
@Composable
private fun UpdateBanner(m: AppModel, u: com.castrolabs.kbcloud.core.UpdateAdvice) {
    Card(Modifier.fillMaxWidth().padding(vertical = 8.dp)) {
        Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            val v = u.newer?.version ?: ""
            Text(
                when {
                    u.offer != null -> t("update.available", "version" to v, "current" to m.appVersion)
                    u.mustUpdate -> t("update.required", "current" to m.appVersion)
                    !m.canSelfUpdate -> t("android.update.fromStore", "version" to v)
                    else -> t("update.notYet", "version" to v)
                },
            )
            val notes = u.newer?.notes.orEmpty()
            if (u.offer != null && notes.isNotBlank()) Text(notes, style = MaterialTheme.typography.bodySmall, maxLines = 6, overflow = TextOverflow.Ellipsis)
            val p = m.updateProgress
            if (p != null) {
                val total = u.offer?.size ?: 0L
                if (total > 0) LinearProgressIndicator(progress = { (p.toFloat() / total).coerceIn(0f, 1f) }, modifier = Modifier.fillMaxWidth())
                else LinearProgressIndicator(Modifier.fillMaxWidth())
            }
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                if (u.offer != null) Button(onClick = { m.installUpdate() }, enabled = p == null) { Text(t("update.install")) }
                if (!(u.mustUpdate && u.offer == null)) TextButton(onClick = { m.dismissUpdate() }, enabled = p == null) { Text(t("update.later")) }
            }
        }
    }
}
