# ADR-0008 — API administrativa sólo por loopback hasta la Fase 02

**Estado:** reemplazado por ADR-0010 (Fase 02) · **Fecha:** 2026-12-13

Hasta que exista autenticación, `/api/v1/admin/*` sólo responde a conexiones
cuyo par TCP sea loopback (`local_only` en otro caso). `X-Forwarded-For` se
ignora. Para impedir que una página web maliciosa abierta en el propio servidor
fuerce peticiones (CSRF a 127.0.0.1), los métodos que modifican estado exigen
`Content-Type: application/json` (fuerza un preflight CORS que nunca se aprueba)
y se rechazan `Sec-Fetch-Site` cross-site y `Origin` ajenos.
El OpenAPI declara `security: []` en lugar de un esquema todavía inexistente.
**Se reemplaza en la Fase 02**; el chequeo CSRF permanece.
