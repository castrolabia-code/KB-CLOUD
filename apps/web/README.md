# KB-CLOUD Web — panel de administración (Svelte 5 + TypeScript)

Se compila con Vite a `apps/server/internal/webui/dist` y queda **embebido en `kbcloud-server`**:
mismo origen que la API, sin servidor web aparte. Sesión por cookies HttpOnly + cabecera `X-KB-CSRF` (ADR-0011).

## Pantallas (Fase 03)
Inicio de sesión (con verificación en dos pasos o código de recuperación) · Panel (CPU, memoria, motor, disco, tiempo activo, huella del servidor) ·
Almacenamiento (estado, autorizar, cambiar ubicación, quitar sin borrar archivos, comprobar) · Usuarios (crear, rol, habilitar, restablecer contraseña / 2FA, eliminar) ·
Dispositivos (todas las sesiones) · Actividad (paginada) · Mi cuenta (contraseña, 2FA con códigos de recuperación, mis dispositivos).
Los usuarios no administradores ven sólo «Mi cuenta» hasta que llegue el explorador de archivos (Fase 04).

## Comandos
```bash
npm ci            # instala versiones exactas (package-lock.json)
npm run check     # svelte-check: tipos + accesibilidad, falla con advertencias
npm run build     # compila al directorio embebido del servidor
npm run watch     # recompila al guardar; usar junto a `kbcloud-server run`
```
Después de `npm run build`, recompilar el servidor (`go build ./cmd/kbcloud-server` o `scripts/build-server.sh`).

## Reglas
- Textos sólo por claves i18n (`packages/i18n/locales`); `node scripts/check-contracts.mjs` verifica que cada clave literal exista.
- Sin estilos/scripts en línea ni `data:` URIs (CSP `default-src 'self'`). Barras de uso con `<meter>`.
- Colores y espacios desde `packages/design-system/tokens.css`. Tema automático/claro/oscuro, `prefers-reduced-motion` respetado.
- Métricas no disponibles se muestran como «No disponible», nunca con valores estimados.
