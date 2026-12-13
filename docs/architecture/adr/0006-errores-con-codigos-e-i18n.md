# ADR-0006 — Códigos de error estables e i18n centralizada

**Estado:** aceptado · **Fecha:** 2026-12-13

La API devuelve `{"error":{"code","message","requestId"}}`. `code` es estable y
es la clave `errors.<code>` en `packages/i18n/locales/{es,en,pt}.json`; cada
cliente traduce. `message` es un texto técnico en inglés que no se muestra al
usuario final. `scripts/check-contracts.mjs` (CI) verifica que Go, OpenAPI y
los tres catálogos estén sincronizados. Los recursos de plataforma (Android
`strings.xml`, WPF `.resx`) se generarán desde estos JSON.
