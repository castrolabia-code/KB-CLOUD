package com.castrolabs.kbcloud.backup

import com.castrolabs.kbcloud.core.ApiException
import com.castrolabs.kbcloud.core.ConflictPolicy
import com.castrolabs.kbcloud.core.FileEntry
import com.castrolabs.kbcloud.core.KbApi
import com.castrolabs.kbcloud.core.UploadSource
import java.io.IOException
import java.time.Instant
import java.time.ZoneId
import java.util.concurrent.CancellationException
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.serialization.Serializable

/**
 * Photo and video backup settings (ADR-0023). One backup per phone, to one
 * server folder; nothing here is secret. Off until the user turns it on.
 */
@Serializable
data class BackupConfig(
    val enabled: Boolean = false,
    val serverId: String = "",
    val areaId: String = "",
    /** Area-relative folder ("" = the area's top), as the explorer lists it. */
    val basePath: String = "",
    /** What the user sees for that folder, e.g. "Fotos / Teléfono de Ana". */
    val baseLabel: String = "",
    /** Phone albums (MediaStore bucket ids) to back up. */
    val albums: Set<String> = emptySet(),
    val videos: Boolean = true,
    /** Mobile data allowed (otherwise only unmetered networks such as Wi-Fi). */
    val mobileData: Boolean = false,
    val chargingOnly: Boolean = false,
) {
    val hasDestination get() = serverId.isNotEmpty() && areaId.isNotEmpty()
    val ready get() = hasDestination && albums.isNotEmpty()
}

/** A phone album (MediaStore bucket) with how many photos and videos it holds. */
data class Album(val id: String, val name: String, val count: Int)

/** One photo or video on the phone. Times in epoch milliseconds. */
data class MediaItem(
    val id: Long,
    val video: Boolean,
    val name: String,
    val size: Long,
    /** When it was taken; 0 when the phone does not know. */
    val taken: Long,
    val modified: Long,
    val albumId: String,
) {
    /** Identifies this exact version: an edited photo (new size or time) is backed up again. */
    val key get() = "${if (video) "v" else "i"}:$id:$size:$modified"
    val date get() = if (taken > 0) taken else modified
}

/** The phone's photos and videos (MediaStore on a device, a fake in tests). */
interface MediaSource {
    fun albums(): List<Album>
    fun items(videos: Boolean): List<MediaItem>
    /** The original file, as an upload source. Throws IOException/SecurityException when it is gone. */
    fun open(item: MediaItem): UploadSource
}

/** What was already backed up, by [MediaItem.key]. */
interface Ledger {
    fun keys(): Set<String>
    fun mark(key: String, remotePath: String)
    fun count(): Int
}

object BackupPlan {
    /** What still has to go, newest first, so recent photos are safe soonest. */
    fun pending(items: List<MediaItem>, cfg: BackupConfig, done: Set<String>): List<MediaItem> =
        items.filter { it.albumId in cfg.albums && (cfg.videos || !it.video) && it.size > 0 && it.key !in done }
            .sortedByDescending { it.date }

    /** Server folder for an item: base/yyyy/MM by the date it was taken. */
    fun folder(base: String, item: MediaItem, zone: ZoneId): String {
        val d = Instant.ofEpochMilli(item.date).atZone(zone)
        val ym = "%04d/%02d".format(d.year, d.monthValue)
        return if (base.isEmpty()) ym else "${base.trim('/')}/$ym"
    }
}

data class BackupReport(
    val uploaded: Int,
    /** Found on the server already (same name and size): recorded, not sent again. */
    val alreadyThere: Int,
    /** Gone or unreadable on the phone meanwhile: tried again next time. */
    val unreadable: Int,
    val remaining: Int,
)

/**
 * One backup pass. Never deletes or changes anything on the phone. Each file is
 * checksummed and verified by the server before it is published (ADR-0016), and
 * recorded in the ledger only after that, so a pass cut short resumes where it was.
 * A file with the same name but other content on the server is kept: the new one
 * is stored under a new name.
 */
class BackupRunner(
    private val api: KbApi,
    private val cfg: BackupConfig,
    private val source: MediaSource,
    private val ledger: Ledger,
    private val zone: ZoneId = ZoneId.systemDefault(),
) {
    /** API failures that are not passing (quota full, folder gone, no permission) end the pass and are thrown. */
    fun run(progress: (done: Int, total: Int, name: String) -> Unit = { _, _, _ -> }, stopped: () -> Boolean = { false }): BackupReport {
        val todo = BackupPlan.pending(source.items(cfg.videos), cfg, ledger.keys())
        val made = HashSet<String>()
        var uploaded = 0
        var there = 0
        var unreadable = 0
        for ((i, item) in todo.withIndex()) {
            if (stopped()) return BackupReport(uploaded, there, unreadable, todo.size - i)
            progress(i, todo.size, item.name)
            val dir = BackupPlan.folder(cfg.basePath, item, zone)
            ensureDir(dir, made)
            val existing = stat("$dir/${item.name}")
            if (existing != null && !existing.isDir && existing.size == item.size) {
                ledger.mark(item.key, existing.path)
                there++
                continue
            }
            try {
                val src = source.open(item)
                val r = api.upload(src, cfg.areaId, dir, ConflictPolicy.Rename, cancelled = stopped)
                ledger.mark(item.key, r.entry.path)
                uploaded++
            } catch (e: CancellationException) {
                return BackupReport(uploaded, there, unreadable, todo.size - i)
            } catch (e: IOException) {
                unreadable++ // deleted or changed while being read: the next pass sees its new state
            } catch (e: SecurityException) {
                unreadable++ // access to this item was withdrawn
            }
        }
        progress(todo.size, todo.size, "")
        return BackupReport(uploaded, there, unreadable, 0)
    }

    private fun stat(path: String): FileEntry? = try {
        api.stat(cfg.areaId, path)
    } catch (e: ApiException) {
        if (e.code == "file.not_found") null else throw e
    }

    /** Creates base/yyyy/MM as needed (an existing folder is fine). */
    private fun ensureDir(dir: String, made: MutableSet<String>) {
        var parent = ""
        for (name in dir.split('/').filter { it.isNotEmpty() }) {
            val path = if (parent.isEmpty()) name else "$parent/$name"
            if (made.add(path)) {
                try {
                    api.mkdir(cfg.areaId, parent, name)
                } catch (e: ApiException) {
                    if (e.code != "file.exists") throw e
                }
            }
            parent = path
        }
    }

    companion object {
        /** One pass at a time, whatever started it (schedule, new photo, "Back up now"). */
        val running = AtomicBoolean(false)
    }
}
