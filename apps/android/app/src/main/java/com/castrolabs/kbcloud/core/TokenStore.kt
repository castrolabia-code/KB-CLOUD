package com.castrolabs.kbcloud.core

/** Where refresh tokens live: the Android Keystore in the app, memory in tests. Never logs or plain files. */
interface TokenStore {
    fun load(serverId: String): String?
    fun save(serverId: String, refreshToken: String)
    fun clear(serverId: String)
}

class InMemoryTokenStore : TokenStore {
    private val map = java.util.concurrent.ConcurrentHashMap<String, String>()
    override fun load(serverId: String) = map[serverId]
    override fun save(serverId: String, refreshToken: String) { map[serverId] = refreshToken }
    override fun clear(serverId: String) { map.remove(serverId) }
}
