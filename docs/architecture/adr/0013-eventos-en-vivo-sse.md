# ADR-0013 — Eventos en vivo con Server-Sent Events (no WebSocket)

**Estado:** aceptado · **Fecha:** 2026-12-13

## Contexto
El panel y las apps deben reflejar métricas y cambios de estado (por ejemplo, un disco desconectado)
sin recargar ni consultar cada pocos segundos. La arquitectura inicial preveía WebSocket. Hoy todos los
eventos van **del servidor al cliente**; las acciones del cliente ya tienen su API REST.

## Decisión
- **SSE** (`text/event-stream`) en `GET /api/v1/admin/events`, sólo administradores por ahora.
  Eventos: `metrics` (documento `SystemMetrics`, al conectar y cada 5 s), `storage` (aviso para
  releer las áreas), `reauth` (el token venció o la sesión fue revocada).
- **Sin dependencias:** biblioteca estándar de Go; en el navegador `EventSource`, con reconexión
  automática y la cookie de sesión (ADR-0011). Mismo origen, CSP sin cambios. Para .NET/Android basta
  leer líneas de una respuesta HTTP.
- **Seguridad:** misma autenticación que el resto de la API. El token se **revalida en cada latido
  (25 s)**: una sesión cerrada o revocada pierde el flujo en ese plazo, con evento `reauth`.
  Máximo **32 flujos simultáneos** (503 + `Retry-After`) para que un cliente no agote memoria ni
  goroutines. Plazo de escritura por evento (30 s) para no retener clientes que no leen.
- **Entrega "mejor esfuerzo":** cola de 8 eventos por cliente; si se llena, se descartan para ese
  cliente sin frenar al resto. Los eventos son periódicos o avisos de "releé el estado", así que una
  pérdida se repara sola.
- **Apagado:** el concentrador cierra los flujos antes de `http.Server.Shutdown`, que si no esperaría
  a las conexiones largas hasta su plazo.
- Las métricas sólo se construyen si hay suscriptores.

## Consecuencias
- El panel web deja de consultar métricas cada 5 s mientras el flujo está activo (vuelve a hacerlo si
  se corta) y muestra "En vivo" / "Actualizando cada 5 s".
- La app WPF sigue consultando cada 5 s; pasarla a SSE es una mejora pendiente.
- Si más adelante hace falta tráfico cliente→servidor en tiempo real (por ejemplo, sincronización
  interactiva), se evaluará WebSocket en un ADR nuevo; SSE no lo impide.
- Probado: `internal/events` (concurrencia, límite, descarte, cierre) y `TestEventStream` contra el
  servidor real (401/403, instantánea inicial, evento de almacenamiento, corte al revocar la sesión,
  apagado rápido con flujo abierto); navegador real con Playwright.
