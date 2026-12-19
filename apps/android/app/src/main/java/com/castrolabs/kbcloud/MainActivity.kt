package com.castrolabs.kbcloud

import android.content.Intent
import android.net.Uri
import android.os.Bundle
import androidx.core.content.IntentCompat
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.viewModels
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import com.castrolabs.kbcloud.ui.AppModel
import com.castrolabs.kbcloud.ui.BackupScreen
import com.castrolabs.kbcloud.ui.ConnectScreen
import com.castrolabs.kbcloud.ui.FilesScreen
import com.castrolabs.kbcloud.ui.KbTheme
import com.castrolabs.kbcloud.ui.LoginScreen
import com.castrolabs.kbcloud.ui.Screen
import com.castrolabs.kbcloud.ui.TransfersScreen
import com.castrolabs.kbcloud.ui.GalleryScreen
import com.castrolabs.kbcloud.ui.TrashScreen
import com.castrolabs.kbcloud.ui.TrustScreen

class MainActivity : ComponentActivity() {
    private val model: AppModel by viewModels()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        (application as KbApp).refreshCatalog() // the phone's language may have changed
        if (savedInstanceState == null) handleShare(intent)
        enableEdgeToEdge()
        setContent {
            KbTheme {
                Surface(Modifier.fillMaxSize().safeDrawingPadding(), color = MaterialTheme.colorScheme.background) {
                    val m = model
                    BackHandler(enabled = m.screen !is Screen.Start && m.screen !is Screen.Connect || m.screen is Screen.Connect && m.server != null) {
                        if (!m.back()) finish()
                    }
                    when (val s = m.screen) {
                        Screen.Start -> Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { CircularProgressIndicator() }
                        Screen.Connect -> ConnectScreen(m)
                        is Screen.Trust -> TrustScreen(m, s)
                        is Screen.Login -> LoginScreen(m, s)
                        Screen.Files -> FilesScreen(m)
                        Screen.Transfers -> TransfersScreen(m)
                        Screen.Backup -> BackupScreen(m)
                        Screen.Trash -> TrashScreen(m)
                        Screen.Gallery -> GalleryScreen(m)
                    }
                }
            }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        handleShare(intent)
    }

    /** "Share → KB-CLOUD" from the gallery or any app (one or several files), or a pairing link from the QR. */
    internal fun handleShare(intent: Intent?) {
        if (intent?.action == Intent.ACTION_VIEW && intent.data?.scheme == "kbcloud") {
            model.openLink(intent.data.toString())
            return
        }
        val uris: List<Uri> = when (intent?.action) {
            Intent.ACTION_SEND -> listOfNotNull(IntentCompat.getParcelableExtra(intent, Intent.EXTRA_STREAM, Uri::class.java))
            Intent.ACTION_SEND_MULTIPLE -> IntentCompat.getParcelableArrayListExtra(intent, Intent.EXTRA_STREAM, Uri::class.java).orEmpty()
            else -> return
        }
        model.receiveShared(uris)
    }
}
