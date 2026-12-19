package com.castrolabs.kbcloud

import com.castrolabs.kbcloud.backup.Album
import com.castrolabs.kbcloud.backup.BackupConfig
import com.castrolabs.kbcloud.backup.BackupPlan
import com.castrolabs.kbcloud.backup.BackupRunner
import com.castrolabs.kbcloud.backup.Ledger
import com.castrolabs.kbcloud.backup.MediaItem
import com.castrolabs.kbcloud.backup.MediaSource
import com.castrolabs.kbcloud.core.InMemoryTokenStore
import com.castrolabs.kbcloud.core.KbApi
import com.castrolabs.kbcloud.core.ServerEndpoint
import com.castrolabs.kbcloud.core.UploadSource
import java.io.ByteArrayInputStream
import java.io.File
import java.io.IOException
import java.io.InputStream
import java.time.Instant
import java.time.ZoneOffset
import kotlin.random.Random
import org.junit.AfterClass
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Assume.assumeTrue
import org.junit.BeforeClass
import org.junit.Test

class BackupTest {
    companion object {
        private var server: TestServer? = null

        @BeforeClass @JvmStatic
        fun start() { server = TestServer.start("BK") }

        @AfterClass @JvmStatic
        fun stop() { server?.stop() }

        private val march = Instant.parse("2026-03-14T15:09:26Z").toEpochMilli()
        private val july = Instant.parse("2025-07-01T08:00:00Z").toEpochMilli()
    }

    /** Photos in memory, as MediaStore would list them. */
    private class FakeMedia : MediaSource {
        val content = LinkedHashMap<MediaItem, ByteArray>()
        val gone = HashSet<Long>()
        fun add(id: Long, name: String, taken: Long, bytes: ByteArray, album: String = "cam", video: Boolean = false, modified: Long = taken) =
            MediaItem(id, video, name, bytes.size.toLong(), taken, modified, album).also { content[it] = bytes }

        override fun albums() = content.keys.groupBy { it.albumId }.map { (id, l) -> Album(id, id, l.size) }
        override fun items(videos: Boolean) = content.keys.filter { videos || !it.video }
        override fun open(item: MediaItem): UploadSource {
            if (item.id in gone) throw IOException("deleted meanwhile")
            val bytes = content.getValue(item)
            return object : UploadSource {
                override val name = item.name
                override val size = bytes.size.toLong()
                override val modified = Instant.ofEpochMilli(item.date).toString()
                override fun open(offset: Long): InputStream = ByteArrayInputStream(bytes, offset.toInt(), bytes.size - offset.toInt())
            }
        }
    }

    private class MemLedger : Ledger {
        val done = LinkedHashMap<String, String>()
        override fun keys() = done.keys.toSet()
        override fun mark(key: String, remotePath: String) { done[key] = remotePath }
        override fun count() = done.size
    }

    @Test
    fun planFiltersAlbumsVideosAndDoneNewestFirst() {
        val a = MediaItem(1, false, "a.jpg", 10, march, march, "cam")
        val b = MediaItem(2, true, "b.mp4", 10, july, july, "cam")
        val c = MediaItem(3, false, "c.jpg", 10, july, july, "whatsapp")
        val d = MediaItem(4, false, "d.jpg", 10, 0, july + 1, "cam") // no date taken: the file's time
        val e = MediaItem(5, false, "empty.jpg", 0, march, march, "cam")
        val cfg = BackupConfig(serverId = "s", areaId = "a", albums = setOf("cam"))
        assertEquals(listOf(a, d, b), BackupPlan.pending(listOf(a, b, c, d, e), cfg, emptySet()))
        assertEquals(listOf(a, d), BackupPlan.pending(listOf(a, b, c, d), cfg.copy(videos = false), emptySet()))
        assertEquals(listOf(d, b), BackupPlan.pending(listOf(a, b, c, d), cfg, setOf(a.key)))
        // An edited photo (new size or time) is a new version and goes again.
        assertTrue(a.copy(size = 11).key != a.key && a.copy(modified = march + 1000).key != a.key)
        assertEquals("Fotos/Ana/2026/03", BackupPlan.folder("/Fotos/Ana/", a, ZoneOffset.UTC))
        assertEquals("2025/07", BackupPlan.folder("", d, ZoneOffset.UTC))
    }

    @Test
    fun backsUpOnceKeepsDifferentFilesAndNeverTouchesThePhone() {
        val srv = server
        assumeTrue("KBCLOUD_SERVER_BIN not set", srv != null)
        val probe = KbApi.probe(srv!!.base)
        val api = KbApi(ServerEndpoint(probe.baseUrl, probe.observedSpkiSha256, probe.info.serverId), InMemoryTokenStore())
        api.login(TestServer.ADMIN, TestServer.PASSWORD, "backup test")
        val areaDir = File(srv.dir, "fotos").apply { mkdirs() }
        api.adminCreateArea("Fotos", areaDir.path)
        val root = api.roots().first()
        api.mkdir(root.areaId, root.path, "Telefono")
        val cfg = BackupConfig(enabled = true, serverId = probe.info.serverId, areaId = root.areaId, basePath = "Telefono", albums = setOf("cam"))

        val phone = FakeMedia()
        val p1 = phone.add(1, "IMG_0001.jpg", march, Random(1).nextBytes(300_000))
        val p2 = phone.add(2, "VID_0002.mp4", july, Random(2).nextBytes(2_000_000), video = true)
        phone.add(3, "chat.jpg", march, Random(3).nextBytes(1000), album = "whatsapp") // album not chosen
        val ledger = MemLedger()
        val before = phone.content.mapValues { it.value.copyOf() }

        val r1 = BackupRunner(api, cfg, phone, ledger, ZoneOffset.UTC).run()
        assertEquals(2, r1.uploaded)
        assertArrayEquals(phone.content.getValue(p1), File(areaDir, "Telefono/2026/03/IMG_0001.jpg").readBytes())
        assertArrayEquals(phone.content.getValue(p2), File(areaDir, "Telefono/2025/07/VID_0002.mp4").readBytes())
        // The server keeps the time the photo was taken.
        assertEquals(march / 1000, File(areaDir, "Telefono/2026/03/IMG_0001.jpg").lastModified() / 1000)
        assertTrue(!File(areaDir, "Telefono/2026/03/chat.jpg").exists())

        // Second pass: nothing to do.
        val r2 = BackupRunner(api, cfg, phone, ledger, ZoneOffset.UTC).run()
        assertEquals(0, r2.uploaded + r2.alreadyThere)

        // App reinstalled (empty record): what is on the server is recognized, not sent again.
        val fresh = MemLedger()
        val r3 = BackupRunner(api, cfg, phone, fresh, ZoneOffset.UTC).run()
        assertEquals(0, r3.uploaded)
        assertEquals(2, r3.alreadyThere)

        // Another photo with the same name and month but other content: both are kept.
        val other = phone.add(4, "IMG_0001.jpg", march + 60_000, Random(4).nextBytes(250_000))
        // And one deleted from the phone before it could be read: skipped, retried later, nothing breaks.
        phone.add(5, "IMG_0005.jpg", march, Random(5).nextBytes(10))
        phone.gone += 5
        val r4 = BackupRunner(api, cfg, phone, ledger, ZoneOffset.UTC).run()
        assertEquals(1, r4.uploaded)
        assertEquals(1, r4.unreadable)
        assertArrayEquals(phone.content.getValue(p1), File(areaDir, "Telefono/2026/03/IMG_0001.jpg").readBytes())
        assertArrayEquals(phone.content.getValue(other), File(areaDir, "Telefono/2026/03/IMG_0001 (2).jpg").readBytes())
        assertTrue(ledger.done.values.contains("Telefono/2026/03/IMG_0001 (2).jpg"))

        // Stopped halfway: the rest is reported and done next time.
        phone.gone.clear()
        phone.add(6, "IMG_0006.jpg", july, Random(6).nextBytes(10))
        val n0 = ledger.done.size
        val r5 = BackupRunner(api, cfg, phone, ledger, ZoneOffset.UTC).run(stopped = { ledger.done.size > n0 })
        assertEquals(1, r5.uploaded)
        assertEquals(1, r5.remaining)
        assertEquals(1, BackupRunner(api, cfg, phone, ledger, ZoneOffset.UTC).run().uploaded)

        // The phone's photos were only read.
        phone.content.forEach { (k, v) -> before[k]?.let { assertArrayEquals(it, v) } }
        api.logout()
    }
}
