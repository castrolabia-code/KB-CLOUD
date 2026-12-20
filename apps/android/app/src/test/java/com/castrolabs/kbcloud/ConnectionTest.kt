package com.castrolabs.kbcloud

import com.castrolabs.kbcloud.core.HostNames
import com.castrolabs.kbcloud.core.LinkMode
import com.castrolabs.kbcloud.core.PairingLink
import com.castrolabs.kbcloud.core.Proof
import com.castrolabs.kbcloud.core.Route
import com.castrolabs.kbcloud.core.Routes
import com.castrolabs.kbcloud.core.ServerProof
import java.security.KeyPairGenerator
import java.security.MessageDigest
import java.security.Signature
import java.security.spec.ECGenParameterSpec
import java.util.Base64
import okhttp3.HttpUrl.Companion.toHttpUrl
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ConnectionTest {
    @Test
    fun classifiesAddresses() {
        assertEquals(Route.LAN, Routes.classify("https://192.168.1.110:8443/"))
        assertEquals(Route.LAN, Routes.classify("https://kb-server:8443/"))
        assertEquals(Route.LAN, Routes.classify("https://kb-server.local:8443/"))
        assertEquals(Route.VPN, Routes.classify("https://100.101.102.103:8443/"))
        assertEquals(Route.PUBLIC, Routes.classify("https://100.63.0.1:8443/")) // just outside 100.64.0.0/10
        assertEquals(Route.PUBLIC, Routes.classify("https://100.128.0.1:8443/"))
        assertEquals(Route.PUBLIC, Routes.classify("https://181.45.10.20:8443/")) // the house's IP: direct connection
        assertEquals(Route.LAN, Routes.classify("https://10.0.0.5:8443/"))
        assertEquals(Route.LAN, Routes.classify("https://172.20.1.1:8443/"))
        assertEquals(Route.PUBLIC, Routes.classify("https://[2800:810::5]:8443/"))
        assertEquals(Route.VPN, Routes.classify("https://kb-server.tail1234.ts.net:8443/"))
        assertEquals(Route.VPN, Routes.classify("https://[fd7a:115c:a1e0::1]:8443/"))
        assertEquals(Route.LAN, Routes.classify("https://[fe80::1]:8443/"))
        assertEquals(Route.PUBLIC, Routes.classify("https://nube.example.com/"))
        assertEquals(LinkMode.LAN, Routes.mode(Route.LAN))
        assertEquals(LinkMode.WAN, Routes.mode(Route.VPN))
        assertEquals(LinkMode.WAN, Routes.mode(Route.PUBLIC))
        assertEquals(LinkMode.OFFLINE, Routes.mode(null))
    }

    @Test
    fun prefersHomeThenVpnThenDomain() {
        val urls = listOf("https://nube.example.com/", "https://100.70.0.1:8443/", "https://192.168.1.110:8443/", "https://kb.tail1.ts.net:8443/")
        assertEquals(
            listOf("https://192.168.1.110:8443/", "https://100.70.0.1:8443/", "https://kb.tail1.ts.net:8443/", "https://nube.example.com/"),
            Routes.ordered(urls) { it.toHttpUrl() },
        )
    }

    @Test
    fun parsesPairingLink() {
        val fp = "0123456789abcdef".repeat(4)
        val l = PairingLink.parse(
            "kbcloud://add?fp=$fp&id=srv-1&n=KB-SERVER+casa&u=https%3A%2F%2F192.168.1.110%3A8443%2F&u=https%3A%2F%2F100.70.0.1%3A8443%2F&v=1",
        )!!
        assertEquals("srv-1", l.serverId)
        assertEquals("KB-SERVER casa", l.name)
        assertEquals(fp, l.spkiSha256)
        assertEquals(listOf("https://192.168.1.110:8443/", "https://100.70.0.1:8443/"), l.urls)

        assertNull(PairingLink.parse("https://192.168.1.110:8443/"))
        assertNull(PairingLink.parse("kbcloud://add?v=1&id=x&fp=short&u=https://a/"))
        assertNull(PairingLink.parse("kbcloud://add?v=2&id=x&fp=$fp&u=https://a/"))
        assertNull(PairingLink.parse("kbcloud://add?v=1&id=x&fp=$fp")) // no address
        // Only https addresses are kept.
        assertNull(PairingLink.parse("kbcloud://add?v=1&id=x&fp=$fp&u=http%3A%2F%2Fa%2F"))
    }

    @Test
    fun verifiesProofSignedLikeTheServer() {
        val kp = KeyPairGenerator.getInstance("EC").apply { initialize(ECGenParameterSpec("secp256r1")) }.generateKeyPair()
        val spki = kp.public.encoded
        val pin = MessageDigest.getInstance("SHA-256").digest(spki).joinToString("") { "%02x".format(it) }
        val nonce = Proof.nonce()
        val sig = Signature.getInstance("SHA256withECDSA").run {
            initSign(kp.private)
            update("KBCLOUD-PROOF-1\nsrv-1\n$nonce".toByteArray())
            sign()
        }
        val p = ServerProof("srv-1", Base64.getEncoder().encodeToString(spki), Base64.getEncoder().encodeToString(sig))
        assertTrue(Proof.verify(p, pin, "srv-1", nonce))
        assertFalse(Proof.verify(p, pin, "srv-1", Proof.nonce()))
        assertFalse(Proof.verify(p.copy(serverId = "srv-2"), pin, "srv-2", nonce))
        assertFalse(Proof.verify(p, "ab".repeat(32), "srv-1", nonce))
        assertFalse(Proof.verify(p.copy(signature = "AAAA"), pin, "srv-1", nonce))
    }

    @Test
    fun matchesHostNamesStrictly() {
        assertTrue(HostNames.dnsMatch("nube.example.com", "nube.example.com"))
        assertTrue(HostNames.dnsMatch("nube.example.com", "*.example.com"))
        assertFalse(HostNames.dnsMatch("a.nube.example.com", "*.example.com"))
        assertFalse(HostNames.dnsMatch("example.com", "*.example.com"))
        assertFalse(HostNames.dnsMatch("example.com", "*.com"))
        assertFalse(HostNames.dnsMatch("evil.com", "nube.example.com"))
    }
}
