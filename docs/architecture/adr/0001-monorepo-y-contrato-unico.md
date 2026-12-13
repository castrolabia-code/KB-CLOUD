# ADR-0001 — Monorepositorio y contrato de API único

**Estado:** aceptado · **Fecha:** 2026-12-13

## Contexto
Tres productos instalables + web comparten API, diseño y traducciones.

## Decisión
Monorepo `KB-CLOUD` con `apps/` (server, server-admin, web, windows, android) y
`packages/` (api-contracts, design-system, i18n, test-fixtures). Se agrega
`packages/i18n` a la estructura orientativa de la especificación para cumplir la
centralización de traducciones. `openapi.yaml` es la única fuente del contrato;
la API se versiona por ruta (`/api/v1`); un cambio incompatible crea `/api/v2`
manteniendo v1 durante una transición documentada. Versionado SemVer por producto.

## Consecuencias
Cambios de contrato y servidor en el mismo commit; CI valida contrato e i18n.
