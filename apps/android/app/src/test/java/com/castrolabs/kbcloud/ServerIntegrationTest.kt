package com.castrolabs.kbcloud

import com.castrolabs.kbcloud.core.ApiException
import com.castrolabs.kbcloud.core.ConflictPolicy
import com.castrolabs.kbcloud.core.Fingerprint
import com.castrolabs.kbcloud.core.InMemoryTokenStore
import com.castrolabs.kbcloud.core.KbApi
import com.castrolabs.kbcloud.core.PinnedTrustManager
import com.castrolabs.kbcloud.core.Proof
import com.castrolabs.kbcloud.core.Route
import com.castrolabs.kbcloud.core.ServerEndpoint
import com.castrolabs.kbcloud.core.ServerProof
import com.castrolabs.kbcloud.core.UploadSource
import java.io.File
import java.io.FileInputStream
import java.io.InputStream
import java.security.MessageDigest
import kotlin.random.Random
import org.junit.AfterClass
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Assume.assumeTrue
import org.junit.BeforeClass
import org.junit.Test

/**
 * Runs the Android API client against a real kbcloud-server (KBCLOUD_SERVER_BIN),
 * like the .NET integration tests. Skipped when the variable is not set.
 */
class ServerIntegrationTest {
    companion object {
        private const val ADMIN = TestServer.ADMIN
        private const val PASSWORD = TestServer.PASSWORD
        private var server: TestServer? = null
        private val dir get() = server!!.dir
        private val base get() = server!!.base
        private val cliFingerprint get() = server!!.cliFingerprint

        @BeforeClass @JvmStatic
        fun start() { server = TestServer.start() }

        @AfterClass @JvmStatic
        fun stop() { server?.stop() }
    }

    private fun requireServer() = assumeTrue("KBCLOUD_SERVER_BIN not set", server != null)

    private class FileSource(val f: File, override val name: String = f.name) : UploadSource {
        override val size get() = f.length()
        override val modified: String? = null
        override fun open(offset: Long): InputStream = FileInputStream(f).also { it.skip(offset) }
    }

    @Test
    fun switchesToAnotherAddressOfTheSameServer() {
        requireServer()
        val probe = KbApi.probe(base)
        // A closed port stands in for the home Wi-Fi address when the phone is on mobile data.
        val unreachable = java.net.ServerSocket(0).use { "https://127.0.0.1:${it.localPort}/" }
        val api = KbApi(ServerEndpoint(unreachable, probe.observedSpkiSha256, probe.info.serverId, listOf(probe.baseUrl)), InMemoryTokenStore())
        var remembered: String? = null
        api.onBaseChanged = { remembered = it }
        assertTrue(api.login(ADMIN, PASSWORD, "failover").isAdmin)
        assertEquals(probe.baseUrl.trimEnd('/'), api.baseUrl.trimEnd('/'))
        assertEquals(api.baseUrl, remembered)
        api.logout()

        // The other address is held to the same pinned key: an impostor there gets nothing.
        val pinned = KbApi(ServerEndpoint(unreachable, "0".repeat(64), probe.info.serverId, listOf(probe.baseUrl)), InMemoryTokenStore())
        try { pinned.login(ADMIN, PASSWORD, "x"); fail("wrong pin accepted on the other address") } catch (e: ApiException) { assertEquals(0, e.status) }
    }

    @Test
    fun selectsAnAddressThatProvesTheServerIdentity() {
        requireServer()
        val probe = KbApi.probe(base)
        val unreachable = java.net.ServerSocket(0).use { "https://127.0.0.1:${it.localPort}/" }
        val api = KbApi(ServerEndpoint(unreachable, probe.observedSpkiSha256, probe.info.serverId, listOf(probe.baseUrl)), InMemoryTokenStore())
        assertEquals(probe.baseUrl, api.selectBest(timeoutSeconds = 3))
        assertEquals(probe.baseUrl, api.baseUrl)
        assertEquals(Route.LAN, api.route)

        // Another key at the only address: not this server, so nothing is selected (offline).
        val other = KbApi(ServerEndpoint(probe.baseUrl, "ab".repeat(32), probe.info.serverId), InMemoryTokenStore())
        assertNull(other.selectBest(timeoutSeconds = 3))
    }

    @Test
    fun serverProofVerifiesWithThePinnedKey() {
        requireServer()
        val probe = KbApi.probe(base)
        val client = com.castrolabs.kbcloud.core.httpClient(PinnedTrustManager(probe.observedSpkiSha256))
        val nonce = Proof.nonce()
        val body = client.newCall(okhttp3.Request.Builder().url(probe.baseUrl + "api/v1/server/proof?nonce=$nonce").build()).execute().use { it.body.string() }
        val proof = kotlinx.serialization.json.Json { ignoreUnknownKeys = true }.decodeFromString(ServerProof.serializer(), body)
        assertTrue(Proof.verify(proof, probe.observedSpkiSha256, probe.info.serverId, nonce))
        assertFalse(Proof.verify(proof, probe.observedSpkiSha256, probe.info.serverId, Proof.nonce())) // replayed for another nonce
        assertFalse(Proof.verify(proof, "ab".repeat(32), probe.info.serverId, nonce)) // another pinned key
        assertFalse(Proof.verify(proof, probe.observedSpkiSha256, "other-server", nonce))
    }

    @Test
    fun savedServerKeepsEveryAddress() {
        val s = com.castrolabs.kbcloud.data.SavedServer("id", "Casa", "https://192.168.1.110:8443/", "ab")
        val t = s.withPreferred("https://100.101.102.5:8443/")
        assertEquals("https://100.101.102.5:8443/", t.baseUrl)
        assertEquals(listOf("https://192.168.1.110:8443/"), t.altUrls)
        val back = t.withPreferred("https://192.168.1.110:8443/")
        assertEquals(listOf("https://100.101.102.5:8443/"), back.altUrls)
        assertEquals(back, back.withPreferred(back.baseUrl))
    }

    @Test
    fun probePinLoginUploadResumeDownload() {
        requireServer()
        // First contact reports the key the CLI shows; the wrong pin fails before credentials are sent.
        val probe = KbApi.probe(base.removeSuffix("/").removePrefix("https://"))
        assertEquals(cliFingerprint.replace(":", "").lowercase(), probe.observedSpkiSha256)
        val bad = KbApi(ServerEndpoint(base, "0".repeat(64), probe.info.serverId), InMemoryTokenStore())
        try { bad.login(ADMIN, PASSWORD, "test"); fail("wrong pin accepted") } catch (e: ApiException) { assertEquals(0, e.status) }

        val store = InMemoryTokenStore()
        val api = KbApi(ServerEndpoint(probe.baseUrl, probe.observedSpkiSha256, probe.info.serverId), store)
        try { api.login(ADMIN, "wrong", "test"); fail() } catch (e: ApiException) { assertEquals("auth.invalid_credentials", e.code) }
        val me = api.login(ADMIN, PASSWORD, "Android (test)")
        assertTrue(me.isAdmin)
        assertNotNull(store.load(probe.info.serverId))

        // A storage area to write to (admin API, created by the test in a temp folder).
        val areaDir = File(dir, "area").apply { mkdirs() }
        createArea(api, areaDir)
        val root = api.roots().first()
        assertTrue(root.canWrite)

        // 20 MiB upload: interrupted after the first chunk, then resumed from the confirmed offset.
        val data = Random(7).nextBytes(20 shl 20)
        val local = File(dir, "video.bin").apply { writeBytes(data) }
        var stopAt = -1L
        try {
            api.upload(FileSource(local), root.areaId, root.path, progress = { if (it.phase == "sending" && it.done >= (8L shl 20) && stopAt < 0) stopAt = it.done }, cancelled = { stopAt >= 0 })
            fail("expected cancellation")
        } catch (_: java.util.concurrent.CancellationException) {
        }
        val pending = api.listUploads().single()
        assertTrue(pending.received in 1 until data.size.toLong())
        var resumedFrom = -1L
        val result = api.upload(FileSource(local), root.areaId, root.path, progress = { if (it.phase == "sending" && resumedFrom < 0) resumedFrom = it.done })
        assertEquals(pending.received, resumedFrom)
        assertEquals(sha(data), result.sha256)
        assertArrayEquals(data, File(areaDir, "video.bin").readBytes())
        assertTrue(api.listUploads().isEmpty())

        // Same name again: "fail" keeps the session, "rename" publishes "video (2).bin".
        try { api.upload(FileSource(local), root.areaId, root.path); fail() } catch (e: ApiException) { assertEquals("file.exists", e.code) }
        val renamed = api.upload(FileSource(local), root.areaId, root.path, ConflictPolicy.Rename)
        assertEquals("video (2).bin", renamed.entry.name)

        // Download resumes from a partial with Range + If-Range.
        val entry = api.stat(root.areaId, "video.bin")
        val have = 5L shl 20
        api.openDownload(root.areaId, entry.path, have, entry.modified).use { res ->
            assertEquals(206, res.code)
            val rest = res.body.bytes()
            assertArrayEquals(data.copyOfRange(have.toInt(), data.size), rest)
        }

        // Gallery: photos under a folder, newest first, with server-made JPEG previews.
        File(areaDir, "2026/12").mkdirs()
        File(areaDir, "2026/12/playa.jpg").writeBytes(testJpeg(0x3d7f8a))
        File(areaDir, "2026/12/raro.heic").writeBytes(ByteArray(100))
        val media = api.media(root.areaId, root.path)
        assertEquals(listOf("playa.jpg", "raro.heic").sorted(), media.items.map { it.name }.sorted())
        assertTrue(media.items.all { it.kind == "image" && it.path.startsWith("2026/12/") })
        val thumb = api.thumbnail(root.areaId, "2026/12/playa.jpg", 256)
        assertTrue(thumb.size > 100 && thumb[0] == 0xFF.toByte() && thumb[1] == 0xD8.toByte())
        try { api.thumbnail(root.areaId, "2026/12/raro.heic", 256); fail() } catch (e: ApiException) { assertEquals("file.no_preview", e.code) }

        // A revoked session cannot be resumed.
        api.logout()
        val again = KbApi(api.endpoint, store)
        assertTrue(!again.hasStoredSession)
    }

    @Test
    fun updatesAreReadFromTheServer() {
        requireServer()
        val s = server!!
        val p = KbApi.probe(s.base.removeSuffix("/").removePrefix("https://"))
        val api = KbApi(ServerEndpoint(p.baseUrl, p.observedSpkiSha256, p.info.serverId), InMemoryTokenStore())
        api.login(ADMIN, PASSWORD, "android-it")
        val u = api.updates()
        assertTrue(u.minClientVersion.isNotEmpty())
        assertNull(u.latest) // no trusted manifest yet
        try {
            api.openUpdate("KB-CLOUD.apk").close()
            fail("a package that is not on the server must be refused")
        } catch (e: ApiException) {
            assertEquals("update.not_available", e.code)
        }
    }

    private fun createArea(api: KbApi, path: File) = api.adminCreateArea("Fotos", path.path)

    private fun sha(b: ByteArray) = MessageDigest.getInstance("SHA-256").digest(b).joinToString("") { "%02x".format(it) }
}
