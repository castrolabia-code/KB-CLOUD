package com.castrolabs.kbcloud.core

import android.annotation.SuppressLint
import java.security.SecureRandom
import java.security.cert.CertificateException
import java.security.cert.X509Certificate
import java.util.concurrent.TimeUnit
import java.security.KeyStore
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLSession
import javax.net.ssl.TrustManagerFactory
import javax.net.ssl.X509TrustManager
import okhttp3.OkHttpClient

/**
 * TLS trust for a confirmed server (ADR-0004, ADR-0021).
 *
 * The home server's certificate is self-signed, so the normal path accepts
 * exactly one public key: the one the user confirmed on first contact. Hostname
 * checks are replaced by that key check (the server is reached by LAN IP,
 * Tailscale name…), which is strictly stronger for this connection.
 *
 * A public domain in front of the server (e.g. a Cloudflare Tunnel) presents the
 * proxy's certificate instead. That one is accepted only if the phone's system
 * CAs trust it AND it is valid for the host name; KbApi then requires the
 * server's signed identity proof before any credential is sent there
 * (see KbApi.ensureVerified). Nothing here trusts less than the system defaults.
 */
@SuppressLint("CustomX509TrustManager") // deliberate: pinned key, or the system CAs plus a host name check
class PinnedTrustManager(private val pin: String) : X509TrustManager {
    private val system: X509TrustManager by lazy { systemTrustManager() }

    override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?) {
        val leaf = chain?.firstOrNull() ?: throw CertificateException("no certificate")
        if (Fingerprint.matches(pin, Fingerprint.compute(leaf))) return
        system.checkServerTrusted(chain, authType) // throws: neither the pinned key nor a publicly trusted certificate
    }

    override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?) = throw CertificateException("not a server")

    override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()

    /** The pinned key is valid for any address of the server; a publicly trusted certificate only for its names. */
    fun verifyHost(host: String, session: SSLSession): Boolean {
        val leaf = runCatching { session.peerCertificates.firstOrNull() as? X509Certificate }.getOrNull() ?: return false
        if (Fingerprint.matches(pin, Fingerprint.compute(leaf))) return true
        return HostNames.matches(host, leaf)
    }
}

internal fun systemTrustManager(): X509TrustManager {
    val f = TrustManagerFactory.getInstance(TrustManagerFactory.getDefaultAlgorithm())
    f.init(null as KeyStore?)
    return f.trustManagers.filterIsInstance<X509TrustManager>().first()
}

/** RFC 6125 host name check against the certificate's subjectAltName (DNS and IP); no CN fallback. */
internal object HostNames {
    private const val SAN_DNS = 2
    private const val SAN_IP = 7

    fun matches(host: String, cert: X509Certificate): Boolean {
        val h = host.lowercase().trimEnd('.').removePrefix("[").removeSuffix("]")
        val sans = runCatching { cert.subjectAlternativeNames }.getOrNull() ?: return false
        val isIp = ':' in h || h.matches(Regex("""\d{1,3}(\.\d{1,3}){3}"""))
        for (san in sans) {
            val type = san.getOrNull(0) as? Int ?: continue
            val value = (san.getOrNull(1) as? String)?.lowercase()?.trimEnd('.') ?: continue
            if (isIp && type == SAN_IP && value == h) return true
            if (!isIp && type == SAN_DNS && dnsMatch(h, value)) return true
        }
        return false
    }

    internal fun dnsMatch(host: String, pattern: String): Boolean {
        if (!pattern.startsWith("*.")) return host == pattern
        // A wildcard covers exactly one left-most label, and never a bare public suffix like *.com.
        val suffix = pattern.substring(1) // ".example.com"
        if (suffix.count { it == '.' } < 2 || !host.endsWith(suffix)) return false
        val label = host.removeSuffix(suffix)
        return label.isNotEmpty() && '.' !in label
    }
}

/** First contact only: records the key the server presents so the user can compare it. */
@SuppressLint("CustomX509TrustManager") // only /server/info is fetched with it (public, no credentials); the key is then checked
class RecordingTrustManager : X509TrustManager {
    @Volatile var observed: String? = null
        private set

    override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?) {
        observed = Fingerprint.compute(chain?.firstOrNull() ?: throw CertificateException("no certificate"))
    }

    override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?) = throw CertificateException("not a server")

    override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()
}

internal fun httpClient(tm: X509TrustManager, readTimeoutSeconds: Long = 120): OkHttpClient {
    val ctx = SSLContext.getInstance("TLS").apply { init(null, arrayOf(tm), SecureRandom()) }
    return OkHttpClient.Builder()
        .sslSocketFactory(ctx.socketFactory, tm)
        .hostnameVerifier { host, session ->
            when (tm) {
                is PinnedTrustManager -> tm.verifyHost(host, session)
                else -> true // RecordingTrustManager: first contact, the key itself is compared before trusting it
            }
        }
        .connectTimeout(10, TimeUnit.SECONDS)
        .readTimeout(readTimeoutSeconds, TimeUnit.SECONDS)
        .writeTimeout(readTimeoutSeconds, TimeUnit.SECONDS)
        .followRedirects(false)
        .build()
}
