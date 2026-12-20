# ADR-0039 — Conexión directa desde Internet sin intermediarios

**Estado:** aceptado · 2026-12-20 · decisión explícita del usuario · complementa ADR-0020 (Tailscale) y ADR-0021 (dominio con túnel)

## Contexto
El uso principal pedido por el usuario es entrar a su nube desde el teléfono con datos móviles y desde otras
computadoras, **sin depender de ningún tercero** (ni Tailscale, ni Cloudflare, ni otros servidores). La única forma
técnica de lograrlo es que el router de la casa reenvíe un puerto a la PC del servidor. La especificación prohíbe que
el programa abra puertos o toque el router automáticamente (y prohíbe UPnP para exponer), no que el usuario lo decida.
El 2026-12-20 el usuario lo pidió expresamente.

## Decisión
1. **El usuario abre el puerto en su router, a mano.** KB-CLOUD nunca crea reenvíos (no usa UPnP para eso).
2. **Interruptor en el servidor** (`config.json` → `remote.direct {enabled, address, port}`), apagado por defecto.
   Mientras está apagado, todo pedido cuyo par TCP sea una dirección de Internet recibe 403 `remote.direct_off`,
   aunque alguien haya abierto un puerto. Un túnel en la misma PC llega por loopback y sigue sus reglas (ADR-0021).
3. **Con el interruptor encendido**, los pedidos desde Internet:
   - nunca llegan a `/api/v1/admin/` (403 `remote.admin_local_only`): la administración es sólo de la casa;
   - sólo pueden iniciar sesión en cuentas con verificación en dos pasos (403 `auth.totp_setup_required`, que se
     informa sólo después de una contraseña correcta); las sesiones creadas en casa siguen funcionando afuera;
   - mantienen el bloqueo por intentos, Argon2id y TLS con la clave fijada.
   «Desde Internet» = ni loopback, ni privada (RFC 1918/ULA), ni link-local, ni 100.64/10, ni una red de las
   interfaces de la PC (IPv6 global de la casa).
4. **Firewall de Windows**: regla aparte `KB-CLOUD VALHALLA Server (Internet)` (`firewall add --internet --yes`, desde
   KB-CLOUD Admin con UAC y confirmación): TCP al puerto del servidor, cualquier origen, **sólo perfil Privado**, así no
   aplica si la PC se conecta a una red pública.
5. **Dirección pública sin terceros**: el panel puede preguntarle al router su IP WAN por UPnP IGD
   (`GetExternalIPAddress`, sólo lectura, sólo direcciones de la red local). Detecta CGNAT (100.64/10) y doble NAT.
   Si el router no responde, el usuario la lee de la página del router. No se consulta ningún servicio externo.
6. **Clientes**: la dirección directa entra en el enlace/QR de vinculación. Android y Windows clasifican toda IP que
   no sea privada como «pública»: la conexión acepta la clave fijada del servidor o un certificado público, y en ambos
   casos el servidor firma un desafío antes de enviar credenciales.

## Consecuencias
- El servidor queda alcanzable desde Internet: aparecerán intentos de terceros. Mitigación: 2FA obligatorio desde
  afuera, administración local, bloqueo por intentos, interruptor y regla de firewall independientes.
- Si el proveedor usa CGNAT no funciona; queda Tailscale (ADR-0020) como alternativa opcional.
- Si la IP cambia hay que actualizarla y volver a escanear el QR, o usar el DDNS del router.
- Pendiente de validación real: router del usuario, datos móviles, cambio de IP.
