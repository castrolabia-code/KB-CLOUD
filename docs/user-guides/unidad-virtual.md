# Unidad KB CLOUD en Windows

Toda tu nube aparece como una carpeta del Explorador de archivos, **sin ocupar espacio**: cada archivo se descarga
recién cuando lo abrís. Lo que copies o cambies ahí se sube solo.

## Activarla
1. En la app **KB-CLOUD** de Windows, tocá **Unidad KB CLOUD**.
2. Dejá la carpeta propuesta (`C:\Users\<vos>\KB CLOUD - <servidor>`) o elegí otra **vacía**.
3. Tocá **Activar la unidad**. Se abre el Explorador con una carpeta por cada área de la nube.

## Cómo se comporta
| Hacés en la unidad | Pasa en la nube |
|---|---|
| Abrís un archivo | Se descarga (solo lo necesario para empezar, el resto sigue en segundo plano) |
| Copiás o creás un archivo o carpeta | Se sube en unos segundos |
| Editás y guardás | Se sube la nueva versión; la anterior queda en la papelera de la nube |
| Renombrás o movés | Se renombra o mueve en la nube |
| Borrás | Va a la **papelera de la nube** (se puede restaurar desde el panel) |
| Cambió en los dos lados | Se guardan las dos versiones; la tuya con «(conflicto …)» en el nombre |

- Lo que cambie en la nube aparece en pocos minutos (o al tocar **Actualizar ahora**).
- **Liberar espacio** borra de esta PC las copias descargadas; los archivos siguen ahí y se descargan al abrirlos.
- Las carpetas de primer nivel son las áreas del servidor: no se pueden renombrar ni borrar desde la unidad.
- Si borrás muchísimos archivos de golpe (más de 200 en 10 minutos), el servidor pausa a esta PC por seguridad. Un
  administrador la reanuda en el panel web, en **Integraciones y protección**.
- Funciona mientras la app esté abierta (también minimizada en la bandeja). Con la app cerrada, los archivos que no
  se descargaron no se pueden abrir hasta volver a abrirla.

## Desactivarla
**Desactivar** desconecta la unidad. La carpeta queda con los archivos ya descargados; los demás dejan de poder
abrirse y podés borrar la carpeta cuando quieras. **En la nube no se borra nada.**

## Si dice «No disponible en este Windows»
Algunas ediciones reducidas de Windows no traen el componente de archivos a petición (Cloud Files). Usá las
**carpetas sincronizadas** (botón *Sincronizar carpetas*): funcionan igual, pero guardan una copia completa en la PC.

## Diagnóstico
La app guarda un registro sin contenido de archivos en `%LOCALAPPDATA%\KB-CLOUD\Client\drive.log`.

> Estado: probada automáticamente en Windows real (CI). **Pendiente de validación** en tu PC con tus archivos.
