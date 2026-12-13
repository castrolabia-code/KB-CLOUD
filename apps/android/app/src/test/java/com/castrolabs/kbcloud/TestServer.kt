package com.castrolabs.kbcloud

import java.io.File
import java.net.ServerSocket
import java.net.Socket
import java.nio.file.Files
import java.util.concurrent.TimeUnit

/**
 * A real kbcloud-server in a temp folder (KBCLOUD_SERVER_BIN), for the
 * integration and screen tests. [start] returns null when the variable is not set.
 */
class TestServer private constructor(val dir: File, val base: String, val cliFingerprint: String, private val proc: Process) {
    fun stop() {
        proc.destroy()
        proc.waitFor(10, TimeUnit.SECONDS)
        dir.deleteRecursively()
    }

    companion object {
        const val ADMIN = "castro"
        const val PASSWORD = "el perro come manzanas"

        private fun run(bin: String, vararg args: String, stdin: String? = null): String {
            val p = ProcessBuilder(bin, *args).redirectErrorStream(true).start()
            stdin?.let { p.outputStream.use { o -> o.write(it.toByteArray()) } } ?: p.outputStream.close()
            val out = p.inputStream.bufferedReader().readText()
            check(p.waitFor(60, TimeUnit.SECONDS) && p.exitValue() == 0) { "${args.joinToString(" ")}: $out" }
            return out
        }

        fun start(name: String = "IT"): TestServer? {
            val bin = System.getenv("KBCLOUD_SERVER_BIN").orEmpty()
            if (bin.isEmpty() || !File(bin).canExecute()) return null
            val dir = Files.createTempDirectory("kbcloud-android-it").toFile()
            val data = File(dir, "data").apply { mkdirs() } // areas may not live inside the data directory
            val port = ServerSocket(0).use { it.localPort }
            run(bin, "init", "--data-dir", data.path, "--name", name, "--port", "$port", "--listen", "127.0.0.1", "--admin-user", ADMIN, "--password-stdin", stdin = "$PASSWORD\n")
            val fp = run(bin, "identity", "show", "--data-dir", data.path).lines().first { it.startsWith("SPKI SHA-256:") }.substringAfter(":").trim()
            val proc = ProcessBuilder(bin, "run", "--data-dir", data.path).redirectErrorStream(true).redirectOutput(File(dir, "server.out")).start()
            val deadline = System.currentTimeMillis() + 15_000
            while (System.currentTimeMillis() < deadline) {
                try {
                    Socket("127.0.0.1", port).close()
                    return TestServer(dir, "https://127.0.0.1:$port/", fp, proc)
                } catch (_: Exception) {
                    Thread.sleep(200)
                }
            }
            proc.destroy()
            error("server did not start")
        }
    }
}
