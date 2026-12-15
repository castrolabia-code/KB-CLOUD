# ADR-0021 — Dominio HTTPS público (Cloudflare Tunnel) y prueba de identidad

**Estado:** aceptado · 2026-12-15 · complementa ADR-0004 (huella anclada) y ADR-0020 (Tailscale)

## Contexto
El pedido "CORRECCIÓN PRIORITARIA DE CONECTIVIDAD REMOTA" exige poder usar la nube desde cualquier red (datos móviles,
trabajo), registrar un servidor por dominio HTTPS y **preparar** Cloudflare Tunnel, evaluando límites de transferencia,
autenticación y archivos grandes, sin abrir puertos, sin tocar el router y sin desactivar la validación TLS.

Un túnel de Cloudflare (`cloudflared`) sale desde KB-SERVER hacia Cloudflare (no abre puertos, funciona con CGNAT e IP
dinámica) y publica un dominio `https://nube.ejemplo.com` con un **certificado de Cloudflare**. Eso rompe el anclaje de
huella de ADR-0004: el cliente ve la clave de Cloudflare, no la del servidor.

## Hechos verificados (documentación de Cloudflare, consultada el 2026-12-15)
| Tema | Dato | Consecuencia para KB-CLOUD |
|---|---|---|
| Tamaño de pedido | Máximo de cuerpo 100 MB en planes Free/Pro (200 MB Business). | Las subidas van en partes de ≤ 16 MiB (ADR-0016): entran. |
| Tiempo de respuesta | El proxy corta a los 125 s sin respuesta del origen (error 524). | Cada parte y cada pedido terminan mucho antes; las descargas son un flujo continuo. Archivos enormes por conexiones lentas: posible corte, pero la descarga y la subida se reanudan. |
| Términos de servicio | En planes Free/Pro/Business, servir video y archivos grandes requiere un producto pago (Stream, R2…). | **Riesgo de incumplimiento** si se usa para mover videos o archivos grandes con el plan gratis. No se usa como camino principal. |
| Cifrado | Cloudflare termina TLS en su borde: **ve el tráfico descifrado** (archivos, contraseñas). | Contrario al espíritu "tus datos son tuyos". Sólo como opción consciente del usuario. |
| IP del cliente | El origen ve la IP de `cloudflared`; la del cliente llega en `CF-Connecting-IP`. | El servidor la usa para limitar intentos y registrar dispositivos **sólo** si el pedido viene de loopback (donde corre `cloudflared`). |
| Validación del origen | `originRequest.caPool` + `originServerName` validan el certificado de KB-SERVER; `noTLSVerify` existe pero desactiva la validación. | Se documenta `caPool` con el certificado exportado; **nunca** `noTLSVerify`. |

## Decisión
1. **Tailscale sigue siendo el camino recomendado** (ADR-0020): cifrado de punta a punta, sin terceros que vean los
   datos, sin límites de tamaño ni términos sobre archivos grandes.
2. **Dominio público opcional**, configurado por el administrador (Panel web → Conectividad remota, `PUT
   /admin/connectivity/public-url`, `config.json` `remote.publicUrl`). KB-CLOUD **no instala ni configura**
   `cloudflared`, ni crea cuentas, ni gasta dinero: sólo guarda la dirección, la comprueba y la incluye en el QR.
3. **Prueba de identidad** (`GET /server/proof?nonce=…`, pública): el servidor firma
   `"KBCLOUD-PROOF-1\n" + serverId + "\n" + nonce` con su clave de identidad (ECDSA P-256, SHA-256, DER) y devuelve
   la clave pública (SPKI). El cliente comprueba que `SHA-256(SPKI)` es la huella anclada y que la firma es válida
   para **su** nonce aleatorio. Un intermediario no puede fabricarla ni reutilizar una anterior.
4. Reglas de confianza en los clientes (Android y Windows):
   - Direcciones de casa / Tailscale: sólo la clave anclada (sin cambios).
   - Dominio público: certificado válido para el nombre según las CA del sistema **y** prueba de identidad correcta,
     antes de enviar cualquier credencial a esa dirección. Si falla, no se usa.
   - Primer contacto por dominio: además, el usuario confirma la huella (o la trae el QR del Panel).
5. El Panel comprueba el dominio desde el propio servidor (`POST /admin/connectivity/check`): DNS, conexión, TLS con
   CA del sistema y prueba de identidad; errores `dns`, `connect`, `tls`, `http`, `not_this_server`, `invalid_response`.
6. `kbcloud-server identity export-cert --out kbcloud.pem` exporta sólo el certificado (público) para `caPool`.
   Si el certificado se renueva, hay que volver a exportarlo.

## Consecuencias
- Con dominio público, Cloudflare puede leer el contenido. La interfaz y la guía lo dicen explícitamente.
- La selección automática prefiere casa > Tailscale > dominio: el dominio sólo se usa cuando lo demás no responde.
- Riesgo de términos de servicio con archivos grandes en el plan gratuito: documentado; decisión del usuario.
- Sin `cloudflared` real en el entorno de desarrollo, el camino se probó con un proxy TLS de prueba que imita el borde
  (certificado distinto, `CF-Connecting-IP`): ver `internal/server/connectivity_test.go`. Falta validación real.
