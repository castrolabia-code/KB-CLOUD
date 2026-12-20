package com.castrolabs.kbcloud.core

import kotlinx.serialization.Serializable
import java.io.File
import java.security.MessageDigest

// New-version notifications (ADR-0038). The server verified the signed
// manifest; the app checks the package's size and SHA-256 again before
// handing it to Android's installer, and the user decides when.

@Serializable
data class UpdateArtifact(val kind: String, val name: String, val size: Long, val sha256: String, val available: Boolean)

@Serializable
data class LatestRelease(
    val version: String,
    val released: String,
    val notes: String = "",
    val minClientVersion: String? = null,
    val artifacts: List<UpdateArtifact> = emptyList(),
)

@Serializable
data class ClientUpdates(val serverVersion: String, val minClientVersion: String, val latest: LatestRelease? = null)

/** What to tell the user: [mustUpdate] = too old for the server; [offer] = newer APK verified on the server. */
data class UpdateAdvice(val mustUpdate: Boolean, val offer: UpdateArtifact?, val newer: LatestRelease?) {
    val hasNews get() = mustUpdate || offer != null || newer != null

    companion object {
        const val ANDROID_APK = "android-apk"

        fun of(u: ClientUpdates, current: String): UpdateAdvice {
            val must = Versions.compare(current, u.minClientVersion) < 0
            val l = u.latest
            if (l == null || Versions.compare(l.version, current) <= 0) return UpdateAdvice(must, null, null)
            val art = l.artifacts.firstOrNull { it.kind == ANDROID_APK }
            return when {
                art == null -> UpdateAdvice(must, null, null)
                art.available -> UpdateAdvice(must, art, l)
                else -> UpdateAdvice(must, null, l)
            }
        }
    }
}

/** Semantic versions, compared like the server does. */
object Versions {
    private val re = Regex("""^(\d{1,6})\.(\d{1,6})\.(\d{1,6})(?:-([0-9A-Za-z.-]{1,32}))?$""")

    fun compare(a: String, b: String): Int {
        val ma = re.matchEntire(a)
        val mb = re.matchEntire(b)
        if (ma == null || mb == null) return (ma != null).compareTo(mb != null)
        for (i in 1..3) {
            val c = ma.groupValues[i].toInt().compareTo(mb.groupValues[i].toInt())
            if (c != 0) return c.coerceIn(-1, 1)
        }
        val pa = ma.groupValues[4]
        val pb = mb.groupValues[4]
        if (pa == pb) return 0
        if (pa.isEmpty()) return 1
        if (pb.isEmpty()) return -1
        val fa = pa.split('.')
        val fb = pb.split('.')
        for (i in 0 until minOf(fa.size, fb.size)) {
            val na = fa[i].toIntOrNull()
            val nb = fb[i].toIntOrNull()
            val c = when {
                na != null && nb != null -> na.compareTo(nb)
                na != null -> -1
                nb != null -> 1
                else -> fa[i].compareTo(fb[i])
            }
            if (c != 0) return c.coerceIn(-1, 1)
        }
        return fa.size.compareTo(fb.size).coerceIn(-1, 1)
    }
}

/** The downloaded bytes do not match the signed release. */
class UpdateIntegrityException(message: String) : java.io.IOException(message)

object UpdateFiles {
    /**
     * Downloads [art] from the server into [dir] and returns the file, only if its size and SHA-256
     * match the signed release; otherwise nothing is left and [UpdateIntegrityException] is thrown.
     */
    fun download(api: KbApi, art: UpdateArtifact, dir: File, progress: (Long) -> Unit = {}): File {
        require(art.name.isNotEmpty() && File(art.name).name == art.name && !art.name.startsWith(".")) { "invalid package name" }
        dir.mkdirs()
        val part = File(dir, art.name + ".kbpart")
        val dest = File(dir, art.name)
        try {
            val sha = MessageDigest.getInstance("SHA-256")
            var done = 0L
            api.openUpdate(art.name).use { res ->
                val body = res.body ?: throw java.io.IOException("empty response")
                body.byteStream().use { input ->
                    part.outputStream().use { out ->
                        val buf = ByteArray(64 * 1024)
                        while (true) {
                            val n = input.read(buf)
                            if (n < 0) break
                            done += n
                            if (done > art.size) throw UpdateIntegrityException("larger than announced")
                            sha.update(buf, 0, n)
                            out.write(buf, 0, n)
                            progress(done)
                        }
                        out.fd.sync()
                    }
                }
            }
            val hex = sha.digest().joinToString("") { "%02x".format(it) }
            if (done != art.size || hex != art.sha256) throw UpdateIntegrityException("does not match the signed release")
            dest.delete()
            if (!part.renameTo(dest)) throw java.io.IOException("rename failed")
            return dest
        } catch (e: Exception) {
            part.delete()
            throw e
        }
    }
}
