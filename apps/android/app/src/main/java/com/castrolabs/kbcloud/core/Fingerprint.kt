package com.castrolabs.kbcloud.core

import java.security.MessageDigest
import java.security.cert.X509Certificate

/**
 * SPKI SHA-256 fingerprints, computed exactly like the server
 * (identity.SPKIFingerprint) and the .NET client: lowercase hex of
 * SHA-256(SubjectPublicKeyInfo). `PublicKey.encoded` is that DER structure.
 */
object Fingerprint {
    fun compute(cert: X509Certificate): String =
        MessageDigest.getInstance("SHA-256").digest(cert.publicKey.encoded).joinToString("") { "%02x".format(it) }

    /** Groups a fingerprint for human comparison: AB12:CD34:… */
    fun format(hex: String): String = hex.uppercase().chunked(4).joinToString(":")

    /** Constant-time, case-insensitive comparison; only full 64-hex values match. */
    fun matches(expected: String, actual: String): Boolean {
        val a = expected.lowercase().toByteArray(Charsets.US_ASCII)
        val b = actual.lowercase().toByteArray(Charsets.US_ASCII)
        return a.size == 64 && MessageDigest.isEqual(a, b)
    }
}
