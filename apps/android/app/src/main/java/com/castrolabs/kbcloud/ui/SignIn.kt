package com.castrolabs.kbcloud.ui

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Checkbox
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import com.castrolabs.kbcloud.core.Fingerprint
import com.castrolabs.kbcloud.t

@Composable
private fun Page(title: String, content: @Composable () -> Unit) {
    Column(
        Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(24.dp),
        verticalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        Spacer(Modifier.height(24.dp))
        Text("KB-CLOUD", style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.primary)
        Text(title, style = MaterialTheme.typography.headlineSmall)
        content()
    }
}

@Composable
fun ConnectScreen(m: AppModel) {
    var address by rememberSaveable { mutableStateOf("https://") }
    Page(t("android.connect.title")) {
        if (m.servers.isNotEmpty()) {
            Text(t("android.files.servers"), style = MaterialTheme.typography.titleSmall)
            m.servers.forEach { s ->
                Card(Modifier.fillMaxWidth().clickable(enabled = !m.busy) { m.switchTo(s) }) {
                    Column(Modifier.padding(14.dp)) {
                        Text(s.name, style = MaterialTheme.typography.titleMedium)
                        Text((listOf(s.baseUrl) + s.altUrls).joinToString(" · "), style = MaterialTheme.typography.bodySmall)
                    }
                }
            }
            Text(t("android.files.addServer"), style = MaterialTheme.typography.titleSmall)
        }
        OutlinedTextField(
            value = address,
            onValueChange = { address = it },
            label = { Text(t("admin.connect.address")) },
            singleLine = true,
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
            modifier = Modifier.fillMaxWidth(),
        )
        Text(t("android.connect.addressHint"), style = MaterialTheme.typography.bodySmall)
        Button(onClick = { m.connect(address) }, enabled = !m.busy && address.length > "https://".length, modifier = Modifier.fillMaxWidth()) {
            Text(if (m.busy) t("common.loading") else t("admin.connect.connect"))
        }
        Feedback(m)
    }
}

@Composable
fun TrustScreen(m: AppModel, s: Screen.Trust) {
    Page(t("android.trust.title")) {
        if (s.changed) {
            Card(colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.errorContainer)) {
                Text(t("admin.connect.keyChanged"), Modifier.padding(14.dp), color = MaterialTheme.colorScheme.onErrorContainer)
            }
        }
        Text(t("android.trust.server", "name" to s.probe.info.serverName, "version" to s.probe.info.version), style = MaterialTheme.typography.titleMedium)
        (listOf(s.probe.baseUrl) + s.alt).forEach { Text(it, style = MaterialTheme.typography.bodySmall) }
        if (s.probe.viaProxy) Text(t("android.trust.viaProxy"), style = MaterialTheme.typography.bodySmall)
        Text(t("android.trust.compare"))
        Card(Modifier.fillMaxWidth()) {
            Text(
                Fingerprint.format(s.probe.observedSpkiSha256).replace(":", ":\u200B"), // lines break between groups only
                Modifier.padding(14.dp),
                fontFamily = FontFamily.Monospace,
                style = MaterialTheme.typography.bodyLarge,
            )
        }
        Text(t("admin.connect.compareHint"), style = MaterialTheme.typography.bodySmall)
        Button(onClick = { m.trust(s.probe, s.alt) }, enabled = !m.busy, modifier = Modifier.fillMaxWidth()) { Text(t("admin.connect.trust")) }
        OutlinedButton(onClick = { m.back() }, modifier = Modifier.fillMaxWidth()) { Text(t("common.cancel")) }
        Feedback(m)
    }
}

@Composable
fun LoginScreen(m: AppModel, s: Screen.Login) {
    var user by rememberSaveable { mutableStateOf("") }
    var pass by rememberSaveable { mutableStateOf("") }
    var code by rememberSaveable { mutableStateOf("") }
    var recovery by rememberSaveable { mutableStateOf("") }
    var remember by rememberSaveable { mutableStateOf(true) }
    Page(t("auth.signIn")) {
        Text(s.server.name, style = MaterialTheme.typography.titleMedium)
        Text(s.server.baseUrl, style = MaterialTheme.typography.bodySmall)
        OutlinedTextField(user, { user = it }, label = { Text(t("auth.username")) }, singleLine = true, modifier = Modifier.fillMaxWidth())
        OutlinedTextField(
            pass, { pass = it },
            label = { Text(t("auth.password")) },
            singleLine = true,
            visualTransformation = PasswordVisualTransformation(),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
            modifier = Modifier.fillMaxWidth(),
        )
        if (s.needsCode) {
            OutlinedTextField(
                code, { code = it },
                label = { Text(t("auth.totpCode")) },
                singleLine = true,
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.NumberPassword),
                modifier = Modifier.fillMaxWidth(),
            )
            OutlinedTextField(recovery, { recovery = it }, label = { Text(t("auth.recoveryCode")) }, singleLine = true, modifier = Modifier.fillMaxWidth())
        }
        Row(Modifier.fillMaxWidth().clickable { remember = !remember }, verticalAlignment = Alignment.CenterVertically) {
            Checkbox(remember, { remember = it })
            Text(t("android.connect.remember"), style = MaterialTheme.typography.bodyMedium)
        }
        Button(
            onClick = { m.login(user, pass, code, recovery, remember) },
            enabled = !m.busy && user.isNotBlank() && pass.isNotEmpty(),
            modifier = Modifier.fillMaxWidth(),
        ) { Text(if (m.busy) t("common.loading") else t("auth.signIn")) }
        OutlinedButton(onClick = { m.back() }, modifier = Modifier.fillMaxWidth()) { Text(t("admin.connect.otherServer")) }
        Feedback(m)
    }
}

/** The current message, if any, as a dismissable card. */
@Composable
fun Feedback(m: AppModel) {
    val msg = m.message ?: return
    Card(Modifier.fillMaxWidth().clickable { m.message = null }) {
        Text(msg, Modifier.padding(14.dp))
    }
}
