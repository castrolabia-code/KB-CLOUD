package com.castrolabs.kbcloud.data

import android.content.Context
import com.castrolabs.kbcloud.core.ServerEndpoint
import kotlinx.serialization.Serializable
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.json.Json

/** A server the user confirmed. Holds no secret: address, pinned key and name. */
@Serializable
data class SavedServer(
    val serverId: String,
    val name: String,
    val baseUrl: String,
    val spkiSha256: String,
    /** Other addresses of the same server (home Wi-Fi, Tailscale…); tried when [baseUrl] does not answer. */
    val altUrls: List<String> = emptyList(),
) {
    val endpoint get() = ServerEndpoint(baseUrl, spkiSha256, serverId, altUrls)

    /** All known addresses, [preferred] first. */
    fun withPreferred(preferred: String): SavedServer =
        copy(baseUrl = preferred, altUrls = (listOf(baseUrl) + altUrls).filter { it != preferred }.distinct().take(MAX_ADDRESSES - 1))

    companion object {
        const val MAX_ADDRESSES = 4
    }
}

/** The servers known to this phone, in private preferences. */
class ServerStore(context: Context) {
    private val prefs = context.getSharedPreferences("servers", Context.MODE_PRIVATE)
    private val codec = Json { ignoreUnknownKeys = true }
    private val ser = ListSerializer(SavedServer.serializer())

    @Synchronized
    fun all(): List<SavedServer> =
        prefs.getString("list", null)?.let { runCatching { codec.decodeFromString(ser, it) }.getOrNull() } ?: emptyList()

    fun find(serverId: String) = all().firstOrNull { it.serverId == serverId }

    @Synchronized
    fun upsert(s: SavedServer) {
        val list = all().filterNot { it.serverId == s.serverId } + s
        prefs.edit().putString("list", codec.encodeToString(ser, list)).putString("last", s.serverId).apply()
    }

    /** Remembers which address answered, without touching the "last used" server. */
    @Synchronized
    fun preferAddress(serverId: String, baseUrl: String) {
        val list = all().map { if (it.serverId == serverId && it.baseUrl != baseUrl) it.withPreferred(baseUrl) else it }
        prefs.edit().putString("list", codec.encodeToString(ser, list)).apply()
    }

    @Synchronized
    fun remove(serverId: String) {
        val list = all().filterNot { it.serverId == serverId }
        prefs.edit().putString("list", codec.encodeToString(ser, list)).apply {
            if (prefs.getString("last", null) == serverId) remove("last")
        }.apply()
    }

    var last: String?
        get() = prefs.getString("last", null)
        set(v) = prefs.edit().putString("last", v).apply()
}
