package com.castrolabs.kbcloud

import com.castrolabs.kbcloud.core.ClientUpdates
import com.castrolabs.kbcloud.core.LatestRelease
import com.castrolabs.kbcloud.core.UpdateAdvice
import com.castrolabs.kbcloud.core.UpdateArtifact
import com.castrolabs.kbcloud.core.Versions
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

/** Version rules and update advice (ADR-0038), the same as the server and the Windows app. */
class UpdatesTest {
    @Test
    fun versionsCompareLikeTheServer() {
        val cases = listOf(
            Triple("0.3.0", "0.3.0", 0), Triple("0.4.0", "0.3.9", 1), Triple("0.3.0-dev", "0.3.0", -1),
            Triple("0.3.10", "0.3.9", 1), Triple("0.3.0-rc.2", "0.3.0-rc.10", -1), Triple("0.3.0-alpha", "0.3.0-beta", -1),
            Triple("1.0.0-rc.1", "1.0.0-rc", 1), Triple("garbage", "0.0.1", -1), Triple("0.3.0-dev-preview", "0.3.0-dev", 1),
        )
        for ((a, b, want) in cases) {
            assertEquals("$a vs $b", want, Versions.compare(a, b))
            assertEquals("$b vs $a", -want, Versions.compare(b, a))
        }
    }

    @Test
    fun adviceOffersOnlyANewerVerifiedApk() {
        val apk = UpdateArtifact(UpdateAdvice.ANDROID_APK, "KB.apk", 10, "a".repeat(64), true)
        val win = UpdateArtifact("client-installer", "KB-Setup.exe", 10, "b".repeat(64), true)
        val latest = LatestRelease("0.4.0", "2026-12-20T00:00:00Z", "notas", "0.3.0", listOf(win, apk))
        val u = ClientUpdates("0.4.0", "0.3.0", latest)

        val a = UpdateAdvice.of(u, "0.3.0")
        assertSame(apk, a.offer)
        assertFalse(a.mustUpdate)
        assertFalse(UpdateAdvice.of(u, "0.4.0").hasNews)

        val notYet = UpdateAdvice.of(u.copy(latest = latest.copy(artifacts = listOf(win, apk.copy(available = false)))), "0.3.0")
        assertNull(notYet.offer)
        assertSame(latest.version, notYet.newer?.version)

        assertFalse(UpdateAdvice.of(u.copy(latest = latest.copy(artifacts = listOf(win))), "0.3.0").hasNews)
        assertTrue(UpdateAdvice.of(u.copy(latest = null), "0.2.9").mustUpdate)
    }
}
