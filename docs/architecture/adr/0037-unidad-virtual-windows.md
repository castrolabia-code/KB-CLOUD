# ADR-0037 — Unidad virtual de Windows con la API Cloud Files (Fase 13)

**Estado:** aceptado · 2026-12-19 · se apoya en ADR-0014 (archivos y papelera), ADR-0016 (transferencias), ADR-0022 (sincronización), ADR-0036 (protección preventiva)

## Contexto
La especificación (§13.4) pide integrar la nube con el Explorador de archivos «mediante Windows Cloud Files API u otra
tecnología estable», con acceso a archivos bajo demanda, **sin controladores de kernel propios**, y conservar la app y
las carpetas sincronizadas como alternativa si Windows (por ejemplo X-Lite) no trae los componentes necesarios.

## Decisión
1. **API Cloud Files (`cldapi.dll`, filtro `cldflt.sys` de Microsoft)**, la misma que usa OneDrive. No se instala ningún
   controlador. Las declaraciones P/Invoke **no se escriben a mano**: las genera Microsoft.Windows.CsWin32 en la
   compilación a partir de los metadatos oficiales de Win32 (`NativeMethods.txt`).
2. **Una carpeta por servidor** (por defecto `%USERPROFILE%\KB CLOUD - <servidor>`), registrada como *sync root*.
   Debe ser nueva o estar vacía: la unidad nunca mezcla archivos que el usuario ya tenía.
3. **Primer nivel = áreas del servidor**: la unidad crea una carpeta-marcador por cada raíz que el usuario puede abrir
   (el registro desactiva la población a pedido de la raíz). Esas carpetas no se pueden renombrar ni borrar desde la
   unidad (se responde «acceso denegado»).
4. **Bajo demanda**: las carpetas se listan en el servidor la primera vez que se abren (política de población FULL);
   los archivos se descargan por rangos HTTP cuando se leen (hidratación PROGRESSIVE, transferencias alineadas a
   4 KiB, como máximo 4 a la vez para no saturar el servidor).
5. **Sin mezclar versiones**: cada marcador guarda la fecha y el tamaño de la versión del servidor que muestra. La
   descarga pide exactamente esa versión (`If-Range`); si cambió, falla limpio y la unidad se actualiza.
6. **Cambios locales → servidor**:
   - borrar ⇒ **papelera del servidor** (recuperable); mover fuera de la unidad (incluida la Papelera de reciclaje) también;
   - renombrar y mover dentro de la unidad ⇒ renombrar/mover en el servidor (también entre áreas);
   - archivos y carpetas nuevos ⇒ se suben unos segundos después (vigilancia de la carpeta), con nombre libre;
   - archivo editado ⇒ se sube encima (la versión anterior va a la papelera/versiones del servidor);
   - editado en los dos lados ⇒ **se guardan los dos**: el local con el nombre «(conflicto PC fecha)», igual que ADR-0022.
   Archivos de bloqueo de Office (`~$…`), `.tmp`, `desktop.ini` y `Thumbs.db` no se suben.
7. **Cambios del servidor → local** cada 5 minutos (y al tocar «Actualizar ahora»), solo en carpetas ya abiertas:
   aparecen los nuevos; un archivo que cambió y no se tocó localmente pasa a la nueva versión (se descarta la copia
   local, que era idéntica a la anterior); lo borrado en el servidor desaparece **solo si localmente estaba intacto**
   (una carpeta, solo si nada adentro espera subirse; si no, se vuelve a crear en el servidor).
8. Los cambios destructivos cuentan para la **protección preventiva** (ADR-0036): un borrado masivo desde la unidad
   pausa al dispositivo a los 200 cambios en 10 minutos.
9. **Liberar espacio**: quita la copia local de los archivos al día que no estén fijados; siguen listados.
10. **Sin componente**: si `CfGetPlatformInfo` falla o falta `cldapi.dll`, la ventana lo explica y sugiere las carpetas
    sincronizadas; nada más cambia.
11. La unidad responde mientras la app esté abierta (también desde la bandeja). Con la app cerrada, Windows avisa que
    el proveedor no está en ejecución; no se pierde nada.
12. Desactivar = desconectar y quitar el registro. La carpeta queda con lo ya descargado; nada se borra en la nube.

## Consecuencias
- La lógica independiente de Windows (mapa de rutas, identidad, plan de actualización, alineación) vive en
  `KbCloud.Client.Drive` y tiene pruebas en cualquier sistema; la interoperabilidad, en `KbCloud.CloudFiles`.
- Una prueba de punta a punta corre en **Windows real** en el CI (windows-latest) contra el motor real: listar,
  descargar, subir nuevo y editado, renombrar, borrar a la papelera, cambios del servidor, liberar espacio.
- Windows lista una carpeta cuando se **recorre** (como hace el Explorador), no cuando un programa abre directamente
  una ruta más profunda dentro de una carpeta nunca abierta; en ese caso la ruta todavía no existe hasta recorrerla.
- Pendiente de validación real: Windows 10/11 del usuario, antivirus, archivos grandes de video y programas que
  guardan reemplazando el archivo (Office). Iconos de estado y menú «Mantener siempre en este dispositivo» del
  Explorador requieren además el registro de proveedor del shell (StorageProvider), que no se incluye en esta versión.
