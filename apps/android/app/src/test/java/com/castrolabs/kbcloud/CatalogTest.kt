package com.castrolabs.kbcloud

import com.castrolabs.kbcloud.core.Catalog
import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class CatalogTest {
    private val dir = File("../../../packages/i18n/locales")
    private fun read(l: String) = File(dir, "$l.json").readText()

    @Test
    fun loadsEveryLanguageWithSpanishFallback() {
        for (l in Catalog.languages) {
            val c = Catalog.load(l, ::read)
            assertEquals(l, c.language)
            assertTrue(c.contains("android.connect.title"))
            assertTrue(c.error("unauthorized") != "errors.unauthorized")
        }
        val es = Catalog.load("es", ::read)
        assertEquals("missing.key", es["missing.key"])
        assertEquals("es", Catalog.load("de", ::read).language)
        assertTrue(es.t("client.tray.uploaded", "name" to "a.jpg").endsWith("a.jpg"))
    }

    @Test
    fun picksLanguageFromLocaleTag() {
        assertEquals("es", Catalog.languageFor("es-AR"))
        assertEquals("pt", Catalog.languageFor("pt_BR"))
        assertEquals("en", Catalog.languageFor("en"))
        assertEquals("es", Catalog.languageFor("fr-FR"))
    }
}
