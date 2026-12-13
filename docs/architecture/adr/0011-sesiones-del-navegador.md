# ADR-0011 — Sesiones del navegador: cookies HttpOnly y cabecera anti-CSRF

**Estado:** aceptado · **Fecha:** 2026-12-13 · Completa ADR-0010

## Contexto
El panel web (`apps/web`) se sirve desde el mismo binario y el mismo origen que la API. Guardar los tokens de ADR-0010 en `localStorage` o en memoria de JavaScript los expone a cualquier XSS. Las cookies, en cambio, se envían solas y abren la puerta a CSRF.

## Decisión
- Un login con `deviceKind: "web"` **no devuelve tokens en el cuerpo** (sólo `BrowserSession`: usuario, sesión y vencimientos). Los tokens viajan en cookies:
  - `__Host-kb_at` (acceso, 15 min): `HttpOnly; Secure; SameSite=Strict; Path=/`.
  - `__Secure-kb_rt` (refresh rotativo, 30 días): igual, pero `Path=/api/v1/auth/refresh`, así sólo se envía a ese endpoint.
- `requireAuth` acepta `Authorization: Bearer` (clientes nativos) o, si falta, la cookie de acceso.
- **Anti-CSRF en capas**:
  1. `SameSite=Strict`: el navegador no adjunta las cookies en peticiones originadas en otro sitio.
  2. `csrfGuard` (ya existente): rechaza `Sec-Fetch-Site` de otro sitio, `Origin` distinto y cuerpos que no sean `application/json`.
  3. Toda petición autenticada **por cookie** que no sea GET/HEAD exige `X-KB-CSRF: 1`. Una página ajena no puede poner cabeceras propias sin un preflight CORS, que el servidor nunca aprueba (no hay CORS).
  4. Los GET no tienen efectos secundarios.
- `POST /auth/refresh` con `{}` usa la cookie (también exige la cabecera); si falla, borra ambas cookies. `logout` revoca la sesión y borra las cookies.
- CSP sin cambios (`default-src 'self'`): el panel no usa scripts ni estilos en línea ni `data:` URIs (`assetsInlineLimit: 0`). Recursos con hash bajo `/assets/` se cachean como inmutables; el resto `no-store`.
- El panel se compila con Vite a `apps/server/internal/webui/dist` y se embebe con `go:embed`. Una compilación sólo-Go (sin el panel) responde 503 en `/` y la API sigue funcionando.

## Consecuencias
- Un XSS no puede leer los tokens (sigue pudiendo actuar mientras la página esté abierta; la CSP estricta lo mitiga).
- Las cookies `__Host-`/`__Secure-` requieren HTTPS, que siempre se usa. Con certificado autofirmado el navegador muestra una advertencia la primera vez: se indica al usuario comparar la huella SPKI que muestra el panel y la consola (ADR-0004). Nunca se recomienda desactivar la validación TLS.
- Sin proxy de desarrollo: `npm run watch` recompila y el servidor local sirve el resultado, así desarrollo y producción comparten origen y política.
