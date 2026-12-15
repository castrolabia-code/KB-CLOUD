# Conectividad remota — auditoría y plan de aceptación

Estado al 2026-12-15 (commits 4189d96, 6d5b0ab, 1eab7dc, cd967fe). Decisiones: ADR-0020 (Tailscale), ADR-0021 (dominio
público y prueba de identidad).

## 1. Auditoría: qué había y qué faltaba
| Requisito | Antes de esta corrección | Ahora |
|---|---|---|
| Uso por LAN | ✅ | ✅ sin cambios |
| Uso fuera de casa (WAN) | 🟡 Tailscale: detección, regla de firewall, Android con 2 direcciones | ✅ Tailscale + dominio HTTPS opcional, en Android y Windows |
| Modo sin conexión | ❌ sólo "servidor no disponible" | ✅ Android: lista de descargados + transferencias pendientes; Windows: indicador "sin conexión" |
| Alta por IP local / IP VPN / nombre / dominio / QR | 🟡 IP y nombre | ✅ todos; QR = enlace `kbcloud://add` (sin secretos) |
| Elegir la mejor conexión | 🟡 sólo conmutación al fallar | ✅ prueba en paralelo; prioridad casa > Tailscale > dominio |
| Reconexión al cambiar Wi-Fi ↔ datos | 🟡 al fallar un pedido | ✅ Android: `ConnectivityManager`; Windows: `NetworkAddressChanged` |
| Cloudflare Tunnel | ❌ | 🟡 preparado (ADR-0021): dominio, comprobación, prueba de identidad, IP real del cliente; `cloudflared` lo instala el usuario |
| Sección "Conectividad remota" | ❌ | ✅ Panel web: estado, dirección local, VPN, dominio, estado remoto, diagnóstico, dispositivos (con revocar), QR, asistente. App Admin: botón que la abre |
| Autenticación, HTTPS, identidad, revocación | ✅ | ✅ sin cambios; la revocación aplica igual por cualquier camino |
| Firewall / TLS / puertos públicos | ✅ nunca se desactiva / nunca se abre | ✅ igual |
| CGNAT e IP dinámica | — | ✅ Tailscale y túnel salen desde KB-SERVER: no dependen de IP pública ni de reenvío de puertos |
| Compatibilidad N4020 | — | ✅ la detección de Tailscale se cachea 30 s; la prueba de identidad es una firma ECDSA (< 1 ms) |

## 2. Pruebas automáticas (ejecutadas)
- Go: prueba de identidad (firma, nonce inválido), conectividad con un "borde" TLS de prueba con otro certificado
  (`CF-Connecting-IP`, dispositivo clasificado como internet, impostor → `not_this_server`, anónimo → 401),
  confianza en `CF-Connecting-IP` sólo desde loopback, clasificación de IPs, lectura de `tailscale status`.
- Android (JVM + motor real): clasificación y prioridad de direcciones, enlace del QR, verificación de la prueba
  (también contra el servidor real), selección de dirección con una inaccesible, clave distinta → sin conexión,
  cambio de dirección en un pedido, recorrido de pantallas.
- .NET (motor real): las mismas verificaciones, y cambio automático de dirección durante el inicio de sesión.

## 3. Pruebas de aceptación físicas — **pendientes de validación real**
Ninguna se da por aprobada hasta hacerla con los equipos reales.

| # | Prueba | Cómo | Estado |
|---|---|---|---|
| F1 | Datos móviles con Wi-Fi apagado | Teléfono con Tailscale, Wi-Fi apagado: listar, subir y descargar | ⏳ pendiente |
| F2 | Desde otra red (trabajo) | PC con Tailscale y KB-CLOUD en otra red | ⏳ pendiente |
| F3 | Subida y descarga por Internet | Archivo de ≥ 1 GB por Tailscale; comparar tamaño | ⏳ pendiente |
| F4 | Reanudación | Cortar los datos a mitad; reactivar; debe continuar desde donde quedó | ⏳ pendiente |
| F5 | Cambio Wi-Fi ↔ datos | Salir de casa con una transferencia en curso; el indicador pasa de "En casa" a "Fuera de casa" | ⏳ pendiente |
| F6 | Reinicio del servidor | Reiniciar KB-SERVER con el teléfono afuera; la app vuelve sola | ⏳ pendiente |
| F7 | Dispositivo no autorizado | Equipo sin la cuenta de Tailscale: no llega; sesión revocada desde el Panel: pide iniciar sesión | ⏳ pendiente |
| F8 | Integridad | SHA-256 del archivo subido = original (el servidor ya lo verifica antes de publicar) | ⏳ pendiente |
| F9 | QR | Escanear el QR del Panel con la cámara del teléfono: abre KB-CLOUD y propone el servidor | ⏳ pendiente |
| F10 | Dominio (opcional) | Sólo si el usuario decide usar Cloudflare Tunnel: "Comprobar" en el Panel = OK; app por el dominio | ⏳ pendiente / opcional |
