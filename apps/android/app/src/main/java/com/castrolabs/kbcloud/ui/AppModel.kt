package com.castrolabs.kbcloud.ui

import android.app.Application
import android.net.Uri
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.sync.withPermit
import com.castrolabs.kbcloud.KbApp
import com.castrolabs.kbcloud.backup.Album
import com.castrolabs.kbcloud.backup.Backup
import com.castrolabs.kbcloud.backup.BackupConfig
import com.castrolabs.kbcloud.backup.BackupPlan
import com.castrolabs.kbcloud.backup.BackupStore
import com.castrolabs.kbcloud.backup.MediaStoreSource
import com.castrolabs.kbcloud.backup.SqliteLedger
import com.castrolabs.kbcloud.core.ApiException
import com.castrolabs.kbcloud.core.FileEntry
import com.castrolabs.kbcloud.core.FileListing
import com.castrolabs.kbcloud.core.FileRoot
import com.castrolabs.kbcloud.core.Fingerprint
import com.castrolabs.kbcloud.core.KbApi
import com.castrolabs.kbcloud.core.LinkMode
import com.castrolabs.kbcloud.core.PairingLink
import com.castrolabs.kbcloud.core.Route
import com.castrolabs.kbcloud.core.Routes
import com.castrolabs.kbcloud.data.Downloaded
import okhttp3.HttpUrl.Companion.toHttpUrl
import com.castrolabs.kbcloud.core.ProbeResult
import com.castrolabs.kbcloud.data.SavedServer
import com.castrolabs.kbcloud.errorText
import com.castrolabs.kbcloud.t
import com.castrolabs.kbcloud.transfer.ContentSource
import com.castrolabs.kbcloud.transfer.SizeUnknownException
import com.castrolabs.kbcloud.transfer.TransferSpec
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

sealed interface Screen {
    data object Start : Screen
    data object Connect : Screen
    /** [alt]: further verified addresses of the same server (from a pairing link). */
    data class Trust(val probe: ProbeResult, val changed: Boolean, val alt: List<String> = emptyList()) : Screen
    data class Login(val server: SavedServer, val needsCode: Boolean = false) : Screen
    data object Files : Screen
    data object Transfers : Screen
    data object Trash : Screen
    data object Backup : Screen
    data object Gallery : Screen
}

/** All screen state. API calls are blocking and run on Dispatchers.IO; state changes on the main thread. */
class AppModel(application: Application) : AndroidViewModel(application) {
    private val app = application as KbApp
    val transfers = app.transfers

    var screen by mutableStateOf<Screen>(Screen.Start)
        private set
    var busy by mutableStateOf(false)
        private set
    /** One-line feedback (errors and confirmations), shown until dismissed. */
    var message by mutableStateOf<String?>(null)
    var server by mutableStateOf<SavedServer?>(null)
        private set
    var servers by mutableStateOf(app.servers.all())
        private set

    var roots by mutableStateOf<List<FileRoot>?>(null)
        private set
    var root by mutableStateOf<FileRoot?>(null)
        private set
    var listing by mutableStateOf<FileListing?>(null)
        private set
    /** Set when the current server could not be reached: the files screen offers to retry. */
    var offline by mutableStateOf(false)
        private set
    /** At home (LAN), away (WAN: VPN or public domain) or no server reachable (OFFLINE); null before the first check. */
    var link by mutableStateOf<LinkMode?>(null)
        private set
    /** How the address in use reaches the server, while online. */
    var route by mutableStateOf<Route?>(null)
        private set
    /** Files this phone downloaded (Downloads/KB-CLOUD), shown while offline. */
    var downloaded by mutableStateOf<List<Downloaded>>(emptyList())
        private set

    /** Files shared to the app from another app, waiting for the user to pick a folder. */
    var shared by mutableStateOf<List<Uri>>(emptyList())
        private set
    var usage by mutableStateOf<com.castrolabs.kbcloud.core.UserUsage?>(null)
        private set
    /** A restore that found its name taken: the trash screen offers "keep both". */
    var restoreConflict by mutableStateOf<com.castrolabs.kbcloud.core.TrashItem?>(null)
    var trashItems by mutableStateOf<List<com.castrolabs.kbcloud.core.TrashItem>?>(null)
        private set

    private var api: KbApi? = null

    private val onNetwork: () -> Unit = { viewModelScope.launch { reconnect() } }

    init {
        app.networkListeners += onNetwork
        op {
            val last = app.servers.last?.let(app.servers::find) ?: app.servers.all().lastOrNull()
            if (last == null) screen = Screen.Connect else openServer(last)
        }
    }

    override fun onCleared() {
        app.networkListeners -= onNetwork
    }

    // ---- servers and sessions ----

    fun connect(address: String) = op {
        val a = address.trim()
        if (PairingLink.parse(a) != null) return@op pair(a)
        if (a.isEmpty() || ("://" in a && !a.startsWith("https://", ignoreCase = true))) {
            message = t("admin.connect.invalidAddress")
            return@op
        }
        val p = io { KbApi.probe(a) }
        val known = app.servers.find(p.info.serverId)
        if (known != null && Fingerprint.matches(known.spkiSha256, p.observedSpkiSha256)) {
            // Same server at another address (e.g. its Tailscale one): keep both and use this one first.
            openServer(remember(known.withPreferred(p.baseUrl).copy(name = p.info.serverName), sameKey = true))
        } else {
            screen = Screen.Trust(p, changed = known != null)
        }
    }

    /** The user compared the fingerprint and confirmed it. */
    fun trust(p: ProbeResult, alt: List<String> = emptyList()) = op {
        val s = SavedServer(p.info.serverId, p.info.serverName, p.baseUrl, p.observedSpkiSha256,
            alt.filter { it != p.baseUrl }.distinct().take(SavedServer.MAX_ADDRESSES - 1))
        openServer(remember(s, sameKey = false))
    }

    /** Opened from the pairing QR / link (kbcloud://add?…) of the server panel. */
    fun openLink(link: String) = op { pair(link) }

    /**
     * Tries every address in the link; keeps those where the server proves the fingerprint the link
     * names. The link can come from anywhere (a web page, a message), so a new server still needs the
     * user's confirmation on the trust screen; only addresses that proved the key are kept.
     */
    private suspend fun pair(text: String) {
        val l = PairingLink.parse(text) ?: run { message = t("android.link.invalid"); return }
        val results = io {
            val pool = java.util.concurrent.Executors.newFixedThreadPool(l.urls.size)
            try {
                l.urls.map { u -> pool.submit<Result<ProbeResult>> { runCatching { KbApi.probe(u) } } }.map { it.get() }
            } finally {
                pool.shutdownNow()
            }
        }
        val answered = results.mapNotNull { it.getOrNull() }
        val good = answered.filter { it.info.serverId == l.serverId && Fingerprint.matches(l.spkiSha256, it.observedSpkiSha256) }
            .let { list -> Routes.ordered(list) { it.baseUrl.toHttpUrl() } }
        if (good.isEmpty()) {
            if (answered.isNotEmpty()) message = t("android.link.mismatch")
            else throw results.firstNotNullOf { it.exceptionOrNull() as? ApiException ?: it.exceptionOrNull()?.let(ApiException::unreachable) }
            return
        }
        val urls = good.map { it.baseUrl }
        val known = app.servers.find(l.serverId)
        if (known != null && Fingerprint.matches(known.spkiSha256, l.spkiSha256)) {
            val merged = urls.reversed().fold(known) { acc, u -> acc.withPreferred(u) }
            openServer(remember(merged.copy(name = good.first().info.serverName), sameKey = true))
        } else {
            screen = Screen.Trust(good.first(), changed = known != null, alt = urls.drop(1))
        }
    }

    private fun remember(s: SavedServer, sameKey: Boolean): SavedServer {
        val old = app.servers.find(s.serverId)
        if (old == null || old != s) {
            if (!sameKey) app.tokens.clear(s.serverId) // a new key never inherits a session
            app.adopt(s, KbApi(s.endpoint, app.tokens))
        } else {
            app.servers.last = s.serverId
        }
        servers = app.servers.all()
        return s
    }

    private suspend fun openServer(s: SavedServer) {
        server = s
        app.servers.last = s.serverId
        resetFiles()
        val a = app.api(s.serverId) ?: return run { screen = Screen.Connect }
        api = a
        a.onSessionLost = { viewModelScope.launch { screen = Screen.Login(s) } }
        if (io { a.selectBest() } == null) {
            goOffline()
            if (a.currentUser == null && !a.hasStoredSession) screen = Screen.Login(s)
            return
        }
        online(a.route)
        when {
            a.currentUser != null -> showFiles()
            !a.hasStoredSession -> screen = Screen.Login(s)
            else -> try {
                if (io { a.resume() }) showFiles() else screen = Screen.Login(s)
            } catch (e: ApiException) {
                if (!e.transient) throw e
                goOffline() // keep the session; the files screen offers to retry
            }
        }
    }

    private fun online(r: Route) {
        route = r
        link = Routes.mode(r)
    }

    /** No address of the server answers: show what is on the phone and the pending transfers. */
    private suspend fun goOffline() {
        offline = true
        link = LinkMode.OFFLINE
        screen = Screen.Files
        downloaded = runCatching { io { Downloaded.list(app) } }.getOrDefault(emptyList())
    }

    /**
     * The phone changed networks: pick the best address again (home Wi-Fi, VPN or domain) and, if the
     * server was unreachable, come back online. Silent: no error message for a network that is still settling.
     */
    private suspend fun reconnect() {
        val a = api ?: return
        if (screen !is Screen.Files && screen !is Screen.Transfers && screen !is Screen.Trash) return
        val best = runCatching { io { a.selectBest() } }.getOrNull()
        if (best == null) {
            if (!offline) link = LinkMode.OFFLINE
            return
        }
        online(a.route)
        if (offline) runCatching { retryNow() }
    }

    fun login(username: String, password: String, code: String, recovery: String, remember: Boolean) = op {
        val s = server ?: return@op
        val a = api ?: return@op
        try {
            io { a.login(username.trim(), password, app.deviceName, code, recovery, remember) }
            showFiles()
        } catch (e: ApiException) {
            if (e.code == "auth.totp_required") screen = Screen.Login(s, needsCode = true)
            throw e
        }
    }

    fun switchTo(s: SavedServer) = op { if (s.serverId != server?.serverId) openServer(s) }

    fun addServer() {
        message = null
        screen = Screen.Connect
    }

    /** Back from the connect / trust / login screens. Returns false when there is nowhere to go. */
    fun back(): Boolean = when (val sc = screen) {
        is Screen.Transfers -> { screen = Screen.Files; true }
        is Screen.Trash -> { screen = Screen.Files; true }
        is Screen.Backup -> { screen = Screen.Files; true }
        is Screen.Gallery -> { if (viewing != null) viewing = null else screen = Screen.Files; true }
        is Screen.Files -> up()
        is Screen.Trust -> { screen = Screen.Connect; true }
        is Screen.Login -> { screen = Screen.Connect; true }
        is Screen.Connect -> if (api?.currentUser != null) { screen = Screen.Files; true } else false
        Screen.Start -> false
    }

    fun signOut() = op {
        val s = server ?: return@op
        runCatching { io { api?.logout() } } // the local session is cleared even if the server is unreachable
        resetFiles()
        screen = Screen.Login(s)
    }

    /** Signs out and removes the server from this phone. Nothing is deleted on the server. */
    fun forget() = op {
        val s = server ?: return@op
        runCatching { io { api?.logout() } }
        app.forget(s.serverId)
        servers = app.servers.all()
        api = null
        server = null
        resetFiles()
        val next = servers.lastOrNull()
        if (next != null) openServer(next) else screen = Screen.Connect
    }

    // ---- files ----

    // ---- new versions (ADR-0038) ----

    /** What the server says about newer versions of this app; null until known. */
    var update by mutableStateOf<com.castrolabs.kbcloud.core.UpdateAdvice?>(null)
        private set
    /** Bytes received while downloading an update; null when idle. */
    var updateProgress by mutableStateOf<Long?>(null)
        private set
    private var updateDismissed: String? = null

    val appVersion: String by lazy {
        runCatching { app.packageManager.getPackageInfo(app.packageName, 0).versionName }.getOrNull() ?: "0.0.0"
    }

    val canSelfUpdate: Boolean by lazy {
        runCatching {
            app.packageManager.getPackageInfo(app.packageName, android.content.pm.PackageManager.GET_PERMISSIONS)
                .requestedPermissions.orEmpty().contains(android.Manifest.permission.REQUEST_INSTALL_PACKAGES)
        }.getOrDefault(false)
    }

    private fun checkUpdates() = viewModelScope.launch {
        val a = api ?: return@launch
        val u = runCatching { io { a.updates() } }.getOrNull() ?: return@launch
        var advice = com.castrolabs.kbcloud.core.UpdateAdvice.of(u, appVersion)
        // Builds without the installer permission (Google Play) only tell; Play installs the update.
        if (!canSelfUpdate) advice = advice.copy(offer = null)
        update = if (!advice.hasNews || (!advice.mustUpdate && advice.newer?.version == updateDismissed)) null else advice
    }

    fun dismissUpdate() {
        updateDismissed = update?.newer?.version
        update = null
    }

    /** Downloads the APK from the server, checks it against the signed release and opens Android's installer. */
    fun installUpdate() {
        val a = api ?: return
        val art = update?.offer ?: return
        if (updateProgress != null) return
        updateProgress = 0
        viewModelScope.launch {
            try {
                val dir = java.io.File(app.cacheDir, "updates")
                val apk = io {
                    dir.listFiles()?.forEach { if (it.name != art.name) it.delete() }
                    com.castrolabs.kbcloud.core.UpdateFiles.download(a, art, dir) { n -> updateProgress = n }
                }
                val pm = app.packageManager
                if (!pm.canRequestPackageInstalls()) {
                    message = t("android.update.allowInstall")
                    app.startActivity(android.content.Intent(android.provider.Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
                        Uri.parse("package:" + app.packageName)).addFlags(android.content.Intent.FLAG_ACTIVITY_NEW_TASK))
                    return@launch
                }
                val uri = androidx.core.content.FileProvider.getUriForFile(app, app.packageName + ".updates", apk)
                app.startActivity(android.content.Intent(android.content.Intent.ACTION_VIEW)
                    .setDataAndType(uri, "application/vnd.android.package-archive")
                    .addFlags(android.content.Intent.FLAG_GRANT_READ_URI_PERMISSION or android.content.Intent.FLAG_ACTIVITY_NEW_TASK))
            } catch (e: com.castrolabs.kbcloud.core.UpdateIntegrityException) {
                message = t("update.corrupt")
            } catch (e: Exception) {
                message = errorText(e)
            } finally {
                updateProgress = null
            }
        }
    }

    // ---- files (continued) ----

    private suspend fun showFiles() {
        offline = false
        screen = Screen.Files
        val a = api ?: return
        online(a.route)
        if (update == null) checkUpdates()
        roots = io { a.roots() }
        usage = runCatching { io { a.usage() } }.getOrNull()
        root?.let { r -> roots?.firstOrNull { it.areaId == r.areaId && it.path == r.path }?.let { load(it, listing?.path ?: it.path) } }
    }

    private fun resetFiles() {
        roots = null
        root = null
        listing = null
    }

    fun retry() = op { retryNow() }

    private suspend fun retryNow() {
        val a = api ?: return
        if (io { a.selectBest() } == null) return goOffline().also { message = t("errors.service_unavailable") }
        online(a.route)
        if (a.currentUser == null) {
            if (!io { a.resume() }) { server?.let { screen = Screen.Login(it) }; return }
        }
        showFiles()
    }

    fun open(r: FileRoot) = op { load(r, r.path) }

    fun open(e: FileEntry) = op { root?.let { load(it, e.path) } }

    fun refresh() = op {
        val r = root
        if (r == null) roots = io { api!!.roots() } else load(r, listing?.path ?: r.path)
    }

    /** Goes to the parent folder, or back to the list of locations. */
    fun up(): Boolean {
        val r = root ?: return false
        val path = listing?.path ?: r.path
        if (path.length <= r.path.length) {
            root = null
            listing = null
            return true
        }
        val parent = path.substringBeforeLast('/', "")
        op { load(r, if (parent.length < r.path.length) r.path else parent) }
        return true
    }

    fun loadMore() = op {
        val r = root ?: return@op
        val cur = listing ?: return@op
        val next = io { api!!.list(r.areaId, cur.path, offset = cur.entries.size) }
        listing = next.copy(entries = cur.entries + next.entries, offset = 0)
    }

    private suspend fun load(r: FileRoot, path: String) {
        val l = io { api!!.list(r.areaId, path) }
        root = r
        listing = l
    }

    fun mkdir(name: String) = op {
        val r = root ?: return@op
        val l = listing ?: return@op
        io { api!!.mkdir(r.areaId, l.path, name.trim()) }
        message = t("web.files.created")
        load(r, l.path)
    }

    fun trash(e: FileEntry) = op {
        val r = root ?: return@op
        io { api!!.trash(r.areaId, e.path) }
        message = t("web.files.trashed")
        load(r, listing?.path ?: r.path)
    }

    fun rename(e: FileEntry, newName: String) = op {
        val r = root ?: return@op
        io { api!!.rename(r.areaId, e.path, newName.trim()) }
        message = t("web.files.renamed")
        load(r, listing?.path ?: r.path)
    }

    // ---- trash ----

    fun showTrash() = op {
        val r = root ?: return@op
        trashItems = null
        screen = Screen.Trash
        trashItems = io { api!!.listTrash(r.areaId) }
    }

    /** Restores to the original place; [keepBoth] renames when the name was taken meanwhile. */
    fun restore(item: com.castrolabs.kbcloud.core.TrashItem, keepBoth: Boolean = false) = op {
        val r = root ?: return@op
        try {
            io { api!!.restore(item.id, if (keepBoth) com.castrolabs.kbcloud.core.ConflictPolicy.Rename else null) }
        } catch (e: ApiException) {
            if (e.code != "file.exists" || keepBoth) throw e
            restoreConflict = item
            return@op
        }
        message = t("web.files.restored")
        trashItems = io { api!!.listTrash(r.areaId) }
    }

    // ---- sharing from other apps ----

    /** Called with what another app shared ("Share → KB-CLOUD"). The user then picks the folder. */
    fun receiveShared(uris: List<Uri>) {
        if (uris.isEmpty()) return
        shared = uris
        if (screen is Screen.Transfers || screen is Screen.Trash) screen = Screen.Files
    }

    fun cancelShare() { shared = emptyList() }

    /**
     * Uploads the shared files into the open folder. The other app's read grant
     * ends with the share, so each file is first copied into the app's private
     * outbox (deleted when its upload ends).
     */
    fun uploadShared() = op {
        val s = server ?: return@op
        val r = root ?: return@op
        val dir = listing?.path ?: return@op
        val uris = shared
        var unknown = 0
        var failed = 0
        message = t("android.share.preparing")
        for (u in uris) {
            try {
                val spec = io {
                    val src = ContentSource(app.contentResolver, u)
                    val persisted = runCatching {
                        app.contentResolver.takePersistableUriPermission(u, android.content.Intent.FLAG_GRANT_READ_URI_PERMISSION)
                    }.isSuccess
                    val uri = if (persisted) u else com.castrolabs.kbcloud.transfer.Outbox.copy(app, app.contentResolver, u, src.name, src.size)
                    TransferSpec(TransferSpec.UPLOAD, s.serverId, r.areaId, dir, src.name, uri = uri.toString(), size = src.size, modified = src.modified)
                }
                transfers.enqueue(spec)
            } catch (e: SizeUnknownException) {
                unknown++
            } catch (e: Exception) {
                failed++
            }
        }
        shared = emptyList()
        message = when {
            unknown > 0 -> t("android.transfers.sizeUnknown")
            failed > 0 -> t("android.share.someFailed", "n" to failed)
            else -> null
        }
        if (uris.size > unknown + failed) screen = Screen.Transfers
    }

    // ---- transfers ----

    fun download(e: FileEntry) {
        val s = server ?: return
        val r = root ?: return
        transfers.enqueue(TransferSpec(TransferSpec.DOWNLOAD, s.serverId, r.areaId, e.path, e.name, size = e.size, modified = e.modified))
        message = t("android.files.savedTo")
    }

    fun upload(uris: List<Uri>) = op {
        val s = server ?: return@op
        val r = root ?: return@op
        val dir = listing?.path ?: return@op
        var unknown = 0
        for (u in uris) {
            try {
                val src = io { ContentSource(app.contentResolver, u) }
                transfers.enqueue(TransferSpec(TransferSpec.UPLOAD, s.serverId, r.areaId, dir, src.name, uri = u.toString(), size = src.size))
            } catch (e: SizeUnknownException) {
                unknown++
            }
        }
        if (unknown > 0) message = t("android.transfers.sizeUnknown")
        if (uris.size > unknown) screen = Screen.Transfers
    }

    fun showTransfers() { screen = Screen.Transfers }

    // ---- gallery (ADR-0024) ----

    /** Photos and videos under the open folder, newest first; null while loading. */
    var media by mutableStateOf<List<com.castrolabs.kbcloud.core.MediaItem>?>(null)
        private set
    var mediaTotal by mutableStateOf(0)
        private set
    var mediaTruncated by mutableStateOf(false)
        private set
    /** Index in [media] of the photo shown full screen. */
    var viewing by mutableStateOf<Int?>(null)
    private var mediaFolder: Pair<String, String>? = null
    private val thumbs = object : android.util.LruCache<String, android.graphics.Bitmap>((Runtime.getRuntime().maxMemory() / 8).toInt()) {
        override fun sizeOf(key: String, value: android.graphics.Bitmap) = value.byteCount
    }
    private val thumbSlots = kotlinx.coroutines.sync.Semaphore(4)

    fun showGallery() = op {
        val r = root ?: return@op
        val dir = listing?.path ?: r.path
        message = null
        viewing = null
        screen = Screen.Gallery
        if (mediaFolder != r.areaId to dir) {
            media = null
            mediaFolder = r.areaId to dir
        }
        val page = io { api!!.media(r.areaId, dir) }
        media = page.items
        mediaTotal = page.total
        mediaTruncated = page.truncated
    }

    fun moreMedia() = op {
        val (area, dir) = mediaFolder ?: return@op
        val have = media ?: return@op
        val page = io { api!!.media(area, dir, offset = have.size) }
        media = have + page.items
        mediaTotal = page.total
    }

    /** The server's preview of [item], cached in memory; null when it has none (videos, HEIC, errors). */
    suspend fun thumbnail(item: com.castrolabs.kbcloud.core.MediaItem, size: Int): android.graphics.Bitmap? {
        val area = mediaFolder?.first ?: return null
        if (item.isVideo) return null
        val key = "$area|${item.path}|${item.modified}|$size"
        thumbs.get(key)?.let { return it }
        val a = api ?: return null
        return thumbSlots.withPermit {
            try {
                io { a.thumbnail(area, item.path, size).let { android.graphics.BitmapFactory.decodeByteArray(it, 0, it.size) } }
                    ?.also { thumbs.put(key, it) }
            } catch (e: ApiException) {
                null
            } catch (e: java.io.IOException) {
                null
            }
        }
    }

    /** Leaves the gallery for the folder that holds [item]. */
    fun openFolderOf(item: com.castrolabs.kbcloud.core.MediaItem) = op {
        val r = root ?: return@op
        viewing = null
        screen = Screen.Files
        load(r, item.path.substringBeforeLast('/', ""))
    }

    // ---- photo and video backup (ADR-0023) ----

    private val backupStore = BackupStore(app)
    var backup by mutableStateOf(backupStore.config)
        private set
    var backupStatus by mutableStateOf(backupStore.status)
        private set
    /** Items backed up so far, and still to go (null until counted). */
    var backupDone by mutableStateOf<Int?>(null)
        private set
    var backupPending by mutableStateOf<Int?>(null)
        private set
    /** The phone's albums; null without permission. */
    var albums by mutableStateOf<List<Album>?>(null)
        private set

    fun showBackup() {
        message = null
        screen = Screen.Backup
        refreshBackup()
    }

    fun refreshBackup() = viewModelScope.launch {
        backupStatus = backupStore.status
        val cfg = backup
        val counted = io {
            val src = MediaStoreSource(app)
            val found = runCatching { src.albums() }.getOrNull()?.takeIf { MediaStoreSource.fullAccess(app) || MediaStoreSource.partialAccess(app) }
            SqliteLedger(app).use { ledger ->
                val pending = if (found == null) null else runCatching { BackupPlan.pending(src.items(cfg.videos), cfg, ledger.keys()).size }.getOrNull()
                Triple(found, ledger.count(), pending)
            }
        }
        albums = counted.first
        backupDone = counted.second
        backupPending = counted.third
    }

    fun updateBackup(next: BackupConfig) {
        backupStore.update(next)
        backup = backupStore.config
        refreshBackup()
    }

    /** The folder open in the explorer becomes the destination (it must be writable). */
    fun backupHere(): Boolean {
        val s = server ?: return false
        val r = root ?: return false
        val l = listing?.takeIf { it.canWrite } ?: return false
        val label = r.areaName + (if (l.path.isNotEmpty()) " / " + l.path.replace("/", " / ") else "")
        // First time: the camera album, which is what most people mean by "my photos".
        val albums = backup.albums.ifEmpty {
            this.albums.orEmpty().filter { it.name.equals("Camera", true) || it.name.equals("Cámara", true) || it.name.equals("Câmera", true) }.map { it.id }.toSet()
        }
        updateBackup(backup.copy(serverId = s.serverId, areaId = r.areaId, basePath = l.path, baseLabel = label, albums = albums))
        return true
    }

    fun backupNow() {
        Backup.now(app)
        message = t("android.backup.queued")
    }

    /** Name of the server the backup goes to. */
    val backupServerName get() = servers.firstOrNull { it.serverId == backup.serverId }?.name

    // ---- plumbing ----

    private fun op(block: suspend () -> Unit) = viewModelScope.launch {
        busy = true
        try {
            block()
        } catch (e: ApiException) {
            message = errorText(e)
            if (e.code == "unauthorized") server?.let { screen = Screen.Login(it) }
            if (e.status == 0) reconnect() // the address in use stopped answering: try the others
        } catch (e: java.io.IOException) {
            message = errorText(e)
        } catch (e: SecurityException) {
            message = errorText(e)
        } finally {
            busy = false
        }
    }

    private suspend fun <T> io(block: () -> T): T = withContext(Dispatchers.IO) { block() }
}
