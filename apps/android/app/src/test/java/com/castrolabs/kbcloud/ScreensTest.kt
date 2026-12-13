package com.castrolabs.kbcloud

import android.graphics.Bitmap
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isRoot
import androidx.compose.ui.test.junit4.createEmptyComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onLast
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextReplacement
import androidx.test.core.app.ActivityScenario
import androidx.test.core.app.ApplicationProvider
import androidx.work.Configuration
import androidx.work.testing.SynchronousExecutor
import androidx.work.testing.WorkManagerTestInitHelper
import com.castrolabs.kbcloud.core.InMemoryTokenStore
import com.castrolabs.kbcloud.core.KbApi
import com.castrolabs.kbcloud.core.ServerEndpoint
import com.castrolabs.kbcloud.core.UploadSource
import java.io.ByteArrayInputStream
import java.io.File
import org.junit.After
import org.junit.Assume.assumeTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/**
 * Walks the real app against a real kbcloud-server: connect, compare the key,
 * sign in, browse, pick a file, queue a download. Saves a PNG of each screen
 * (KBCLOUD_SNAPSHOT_DIR) for review, like the Windows apps' self-test.
 */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36], qualifiers = "es-rAR-w411dp-h891dp-xxhdpi")
class ScreensTest {
    @get:Rule val compose = createEmptyComposeRule()

    private var server: TestServer? = null

    @After fun stop() { server?.stop() }

    @Test
    fun walkThrough() {
        val s = TestServer.start("Casa").also { server = it }
        assumeTrue("KBCLOUD_SERVER_BIN not set", s != null)
        s!!
        seed(s)
        WorkManagerTestInitHelper.initializeTestWorkManager(
            ApplicationProvider.getApplicationContext(),
            Configuration.Builder().setExecutor(SynchronousExecutor()).build(),
        )

        ActivityScenario.launch(MainActivity::class.java).use {
            waitText(t("android.connect.title"))
            compose.onAllNodes(hasSetTextAction()).onFirst().performTextReplacement(s.base.removeSuffix("/"))
            snap("android-connect")
            click(t("admin.connect.connect"))

            waitText(t("admin.connect.trust"))
            snap("android-trust")
            click(t("admin.connect.trust"))

            waitText(t("android.connect.remember"))
            val fields = compose.onAllNodes(hasSetTextAction())
            fields[0].performTextReplacement(TestServer.ADMIN)
            fields[1].performTextReplacement(TestServer.PASSWORD)
            click(t("android.connect.remember")) // memory-only session: Robolectric has no Android Keystore
            snap("android-login")
            compose.onAllNodes(hasText(t("auth.signIn")) and hasClickAction()).onLast().performClick()

            waitText("Fotos")
            snap("android-locations")
            click("Fotos")

            waitText("informe.pdf")
            snap("android-folder")
            click("informe.pdf")
            waitText(t("web.files.download"))
            // (no capture here: Robolectric does not render dialog windows into captures)
            click(t("web.files.download"))

            click(t("admin.files.transfers") + " (1)")
            waitText("↓ informe.pdf")
            snap("android-transfers")
        }
    }

    /** An area with a folder and two files, created through the API like a user would. */
    private fun seed(s: TestServer) {
        val probe = KbApi.probe(s.base)
        val api = KbApi(ServerEndpoint(probe.baseUrl, probe.observedSpkiSha256, probe.info.serverId), InMemoryTokenStore())
        api.login(TestServer.ADMIN, TestServer.PASSWORD, "seed")
        api.adminCreateArea("Fotos", File(s.dir, "area").apply { mkdirs() }.path)
        val root = api.roots().first()
        api.mkdir(root.areaId, root.path, "Vacaciones 2026")
        for ((name, size) in listOf("informe.pdf" to 1_350_000, "notas.txt" to 4_200)) {
            val bytes = ByteArray(size) { (it % 251).toByte() }
            api.upload(object : UploadSource {
                override val name = name
                override val size = bytes.size.toLong()
                override val modified = "2026-11-20T18:30:00Z"
                override fun open(offset: Long) = ByteArrayInputStream(bytes, offset.toInt(), bytes.size - offset.toInt())
            }, root.areaId, root.path)
        }
        api.logout()
    }

    private fun waitText(text: String) =
        compose.waitUntil(20_000) { compose.onAllNodesWithText(text, substring = true).fetchSemanticsNodes().isNotEmpty() }

    private fun click(text: String) {
        waitText(text)
        compose.onAllNodesWithText(text).onFirst().performClick()
        compose.waitForIdle()
    }

    private fun snap(name: String) {
        compose.waitForIdle()
        val dir = File(System.getenv("KBCLOUD_SNAPSHOT_DIR").orEmpty().ifEmpty { return }).apply { mkdirs() }
        val node: SemanticsNodeInteraction = compose.onAllNodes(isRoot()).onFirst()
        File(dir, "$name.png").outputStream().use { node.captureToImage().asAndroidBitmap().compress(Bitmap.CompressFormat.PNG, 100, it) }
    }
}
