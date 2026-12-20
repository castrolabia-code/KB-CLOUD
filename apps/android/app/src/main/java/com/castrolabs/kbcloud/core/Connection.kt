package com.castrolabs.kbcloud.core

import java.security.KeyFactory
import java.security.MessageDigest
import java.security.SecureRandom
import java.security.Signature
import java.security.spec.X509EncodedKeySpec
import java.util.Base64
import kotlinx.serialization.Serializable
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull

/** How an address reaches the server. Order is preference: the home network first, then the VPN, then a public domain. */
enum class Route { LAN, VPN, PUBLIC }

/** What the user sees: at home, away from home (VPN or domain), or no server reachable. */
enum class LinkMode { LAN, WAN, OFFLINE }

object Routes {
    /**
     * Classifies an address by its host. Tailscale uses 100.64.0.0/10, fd7a:115c:a1e0::/48 and *.ts.net names;
     * private ranges, link-local and single-label or .local/.lan names are the home network; any other IP or name
     * is public (a direct connection through the router, or a tunnel). Nothing is resolved: classification never touches the network.
     */
    fun classify(url: HttpUrl): Route {
        // HttpUrl.host is canonical: lowercase, IPv6 without brackets and with zeros compressed.
        val host = url.host.lowercase().trimEnd('.')
        if (host.endsWith(".ts.net")) return Route.VPN
        if (':' in host) return when {
            host.startsWith("fd7a:115c:a1e0:") -> Route.VPN
            host.startsWith("fe80:") || host.startsWith("fc") || host.startsWith("fd") || host == "::1" -> Route.LAN
            else -> Route.PUBLIC
        }
        val v4 = host.split('.').takeIf { it.size == 4 }?.map { it.toIntOrNull() ?: -1 }?.takeIf { p -> p.all { it in 0..255 } }
        if (v4 != null) return when {
            v4[0] == 100 && v4[1] in 64..127 -> Route.VPN
            // Home ranges; any other IP is the house's Internet address (direct connection, ADR-0039).
            v4[0] == 10 || (v4[0] == 172 && v4[1] in 16..31) || (v4[0] == 192 && v4[1] == 168) || (v4[0] == 169 && v4[1] == 254) || v4[0] == 127 -> Route.LAN
            else -> Route.PUBLIC
        }
        if ('.' !in host || host.endsWith(".local") || host.endsWith(".lan") || host.endsWith(".home.arpa")) return Route.LAN
        return Route.PUBLIC
    }

    fun classify(url: String): Route = url.toHttpUrlOrNull()?.let(::classify) ?: Route.PUBLIC

    fun mode(route: Route?): LinkMode = when (route) {
        null -> LinkMode.OFFLINE
        Route.LAN -> LinkMode.LAN
        Route.VPN, Route.PUBLIC -> LinkMode.WAN
    }

    /** Addresses in preference order (stable within a route). */
    fun <T> ordered(items: List<T>, url: (T) -> HttpUrl): List<T> = items.sortedBy { classify(url(it)).ordinal }
}

/** GET /server/proof: the identity key's signature over a client nonce (ADR-0021). */
@Serializable
data class ServerProof(val serverId: String, val spki: String, val signature: String)

object Proof {
    private const val DOMAIN = "KBCLOUD-PROOF-1"
    private val rnd = SecureRandom()

    fun nonce(): String {
        val b = ByteArray(24)
        rnd.nextBytes(b)
        return Base64.getUrlEncoder().withoutPadding().encodeToString(b)
    }

    /**
     * True when [p] is a signature by the key whose SHA-256 SPKI is [pin], over this [nonce] and [serverId].
     * The same check as identity.VerifyProof on the server.
     */
    fun verify(p: ServerProof, pin: String, serverId: String, nonce: String): Boolean = try {
        val spki = Base64.getDecoder().decode(p.spki)
        val fp = MessageDigest.getInstance("SHA-256").digest(spki).joinToString("") { "%02x".format(it) }
        if (p.serverId != serverId || !Fingerprint.matches(pin, fp)) {
            false
        } else {
            val key = KeyFactory.getInstance("EC").generatePublic(X509EncodedKeySpec(spki))
            Signature.getInstance("SHA256withECDSA").run {
                initVerify(key)
                update("$DOMAIN\n$serverId\n$nonce".toByteArray(Charsets.UTF_8))
                verify(Base64.getDecoder().decode(p.signature))
            }
        }
    } catch (e: Exception) {
        false
    }
}

/**
 * kbcloud://add?v=1&id=…&n=…&fp=…&u=…&u=… — the link behind the pairing QR of the server panel.
 * It carries no secret: the server's id, name, key fingerprint and addresses.
 */
data class PairingLink(val serverId: String, val name: String, val spkiSha256: String, val urls: List<String>) {
    companion object {
        private const val MAX_URLS = 8

        fun parse(text: String): PairingLink? {
            val s = text.trim()
            if (!s.startsWith("kbcloud://add?", ignoreCase = true)) return null
            // Reuse the URL parser for the query: same encoding rules as the server's url.Values.
            val q = ("https://link.invalid/?" + s.substringAfter('?')).toHttpUrlOrNull() ?: return null
            if (q.queryParameter("v") != "1") return null
            val id = q.queryParameter("id")?.takeIf { it.isNotBlank() && it.length <= 128 } ?: return null
            val fp = q.queryParameter("fp")?.lowercase()?.takeIf { it.matches(Regex("[0-9a-f]{64}")) } ?: return null
            val name = q.queryParameter("n")?.take(128).orEmpty().ifBlank { id }
            val urls = q.queryParameterValues("u").filterNotNull()
                .mapNotNull { u -> runCatching { KbApi.normalize(u) }.getOrNull() }
                .distinct().take(MAX_URLS)
            if (urls.isEmpty()) return null
            return PairingLink(id, name, fp, urls)
        }
    }
}
