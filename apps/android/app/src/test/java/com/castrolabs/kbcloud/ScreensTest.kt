package com.castrolabs.kbcloud

import android.content.Intent
import android.graphics.Bitmap
import android.net.Uri
import androidx.compose.ui.test.performSemanticsAction
import androidx.compose.ui.test.performScrollTo
import androidx.work.WorkManager
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertTrue
import org.robolectric.Robolectric
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isNotEnabled
import androidx.compose.ui.test.isRoot
import androidx.compose.ui.test.junit4.createEmptyComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.performScrollToIndex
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
// Default Robolectric screen size: with an explicit w…dp-h…dp qualifier, a dialog holding a text field
// never settles under Robolectric (a simulator artefact, reproduced with a bare AlertDialog + TextField).
@Config(sdk = [36], qualifiers = "es-rAR-xxhdpi")
class ScreensTest {
    private companion object {
        val SHARED = ByteArray(300_000) { (it * 7 % 256).toByte() }
    }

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
            compose.onAllNodes(hasText(t("auth.signIn")) and hasClickAction()).onLast().apply { runCatching { performScrollTo() } }.performClick()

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
            compose.onAllNodesWithText("←").onFirst().performClick()

            // Rename and trash from the long-press menu, then restore from the trash.
            compose.onNode(hasScrollToIndexAction()).performScrollToIndex(5) // header, up, gallery, folder, informe, notas: below the fold on a small screen
            click("notas.txt") // a tap opens the file menu (long-press does too, for folders)
            click(t("web.files.rename"))
            compose.onAllNodes(hasSetTextAction()).onLast().performTextReplacement("notas 2026.txt")
            click(t("common.ok"))
            waitText("notas 2026.txt")
            longClick("notas 2026.txt")
            click(t("web.files.toTrash"))
            compose.onAllNodes(hasText(t("web.files.toTrash")) and hasClickAction()).onLast().performClick()
            waitText(t("web.files.trashed"))
            click(t("web.files.trash"))
            waitText("notas 2026.txt")
            snap("android-trash")
            click(t("web.files.restore"))
            waitText(t("web.files.restored"))
            compose.onAllNodesWithText("←").onFirst().performClick()

            // Gallery: photos of the folder and its subfolders by month, with server thumbnails and a viewer.
            click(t("web.gallery.open"))
            waitText("Diciembre 2026")
            compose.waitUntil(20_000) { compose.onAllNodes(hasContentDescription("playa-1.jpg")).fetchSemanticsNodes().isNotEmpty() }
            snap("android-gallery")
            compose.onAllNodes(hasContentDescription("playa-1.jpg")).onFirst().performClick()
            waitText(t("web.gallery.openFolder"))
            compose.waitUntil(20_000) { compose.onAllNodes(hasContentDescription("playa-1.jpg")).fetchSemanticsNodes().isNotEmpty() }
            snap("android-viewer")
            click(t("web.gallery.next") + " ›")
            waitText("playa-2.jpg")
            click("✕")
            compose.onAllNodesWithText("←").onFirst().performClick()

            // Photo backup: the open folder becomes the destination; without media permission it asks for it.
            click("Casa ▾")
            click(t("android.backup.title"))
            waitText(t("android.backup.needsPermission"))
            click(t("android.backup.useCurrent"))
            waitText("Casa · Fotos")
            snap("android-backup")
            compose.onAllNodesWithText("←").onFirst().performClick()

            // "Share → KB-CLOUD" from another app: pick the folder, upload, and the file reaches the server.
            it.onActivity { a -> a.handleShare(shareIntent()) }
            waitText(t("android.share.here"))
            snap("android-share")
            click(t("android.share.here"))
            waitText("↑ playa.jpg")
            val wm = WorkManager.getInstance(ApplicationProvider.getApplicationContext())
            val driver = WorkManagerTestInitHelper.getTestDriver(ApplicationProvider.getApplicationContext())!!
            // The synchronous test executor runs the worker on the calling thread: keep the main thread free for it.
            val pending = wm.getWorkInfosByTag("transfer").get().filter { w -> !w.state.isFinished }
            Thread { pending.forEach { w -> driver.setAllConstraintsMet(w.id) } }.start()
            compose.waitUntil(30_000) { File(s.dir, "area/playa.jpg").let { f -> f.exists() && f.length() == SHARED.size.toLong() } }
            assertArrayEquals(SHARED, File(s.dir, "area/playa.jpg").readBytes())
            assertTrue(File(s.dir, "area/notas 2026.txt").exists()) // restored
        }
    }

    private fun shareIntent(): Intent {
        val ctx = ApplicationProvider.getApplicationContext<android.content.Context>()
        val f = File(ctx.cacheDir, "playa.jpg").apply { writeBytes(SHARED) }
        SharedFileProvider.file = f
        Robolectric.setupContentProvider(SharedFileProvider::class.java, SharedFileProvider.AUTHORITY)
        return Intent(Intent.ACTION_SEND_MULTIPLE).setType("image/jpeg")
            .putParcelableArrayListExtra(Intent.EXTRA_STREAM, arrayListOf(Uri.parse("content://${SharedFileProvider.AUTHORITY}/playa.jpg")))
    }

    private fun longClick(text: String) {
        waitText(text)
        // The long-press action itself (a simulated touch leaves the press ripple running under Robolectric).
        compose.onAllNodes(hasText(text) and hasClickAction(), useUnmergedTree = false).onFirst()
            .performSemanticsAction(androidx.compose.ui.semantics.SemanticsActions.OnLongClick)
        compose.waitForIdle()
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
        // Photos in a subfolder, taken in two months: the gallery finds them from the top folder.
        for ((i, month) in listOf("2026-12-06", "2026-12-02", "2026-11-14").withIndex()) {
            val bytes = testJpeg(intArrayOf(0x3d7f8a, 0xc9a74a, 0x8a5a9e)[i])
            api.upload(object : UploadSource {
                override val name = "playa-${i + 1}.jpg"
                override val size = bytes.size.toLong()
                override val modified = "${month}T12:00:00Z"
                override fun open(offset: Long) = ByteArrayInputStream(bytes, offset.toInt(), bytes.size - offset.toInt())
            }, root.areaId, root.path.let { if (it.isEmpty()) "Vacaciones 2026" else "$it/Vacaciones 2026" })
        }
        api.logout()
    }

    private fun waitText(text: String) =
        compose.waitUntil(20_000) { compose.onAllNodesWithText(text, substring = true).fetchSemanticsNodes().isNotEmpty() }

    private fun click(text: String) {
        waitText(text)
        // Buttons are disabled while the app is busy: wait for an enabled one (clickable rows have no enabled state).
        compose.waitUntil(20_000) {
            compose.onAllNodes(hasText(text) and isNotEnabled(), useUnmergedTree = false).fetchSemanticsNodes().isEmpty()
        }
        val node = compose.onAllNodesWithText(text).onFirst()
        runCatching { node.performScrollTo() } // small screen: bring it into view first
        node.performClick()
        compose.waitForIdle()
    }

    private fun snap(name: String) {
        compose.waitForIdle()
        val dir = File(System.getenv("KBCLOUD_SNAPSHOT_DIR").orEmpty().ifEmpty { return }).apply { mkdirs() }
        val node: SemanticsNodeInteraction = compose.onAllNodes(isRoot()).onFirst()
        File(dir, "$name.png").outputStream().use { node.captureToImage().asAndroidBitmap().compress(Bitmap.CompressFormat.PNG, 100, it) }
    }
}

/** A small landscape-shaped JPEG of one colour with a lighter disc, made with the JDK's encoder. */
internal fun testJpeg(rgb: Int): ByteArray {
    val img = java.awt.image.BufferedImage(640, 420, java.awt.image.BufferedImage.TYPE_INT_RGB)
    val g = img.createGraphics()
    g.color = java.awt.Color(rgb)
    g.fillRect(0, 0, 640, 420)
    g.color = java.awt.Color(rgb).brighter()
    g.fillOval(120, 60, 300, 300)
    g.dispose()
    return java.io.ByteArrayOutputStream().also { javax.imageio.ImageIO.write(img, "jpg", it) }.toByteArray()
}
