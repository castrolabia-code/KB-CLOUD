package com.castrolabs.kbcloud.ui

import android.graphics.Bitmap
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.castrolabs.kbcloud.core.MediaItem
import com.castrolabs.kbcloud.t
import java.time.OffsetDateTime
import java.time.format.DateTimeFormatter
import java.util.Locale

/** Photos and videos of the open folder and its subfolders, by month (ADR-0024). */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun GalleryScreen(m: AppModel) {
    val items = m.media
    val current = m.viewing?.let { items?.getOrNull(it) }
    if (current != null && items != null) {
        Viewer(m, items, m.viewing!!, current)
        return
    }
    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(t("web.gallery.title") + (m.root?.let { " · " + it.name } ?: ""), maxLines = 1, overflow = TextOverflow.Ellipsis) },
                navigationIcon = { TextButton(onClick = { m.back() }) { Text("←") } },
            )
        },
    ) { pad ->
        Column(Modifier.padding(pad).fillMaxSize()) {
            if (m.busy) LinearProgressIndicator(Modifier.fillMaxWidth())
            Column(Modifier.padding(horizontal = 16.dp)) { Feedback(m) }
            val months = remember(items) { items.orEmpty().withIndex().groupBy { month(it.value.modified) } }
            LazyVerticalGrid(GridCells.Adaptive(104.dp), Modifier.fillMaxSize(), contentPadding = androidx.compose.foundation.layout.PaddingValues(4.dp), horizontalArrangement = Arrangement.spacedBy(4.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                item(span = { GridItemSpan(maxLineSpan) }) {
                    Column(Modifier.padding(horizontal = 12.dp)) {
                        Text(t("web.gallery.hint"), style = MaterialTheme.typography.bodySmall)
                        if (m.mediaTruncated) Text(t("web.gallery.truncated"), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.error)
                        if (items != null && items.isEmpty()) Text(t("web.gallery.empty"), Modifier.padding(vertical = 16.dp))
                    }
                }
                months.forEach { (label, group) ->
                    item(span = { GridItemSpan(maxLineSpan) }, key = "m:$label") {
                        Text(label, Modifier.padding(start = 12.dp, top = 12.dp, bottom = 4.dp), style = MaterialTheme.typography.titleSmall)
                    }
                    items(group, key = { it.value.path }) { (i, item) ->
                        Tile(m, item) { if (item.isVideo) m.download(item.entry()) else m.viewing = i }
                    }
                }
                if (items != null && items.size < m.mediaTotal) {
                    item(span = { GridItemSpan(maxLineSpan) }) {
                        Box(Modifier.fillMaxWidth().padding(12.dp), contentAlignment = Alignment.Center) {
                            OutlinedButton(onClick = { m.moreMedia() }, enabled = !m.busy) {
                                Text(t("web.gallery.loadMore", "shown" to items.size, "total" to m.mediaTotal))
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun Tile(m: AppModel, item: MediaItem, onClick: () -> Unit) {
    val bmp by produceState<Bitmap?>(null, item.path, item.modified) { value = m.thumbnail(item, 256) }
    Box(
        Modifier.aspectRatio(1f).background(MaterialTheme.colorScheme.surfaceVariant).clickable(onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        val b = bmp
        if (b != null) {
            Image(b.asImageBitmap(), contentDescription = item.name, Modifier.fillMaxSize(), contentScale = ContentScale.Crop)
        } else {
            Column(horizontalAlignment = Alignment.CenterHorizontally, modifier = Modifier.padding(6.dp)) {
                if (item.isVideo) Text("▶", style = MaterialTheme.typography.headlineSmall)
                Text(
                    if (item.isVideo) t("web.gallery.video") else item.name,
                    style = MaterialTheme.typography.labelSmall,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}

/** One photo full screen; videos are skipped (no built-in player: they are downloaded and opened). */
@Composable
private fun Viewer(m: AppModel, items: List<MediaItem>, index: Int, item: MediaItem) {
    val bmp by produceState<Bitmap?>(null, item.path, item.modified) { value = m.thumbnail(item, 1024) }
    fun step(d: Int) {
        var i = index + d
        while (i in items.indices && items[i].isVideo) i += d
        if (i in items.indices) m.viewing = i
    }
    Column(Modifier.fillMaxSize().background(Color.Black)) {
        Row(Modifier.fillMaxWidth().padding(8.dp), verticalAlignment = Alignment.CenterVertically) {
            TextButton(onClick = { m.viewing = null }) { Text("✕", color = Color.White) }
            Column(Modifier.weight(1f)) {
                Text(item.name, color = Color.White, maxLines = 1, overflow = TextOverflow.Ellipsis)
                Text(listOfNotNull(dateTime(item.modified), bytes(item.size)).joinToString(" · "), color = Color.LightGray, style = MaterialTheme.typography.bodySmall)
            }
        }
        Row(Modifier.fillMaxWidth().padding(horizontal = 8.dp), horizontalArrangement = Arrangement.End) {
            TextButton(onClick = { m.download(item.entry()) }) { Text(t("web.files.download"), color = Color.White) }
            TextButton(onClick = { m.openFolderOf(item) }) { Text(t("web.gallery.openFolder"), color = Color.White) }
        }
        Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.Center) {
            val b = bmp
            if (b != null) Image(b.asImageBitmap(), contentDescription = item.name, Modifier.fillMaxSize(), contentScale = ContentScale.Fit)
            else Text(item.name, color = Color.LightGray)
        }
        Row(Modifier.fillMaxWidth().padding(8.dp), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
            TextButton(onClick = { step(-1) }, enabled = index > 0) { Text("‹ " + t("web.gallery.prev"), color = Color.White) }
            TextButton(onClick = { step(1) }, enabled = index < items.size - 1) { Text(t("web.gallery.next") + " ›", color = Color.White) }
        }
    }
}

private val MONTH = DateTimeFormatter.ofPattern("LLLL yyyy")

/** "Diciembre 2026" in the phone's language. */
internal fun month(iso: String): String = runCatching {
    OffsetDateTime.parse(iso).atZoneSameInstant(java.time.ZoneId.systemDefault()).format(MONTH.withLocale(Locale.getDefault()))
        .replaceFirstChar { it.titlecase(Locale.getDefault()) }
}.getOrDefault("")
