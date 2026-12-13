package com.castrolabs.kbcloud.core

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive

/**
 * The shared translation catalogs (packages/i18n/locales, bundled as assets).
 * Spanish is the source language and the fallback; a missing key returns the
 * key itself so gaps are visible. Same rules as the .NET and web catalogs.
 */
class Catalog private constructor(val language: String, private val strings: Map<String, String>, private val fallback: Map<String, String>) {
    operator fun get(key: String) = t(key)

    fun t(key: String, vararg vars: Pair<String, Any?>): String {
        var s = strings[key] ?: fallback[key] ?: key
        for ((name, value) in vars) s = s.replace("{$name}", value?.toString() ?: "")
        return s
    }

    /** Translates an API error code (errors.*). */
    fun error(code: String) = t("errors.$code")

    fun contains(key: String) = strings.containsKey(key)

    companion object {
        val languages = listOf("es", "en", "pt")

        /** es-AR → es, pt-BR → pt, anything else → es. */
        fun languageFor(tag: String): String = tag.substringBefore('-').substringBefore('_').lowercase().takeIf { it in languages } ?: "es"

        fun load(lang: String, read: (String) -> String): Catalog {
            val l = if (lang in languages) lang else "es"
            val es = flatten(read("es"))
            return Catalog(l, if (l == "es") es else flatten(read(l)), es)
        }

        private fun flatten(text: String): Map<String, String> {
            val out = HashMap<String, String>()
            fun walk(prefix: String, e: JsonElement) {
                when (e) {
                    is JsonObject -> e.forEach { (k, v) -> walk(if (prefix.isEmpty()) k else "$prefix.$k", v) }
                    is JsonPrimitive -> if (e.isString) out[prefix] = e.content
                    else -> {}
                }
            }
            walk("", Json.parseToJsonElement(text))
            return out
        }
    }
}
