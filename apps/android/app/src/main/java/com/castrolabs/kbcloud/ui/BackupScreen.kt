package com.castrolabs.kbcloud.ui

import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Button
import androidx.compose.material3.Checkbox
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.work.WorkInfo
import androidx.work.WorkManager
import com.castrolabs.kbcloud.L
import com.castrolabs.kbcloud.backup.Backup
import com.castrolabs.kbcloud.backup.BackupWorker
import com.castrolabs.kbcloud.backup.MediaStoreSource
import com.castrolabs.kbcloud.t
import java.time.Instant
import kotlinx.coroutines.flow.combine

/** Photo and video backup: where to, which albums, when, and how it went (ADR-0023). */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun BackupScreen(m: AppModel) {
    val ctx = LocalContext.current
    val cfg = m.backup
    val askNotify = rememberNotificationPermission()
    val ask = rememberLauncherForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) { m.refreshBackup() }
    val hasAccess = MediaStoreSource.fullAccess(ctx) || MediaStoreSource.partialAccess(ctx)
    val wm = remember { WorkManager.getInstance(ctx) }
    val work by remember {
        combine(
            wm.getWorkInfosForUniqueWorkFlow(Backup.PERIODIC),
            wm.getWorkInfosForUniqueWorkFlow(Backup.ON_NEW),
            wm.getWorkInfosForUniqueWorkFlow(Backup.NOW),
        ) { a, b, c -> Pair(a + b + c, c) }
    }.collectAsState(initial = Pair(emptyList(), emptyList()))
    val running = work.first.firstOrNull { it.state == WorkInfo.State.RUNNING }
    // "Back up now" pressed but held back by its conditions (Wi-Fi, charging).
    val waiting = running == null && work.second.any { it.state == WorkInfo.State.ENQUEUED }
    // A pass that just ended changes the counts.
    LaunchedEffect(running == null) { m.refreshBackup() }

    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(t("android.backup.title")) },
                navigationIcon = { TextButton(onClick = { m.back() }) { Text("←") } },
            )
        },
    ) { pad ->
        LazyColumn(Modifier.padding(pad).fillMaxSize().padding(horizontal = 16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            item {
                Text(t("android.backup.intro"), style = MaterialTheme.typography.bodyMedium)
                Text(t("android.backup.safety"), style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(top = 4.dp))
                m.message?.let { Text(it, color = MaterialTheme.colorScheme.primary, modifier = Modifier.padding(top = 8.dp)) }
            }

            if (!hasAccess) item {
                Text(t("android.backup.needsPermission"), color = MaterialTheme.colorScheme.error)
                Button(onClick = { ask.launch(MediaStoreSource.permissions()) }) { Text(t("android.backup.grant")) }
            } else if (MediaStoreSource.partialAccess(ctx)) item {
                Text(t("android.backup.partial"), style = MaterialTheme.typography.bodySmall)
                OutlinedButton(onClick = { ask.launch(MediaStoreSource.permissions()) }) { Text(t("android.backup.grantAll")) }
            }

            item {
                HorizontalDivider()
                Text(t("android.backup.destination"), style = MaterialTheme.typography.titleSmall, modifier = Modifier.padding(top = 8.dp))
                Text(
                    if (cfg.hasDestination) "${m.backupServerName ?: ""} · ${cfg.baseLabel}" else t("android.backup.noDestination"),
                    style = MaterialTheme.typography.bodyMedium,
                )
                val here = m.listing?.canWrite == true && m.root != null
                OutlinedButton(onClick = { m.backupHere() }, enabled = here) { Text(t("android.backup.useCurrent")) }
                if (!here) Text(t("android.backup.useCurrentHint"), style = MaterialTheme.typography.bodySmall)
            }

            item {
                HorizontalDivider()
                Text(t("android.backup.albums"), style = MaterialTheme.typography.titleSmall, modifier = Modifier.padding(top = 8.dp))
                if (hasAccess && m.albums?.isEmpty() == true) Text(t("android.backup.noAlbums"), style = MaterialTheme.typography.bodySmall)
            }
            items(m.albums.orEmpty(), key = { it.id }) { a ->
                val on = a.id in cfg.albums
                Row(
                    Modifier.fillMaxWidth().clickable { m.updateBackup(cfg.copy(albums = if (on) cfg.albums - a.id else cfg.albums + a.id)) },
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Checkbox(checked = on, onCheckedChange = null)
                    Text("${a.name} (${a.count})", Modifier.padding(start = 8.dp))
                }
            }

            item {
                HorizontalDivider()
                Toggle(t("android.backup.videos"), cfg.videos) { m.updateBackup(cfg.copy(videos = it)) }
                Toggle(t("android.backup.mobileData"), cfg.mobileData) { m.updateBackup(cfg.copy(mobileData = it)) }
                if (cfg.mobileData) Text(t("android.backup.mobileWarning"), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.error)
                Toggle(t("android.backup.charging"), cfg.chargingOnly) { m.updateBackup(cfg.copy(chargingOnly = it)) }
                HorizontalDivider()
                Toggle(t("android.backup.auto"), cfg.enabled, enabled = cfg.ready && hasAccess) {
                    askNotify()
                    m.updateBackup(cfg.copy(enabled = it))
                }
                if (!cfg.ready) Text(t("android.backup.notReady"), style = MaterialTheme.typography.bodySmall)
            }

            item {
                HorizontalDivider()
                Text(t("android.backup.state"), style = MaterialTheme.typography.titleSmall, modifier = Modifier.padding(top = 8.dp))
                if (running != null) {
                    val done = running.progress.getInt(BackupWorker.DONE, 0)
                    val total = running.progress.getInt(BackupWorker.TOTAL, 0)
                    Text(t("android.backup.notifyRunning") + if (total > 0) " " + t("android.backup.progress", "done" to done, "total" to total) else "")
                    LinearProgressIndicator(progress = { if (total > 0) done.toFloat() / total else 0f }, modifier = Modifier.fillMaxWidth())
                } else if (waiting) {
                    Text(t(if (cfg.chargingOnly) "android.backup.waitingCharge" else if (cfg.mobileData) "android.backup.waitingNetwork" else "android.backup.waitingWifi"))
                }
                m.backupDone?.let { Text(t("android.backup.done", "n" to it)) }
                m.backupPending?.let { Text(t("android.backup.pending", "n" to it)) }
                val st = m.backupStatus
                if (st.at > 0) {
                    Text(
                        t("android.backup.last", "when" to (dateTime(Instant.ofEpochMilli(st.at).toString()) ?: ""), "up" to st.uploaded, "there" to st.alreadyThere),
                        style = MaterialTheme.typography.bodySmall,
                    )
                    if (st.unreadable > 0) Text(t("android.backup.unreadable", "n" to st.unreadable), style = MaterialTheme.typography.bodySmall)
                    st.error?.let { code ->
                        val reason = when (code) {
                            "permission" -> t("android.backup.needsPermission")
                            "unauthorized" -> L.catalog.error("unauthorized")
                            else -> L.catalog.error(code)
                        }
                        Text(t("android.backup.error", "reason" to reason), color = MaterialTheme.colorScheme.error)
                    }
                }
                Button(
                    onClick = { askNotify(); m.backupNow() },
                    enabled = cfg.ready && hasAccess && running == null,
                    modifier = Modifier.padding(vertical = 12.dp),
                ) { Text(t("android.backup.now")) }
            }
        }
    }
}

@Composable
private fun Toggle(label: String, value: Boolean, enabled: Boolean = true, onChange: (Boolean) -> Unit) {
    Row(Modifier.fillMaxWidth().padding(vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.weight(1f)) { Text(label) }
        Switch(checked = value, onCheckedChange = onChange, enabled = enabled)
    }
}
