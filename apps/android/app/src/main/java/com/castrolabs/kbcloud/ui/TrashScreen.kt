package com.castrolabs.kbcloud.ui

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
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.castrolabs.kbcloud.t

/** The open location's trash: restore only (permanent deletion stays an admin action in the panel). */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun TrashScreen(m: AppModel) {
    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(t("web.files.trash") + (m.root?.let { " · " + it.name } ?: "")) },
                navigationIcon = { TextButton(onClick = { m.back() }) { Text("←") } },
            )
        },
    ) { pad ->
        Column(Modifier.padding(pad).fillMaxSize()) {
            if (m.busy) LinearProgressIndicator(Modifier.fillMaxWidth())
            Column(Modifier.padding(horizontal = 16.dp)) { Feedback(m) }
            val items = m.trashItems
            LazyColumn(Modifier.fillMaxSize()) {
                item { Text(t("web.files.trashHint"), Modifier.padding(16.dp), style = MaterialTheme.typography.bodySmall) }
                if (items != null && items.isEmpty()) item { Text(t("web.files.trashEmpty"), Modifier.padding(16.dp)) }
                items(items ?: emptyList(), key = { it.id }) { it ->
                    Row(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 10.dp), verticalAlignment = Alignment.CenterVertically) {
                        Column(Modifier.weight(1f)) {
                            Text((if (it.isDir) "📁 " else "📄 ") + it.name, maxLines = 2, overflow = TextOverflow.Ellipsis)
                            Text(
                                listOfNotNull(it.originalPath.substringBeforeLast('/', "").ifEmpty { "/" }, bytes(it.size), dateTime(it.deletedAt)).joinToString(" · "),
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                        TextButton(onClick = { m.restore(it) }, enabled = !m.busy) { Text(t("web.files.restore")) }
                    }
                    HorizontalDivider()
                }
            }
        }
    }
    m.restoreConflict?.let { item ->
        // The server never overwrites: the name was taken meanwhile, so offer to keep both.
        AlertDialog(
            onDismissRequest = { m.restoreConflict = null },
            title = { Text(item.name) },
            text = { Text(t("web.files.keepBoth")) },
            confirmButton = { TextButton(onClick = { m.restoreConflict = null; m.restore(item, keepBoth = true) }) { Text(t("web.upload.keepBoth")) } },
            dismissButton = { TextButton(onClick = { m.restoreConflict = null }) { Text(t("common.cancel")) } },
        )
    }
}
