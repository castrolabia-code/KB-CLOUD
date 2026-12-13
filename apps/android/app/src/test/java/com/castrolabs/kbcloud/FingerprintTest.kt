package com.castrolabs.kbcloud

import com.castrolabs.kbcloud.core.Fingerprint
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class FingerprintTest {
    @Test
    fun formatsAndComparesInConstantTime() {
        val hex = "ab".repeat(32)
        assertEquals("ABAB:ABAB", Fingerprint.format(hex).take(9))
        assertTrue(Fingerprint.matches(hex, hex.uppercase()))
        assertFalse(Fingerprint.matches(hex, "cd".repeat(32)))
        assertFalse(Fingerprint.matches("ab", "ab")) // only full fingerprints match
    }
}
