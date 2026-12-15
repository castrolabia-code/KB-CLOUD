# ADR-0020 — Acceso desde afuera de casa por Tailscale

**Estado:** aceptado · 2026-12-15

## Contexto
El usuario necesita usar la nube desde el teléfono con datos móviles, desde el trabajo y desde cualquier lugar
("es una función sí o sí"). La especificación prohíbe abrir puertos hacia Internet automáticamente, activar UPnP
y modificar routers. Además, muchos proveedores usan CGNAT, por lo que un reenvío de puertos ni siquiera es posible.

## Opciones
| Opción | Problema |
|---|---|
| Reenvío de puertos en el router + DNS dinámico | Expone el servidor a todo Internet (escaneos, fuerza bruta); no funciona con CGNAT; requiere tocar el router. |
| Túnel con proxy de terceros (p. ej. túneles HTTP) | El tercero termina o ve el tráfico, o se rompe el anclaje de huella; dependencia de un servicio externo. |
| **VPN de malla privada (Tailscale, WireGuard)** | Requiere instalar Tailscale en cada dispositivo y una cuenta. Gratis para uso personal (plan Personal: 6 usuarios). |

## Decisión
- **Tailscale** como camino soportado (Fase 08, adelantada). Cada dispositivo de la familia que quiera entrar desde
  afuera se une a la red privada (tailnet) del usuario. Nada se abre en el router; el tráfico va cifrado con WireGuard
  de punta a punta, y por dentro sigue el TLS de KB-CLOUD con la huella anclada (ADR-0004): ni Tailscale puede leer los
  archivos ni hacerse pasar por el servidor.
- El servidor **no integra** Tailscale ni cambia su configuración; sólo:
  - detecta el adaptador de Tailscale (nombre "Tailscale"/`tailscale0` e IPv4 en `100.64.0.0/10`) y publica sus
    direcciones en `GET /admin/system/access` (`vpnAddresses`, `vpnFirewallRule`), que el panel y la app Admin muestran;
  - `kbcloud-server firewall add --vpn --yes` crea una **regla aparte** ("… (Tailscale)") que acepta TCP en el puerto
    del servidor **sólo** desde `100.64.0.0/10` y `fd7a:115c:a1e0::/48` (rangos reservados de Tailscale), en cualquier
    perfil de red (Windows puede clasificar el adaptador de Tailscale de distintas formas). Se crea sólo con
    confirmación explícita y permiso de administrador. `firewall remove` quita ambas reglas.
- Los clientes recuerdan **varias direcciones por servidor** (Android: `SavedServer.altUrls`). Si la dirección en uso no
  acepta la conexión (el pedido no salió del teléfono), prueban las otras con la misma huella anclada y recuerdan la
  que respondió. Nunca se reintenta un pedido que pudo llegar al servidor.

## Consecuencias
- El usuario instala Tailscale (servidor y teléfono) e inicia sesión con la misma cuenta; documentado en
  `docs/user-guides/acceso-remoto.md`. Sin costos con el plan Personal (verificado en la documentación de Tailscale el
  2026-12-15; si el usuario cambia de plan, es decisión suya).
- `100.64.0.0/10` también es el rango de CGNAT de algunos proveedores: la dirección sólo se considera de Tailscale en el
  adaptador de Tailscale, y la regla de firewall sólo deja pasar esos orígenes, que desde Internet no llegan a una PC
  detrás del router de la casa.
- Se recomienda activar la verificación en dos pasos en las cuentas que se usen desde afuera.
- Pendiente de validación real: Tailscale en KB-SERVER y en el teléfono, con datos móviles.
