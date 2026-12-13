# Panel web de administración

Disponible desde la versión 0.3.0-dev, incluido en `kbcloud-server`.

## Abrirlo
- En el propio servidor: `https://127.0.0.1:8443/` (o el puerto elegido).
- Desde otro equipo de la red local (requiere `firewall add --yes`): `https://IP-DEL-SERVIDOR:8443/`.

La primera vez el navegador avisa que el certificado no es de confianza: es **autofirmado** por tu servidor.
Antes de continuar, compará la huella: en el servidor ejecutá `kbcloud-server identity show` y verificá que
coincida con la que muestra el navegador (detalles del certificado → SHA-256 de la clave pública) o, una vez dentro,
con la del **Panel**. Si no coincide, no ingreses tu contraseña.

## Qué se puede hacer
| Sección | Funciones |
|---|---|
| Panel | Procesador, memoria, memoria del motor, disco de datos, tiempo activo, estado de almacenamientos. Se actualiza cada 5 s. |
| Almacenamiento | Ver estado (disponible / desconectado / disco distinto), autorizar carpetas existentes, cambiar ubicación si el disco cambió de letra, quitar (no borra archivos), comprobar ahora. |
| Usuarios | Crear, cambiar rol, habilitar/deshabilitar, restablecer contraseña, quitar verificación en dos pasos, eliminar (no borra archivos). |
| Dispositivos | Todas las sesiones abiertas y desconexión remota. |
| Actividad | Registro de inicios de sesión y acciones administrativas (sin contraseñas). |
| Mi cuenta | Cambiar contraseña, activar verificación en dos pasos (con 10 códigos de recuperación), mis dispositivos. |

Temperatura y salud SMART: **no disponibles** en esta versión; no se muestran valores inventados.

## Seguridad
La sesión del navegador usa cookies `HttpOnly` que JavaScript no puede leer y protección contra solicitudes de otros
sitios (ADR-0011). Cerrar sesión revoca la sesión en el servidor.
