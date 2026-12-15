package com.castrolabs.kbcloud

import android.app.Application
import android.os.Build
import android.provider.Settings
import com.castrolabs.kbcloud.core.Catalog
import com.castrolabs.kbcloud.core.KbApi
import com.castrolabs.kbcloud.data.KeystoreTokenStore
import com.castrolabs.kbcloud.data.SavedServer
import com.castrolabs.kbcloud.data.ServerStore
import com.castrolabs.kbcloud.transfer.Transfers
import java.util.Locale

/** Process-wide state: catalogs, saved servers, one API client per server, transfers. */
class KbApp : Application() {
    lateinit var servers: ServerStore
        private set
    lateinit var tokens: KeystoreTokenStore
        private set
    lateinit var transfers: Transfers
        private set

    private val apis = HashMap<String, KbApi>()

    override fun onCreate() {
        super.onCreate()
        servers = ServerStore(this)
        tokens = KeystoreTokenStore(this)
        transfers = Transfers(this)
        refreshCatalog()
        watchNetwork()
    }

    /** Listeners told when the phone's default network changes (Wi-Fi ↔ mobile data, or none). */
    val networkListeners = java.util.concurrent.CopyOnWriteArrayList<() -> Unit>()

    private fun watchNetwork() {
        val cm = getSystemService(android.net.ConnectivityManager::class.java) ?: return
        runCatching {
            cm.registerDefaultNetworkCallback(object : android.net.ConnectivityManager.NetworkCallback() {
                private var current: android.net.Network? = null
                override fun onAvailable(network: android.net.Network) {
                    if (network == current) return
                    current = network
                    changed()
                }
                override fun onLost(network: android.net.Network) {
                    if (network != current) return
                    current = null
                    changed()
                }
            })
        }
    }

    private fun changed() {
        synchronized(this) { apis.values.toList() }.forEach { it.networkChanged() }
        networkListeners.forEach { it() }
    }

    /** Loads the catalog for the phone's current language (called again when it changes). */
    fun refreshCatalog() {
        val lang = Catalog.languageFor(Locale.getDefault().toLanguageTag())
        if (L.catalogOrNull?.language == lang) return
        L.catalog = Catalog.load(lang) { name -> assets.open("$name.json").bufferedReader().use { it.readText() } }
    }

    /** The client for a saved server, shared by the screens and the transfer workers. */
    @Synchronized
    fun api(serverId: String): KbApi? {
        apis[serverId]?.let { return it }
        val s = servers.find(serverId) ?: return null
        return KbApi(s.endpoint, tokens).also { watch(serverId, it); apis[serverId] = it }
    }

    private fun watch(serverId: String, api: KbApi) {
        api.onBaseChanged = { url -> servers.preferAddress(serverId, url) }
    }

    /** Registers a client created for a server the user just confirmed. */
    @Synchronized
    fun adopt(server: SavedServer, api: KbApi) {
        servers.upsert(server)
        watch(server.serverId, api)
        apis[server.serverId] = api
    }

    @Synchronized
    fun forget(serverId: String) {
        apis.remove(serverId)
        tokens.clear(serverId)
        servers.remove(serverId)
    }

    val deviceName: String
        get() = runCatching { Settings.Global.getString(contentResolver, Settings.Global.DEVICE_NAME) }.getOrNull()
            ?.takeIf { it.isNotBlank() } ?: "${Build.MANUFACTURER} ${Build.MODEL}".trim()
}

/** Translation shortcut used by every screen (key, then "name" to value pairs). */
object L {
    @Volatile var catalogOrNull: Catalog? = null
        private set
    var catalog: Catalog
        get() = catalogOrNull!!
        set(v) { catalogOrNull = v }
}

fun t(key: String, vararg vars: Pair<String, Any?>) = L.catalog.t(key, *vars)

/** Message for any failure: API errors by code, local problems by a generic text. */
fun errorText(e: Throwable): String = when (e) {
    // Unreachable: add the underlying cause (timeout, refused, TLS…) so a connection problem can be diagnosed.
    is com.castrolabs.kbcloud.core.ApiException ->
        if (e.status == 0) L.catalog.error(e.code) + "\n" + t("android.connect.detail", "detail" to describe(e.cause ?: e)) else L.catalog.error(e.code)
    else -> t("android.transfers.localError")
}

private fun describe(e: Throwable): String {
    var c: Throwable = e
    while (c.cause != null && c.cause !== c) c = c.cause!! // the root cause is the informative one
    return c.javaClass.simpleName + (c.message?.let { ": " + it.take(160) } ?: "")
}
