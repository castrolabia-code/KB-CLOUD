package com.castrolabs.kbcloud

import com.castrolabs.kbcloud.core.ApiException
import com.castrolabs.kbcloud.core.ConflictPolicy
import com.castrolabs.kbcloud.core.Fingerprint
import com.castrolabs.kbcloud.core.InMemoryTokenStore
import com.castrolabs.kbcloud.core.KbApi
import com.castrolabs.kbcloud.core.ServerEndpoint
import com.castrolabs.kbcloud.core.UploadSource
import java.io.File
import java.io.FileInputStream
import java.io.InputStream
import java.net.ServerSocket
import java.net.Socket
import java.nio.file.Files
import java.security.MessageDigest
import java.util.concurrent.TimeUnit
import kotlin.random.Random
import org.junit.AfterClass
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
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
        private const val ADMIN = "castro"
        private const val PASSWORD = "el perro come manzanas"
        private var proc: Process? = null
        private lateinit var dir: File
        private var base = ""
        private var cliFingerprint = ""

        private fun run(bin: String, vararg args: String, stdin: String? = null): String {
            val p = ProcessBuilder(bin, *args).redirectErrorStream(true).start()
            stdin?.let { p.outputStream.use { o -> o.write(it.toByteArray()) } } ?: p.outputStream.close()
            val out = p.inputStream.bufferedReader().readText()
            check(p.waitFor(60, TimeUnit.SECONDS) && p.exitValue() == 0) { "${args.joinToString(" ")}: $out" }
            return out
        }

        @BeforeClass @JvmStatic
        fun start() {
            val bin = System.getenv("KBCLOUD_SERVER_BIN").orEmpty()
            if (bin.isEmpty() || !File(bin).canExecute()) return
            dir = Files.createTempDirectory("kbcloud-android-it").toFile()
            val data = File(dir, "data").apply { mkdirs() } // areas may not live inside the data directory
            val port = ServerSocket(0).use { it.localPort }
            run(bin, "init", "--data-dir", data.path, "--name", "IT", "--port", "$port", "--listen", "127.0.0.1", "--admin-user", ADMIN, "--password-stdin", stdin = "$PASSWORD\n")
            cliFingerprint = run(bin, "identity", "show", "--data-dir", data.path).lines().first { it.startsWith("SPKI SHA-256:") }.substringAfter(":").trim()
            proc = ProcessBuilder(bin, "run", "--data-dir", data.path).redirectErrorStream(true).redirectOutput(File(dir, "server.out")).start()
            base = "https://127.0.0.1:$port/"
            val deadline = System.currentTimeMillis() + 15_000
            while (System.currentTimeMillis() < deadline) {
                try { Socket("127.0.0.1", port).close(); return } catch (_: Exception) { Thread.sleep(200) }
            }
            error("server did not start")
        }

        @AfterClass @JvmStatic
        fun stop() {
            proc?.destroy()
            proc?.waitFor(10, TimeUnit.SECONDS)
            if (::dir.isInitialized) dir.deleteRecursively()
        }
    }

    private fun requireServer() = assumeTrue("KBCLOUD_SERVER_BIN not set", proc != null)

    private class FileSource(val f: File, override val name: String = f.name) : UploadSource {
        override val size get() = f.length()
        override val modified: String? = null
        override fun open(offset: Long): InputStream = FileInputStream(f).also { it.skip(offset) }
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

        // A revoked session cannot be resumed.
        api.logout()
        val again = KbApi(api.endpoint, store)
        assertTrue(!again.hasStoredSession)
    }

    private fun createArea(api: KbApi, path: File) = api.adminCreateArea("Fotos", path.path)

    private fun sha(b: ByteArray) = MessageDigest.getInstance("SHA-256").digest(b).joinToString("") { "%02x".format(it) }
}
