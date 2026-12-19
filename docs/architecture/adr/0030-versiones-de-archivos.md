# ADR-0030 — Historial de versiones de archivos (Fase 11)

**Estado:** aceptado · 2026-12-19 · se apoya en ADR-0014 (archivos y papelera), ADR-0015 (cuotas), ADR-0016 (subidas)

## Contexto
La especificación (§12.2) pide versiones configurables por carpeta, retención por tiempo y espacio, ver y recuperar
versiones anteriores y limpieza controlada, y prohíbe presentar versiones en el mismo disco como protección ante
fallas físicas de ese disco. Hasta ahora, reemplazar un archivo (subida con «Reemplazar», incluida la
sincronización de Windows y Android) mandaba el anterior a la papelera.

## Decisión
1. **Políticas por carpeta** (`version_policies`, migración 0007), sólo administradores
   (`/api/v1/admin/files/version-policies`): área + carpeta (vacía = todo el almacenamiento), la de prefijo más largo
   gana. Límites: días (`keepDays`), versiones por archivo (`maxVersions`) y bytes totales bajo la carpeta
   (`maxBytes`); 0 = sin límite. **Sin política no se guardan versiones** (comportamiento anterior: papelera).
2. **Al reemplazar** un archivo cubierto por una política, el contenido anterior se **mueve** (sin copiar) a
   `.kbcloud-versions/<id>` dentro de la misma área, con su registro en `file_versions`. La carpeta es reservada como
   la papelera: no se lista ni se alcanza por la API de archivos, y su espacio cuenta en la cuota.
3. **Ver, descargar y restaurar** (`/api/v1/files/versions…`): con lectura sobre el archivo se ve y descarga (con el
   nombre original); con escritura se restaura. **Restaurar nunca pierde datos**: el contenido actual pasa a ser una
   versión (o va a la papelera si la carpeta ya no guarda versiones) y la versión elegida queda como archivo; esa
   versión nunca es podada durante su propia restauración.
4. **Limpieza controlada**: al guardar una versión se aplica el máximo por archivo; la tarea de mantenimiento (cada
   6 h) aplica días y bytes. Se borran siempre las más viejas; el archivo actual nunca se toca. Un administrador puede
   borrar una versión puntual. Quitar una política no borra las versiones existentes.
5. La interfaz **advierte en cada historial** que las versiones están en el mismo disco y no reemplazan una copia en
   otro disco.

## Consecuencias
- Las versiones siguen a la ruta: si el archivo se renombra o se mueve, su historial queda con la ruta vieja (se ve
  si vuelve a existir un archivo ahí, y la retención por días lo limpia). Llevar el historial al mover queda pendiente.
- Sólo el reemplazo por subida crea versiones (es la única operación que reemplaza contenido).
