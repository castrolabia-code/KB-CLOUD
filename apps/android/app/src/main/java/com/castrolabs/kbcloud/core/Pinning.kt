package com.castrolabs.kbcloud.core

import android.annotation.SuppressLint
import java.security.SecureRandom
import java.security.cert.CertificateException
import java.security.cert.X509Certificate
import java.util.concurrent.TimeUnit
import javax.net.ssl.SSLContext
import javax.net.ssl.X509TrustManager
import okhttp3.OkHttpClient

/**
 * TLS trust by SPKI fingerprint (ADR-0004). The home server's certificate is
 * self-signed, so instead of the system CAs the connection accepts exactly one
 * public key: the one the user confirmed on first contact. Any other key fails
 * the handshake before a byte of the request is sent. Hostname checks are
 * replaced by the key check (the server is reached by LAN IP, Tailscale name…),
 * which is strictly stronger for this connection; nothing else in the app
 * trusts anything less than the system defaults.
 */
@SuppressLint("CustomX509TrustManager") // deliberate: stricter than the CAs, see above
class PinnedTrustManager(private val pin: String) : X509TrustManager {
    override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?) {
        val leaf = chain?.firstOrNull() ?: throw CertificateException("no certificate")
        if (!Fingerprint.matches(pin, Fingerprint.compute(leaf))) throw CertificateException("server key does not match the pinned fingerprint")
    }

    override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?) = throw CertificateException("not a server")

    override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()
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
        .hostnameVerifier { _, _ -> true } // see class comment: the key itself is verified
        .connectTimeout(10, TimeUnit.SECONDS)
        .readTimeout(readTimeoutSeconds, TimeUnit.SECONDS)
        .writeTimeout(readTimeoutSeconds, TimeUnit.SECONDS)
        .followRedirects(false)
        .build()
}
