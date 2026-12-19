# Carpetas sincronizadas (KB-CLOUD para Windows)

Una carpeta de tu PC queda **igual** a una carpeta de la nube, en los dos sentidos: lo que agregás o cambiás en la
PC se sube, y lo que cambia en la nube (desde el teléfono, otra PC o el panel web) se baja.

## Cómo empezar
1. En `KbCloud.exe`, abrí en el explorador la carpeta de la nube que querés sincronizar (tiene que ser una donde
   puedas escribir).
2. Arriba, **Sincronizar carpetas** → **Sincronizar la carpeta abierta** y elegí la carpeta de tu PC.
3. La primera vez se **juntan** las dos carpetas: no se borra nada; si un archivo es distinto en cada lado se
   guardan las dos versiones.

Después se sincroniza sola: cada 5 minutos, unos segundos después de que cambies algo y cuando vuelve la conexión.
Con la ventana cerrada sigue desde el ícono junto al reloj.

## Qué pasa en cada caso
| Situación | Qué hace KB-CLOUD |
|---|---|
| Borrás un archivo en la PC | Se borra en la nube, **a la papelera** de la nube (se puede restaurar desde el panel). |
| Se borra en la nube | Se borra en la PC, **a la Papelera de reciclaje**. En pendrives o discos de red, a la carpeta oculta `.kbcloud-trash`. |
| Cambió en los dos lados | Se guardan **las dos**: la tuya como `nombre (conflicto PC 2026-12-19 1530).ext` y la de la nube con el nombre original. |
| Muchos borrados de golpe | **No se hace nada** hasta que tocás **Revisar y confirmar** (te avisa en la bandeja). |
| Disco desconectado o carpeta de la nube que no está | Se detiene sin tocar nada. |
| Sin Internet / servidor apagado | Seguís trabajando con tus archivos; se sincroniza al volver la conexión. |
| Archivo abierto en otro programa | Se saltea y se reintenta la próxima vez. |

No se sincronizan: archivos temporales (`~$…`, `.tmp`), `desktop.ini`, `Thumbs.db` ni accesos directos/enlaces.

## Botones
- **Sincronizar ahora**, **Pausar / Reanudar**, **Abrir en esta PC**.
- **Dejar de sincronizar**: sólo deja de sincronizar; los archivos quedan donde están, en la PC y en la nube.

No se puede sincronizar un disco entero (`C:\`), la carpeta de configuración de KB-CLOUD, ni dos carpetas que se
superpongan.

## Límites actuales
- En el teléfono todavía no hay carpetas sincronizadas (sí archivos descargados sin conexión).
- Los archivos se transfieren de a uno para no cargar el servidor; con miles de archivos la primera vez tarda.
- Pendiente de prueba en una PC real: Papelera de reciclaje, pendrive, corte de red a mitad de camino.
