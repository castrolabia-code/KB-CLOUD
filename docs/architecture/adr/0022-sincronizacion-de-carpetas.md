# ADR-0022 — Sincronización de carpetas (Fase 09)

**Estado:** aceptado · 2026-12-19 · se apoya en ADR-0014 (papelera), ADR-0016 (subida reanudable) y ADR-0017 (cliente Windows)

## Contexto
La Fase 09 pide mantener carpetas de la PC iguales a carpetas de la nube, resolver conflictos y seguir funcionando sin
conexión. La prioridad máxima del proyecto es **no perder datos**: un sincronizador mal hecho borra en un lado lo que
desapareció del otro por un error (disco desconectado, carpeta renombrada, permisos), y lo hace en masa.

## Decisión
1. **Motor en `KbCloud.Client/Sync`** (sin dependencias nuevas, probado contra el motor real):
   - `SyncPlanner` compara en tres vías: lo que hay en la PC, lo que hay en el servidor y el **estado de la última
     sincronización** (JSON por carpeta). Sin estado previo no se puede saber qué se borró: la primera vez **sólo se
     junta**, nunca se borra.
   - Iguales = mismo tamaño y fecha de modificación con tolerancia de 2 s (el servidor guarda segundos). Rutas sin
     distinguir mayúsculas (Windows).
   - `SyncEngine` lista ambos lados, ejecuta el plan y guarda el estado cada 25 acciones y al terminar (también si falla
     o se cancela), así una corrida cortada retoma sin repetir trabajo.
2. **Nada se borra para siempre**:
   - Lo reemplazado o borrado en el servidor va a la **papelera del área** (`ConflictPolicy.Replace` y borrado = papelera, ADR-0014).
   - En la PC va a la **Papelera de reciclaje** (`SHFileOperationW` con `FOF_ALLOWUNDO`, sólo en discos fijos); en
     unidades sin papelera (USB, red) se mueve a `<carpeta>/.kbcloud-trash/<fecha>/…`, que se ignora al sincronizar.
3. **Conflictos**: si un archivo cambió en los dos lados se conservan **las dos versiones**: la de la PC se renombra
   `nombre (conflicto EQUIPO aaaa-MM-dd HHmm).ext` y se sube; la del servidor se descarga con el nombre original.
   Carpeta en un lado y archivo en el otro (`type_clash`): no se toca, se avisa.
4. **Carpetas borradas**: una carpeta borrada de un lado se borra del otro (a la papelera) sólo si nada adentro cambió;
   si algo cambió, se conserva y se vuelve a copiar.
5. **Protección contra borrados masivos**: si el plan borra más de 20 elementos **y** más del 30 % de lo sincronizado,
   o deja vacío un lado, **no se ejecuta**: la carpeta queda "Espera tu confirmación" y la bandeja avisa. La
   confirmación vale sólo si el plan nuevo no borra más que el que vio el usuario.
6. **Ausencias no son vacíos**: si falta la carpeta local (disco desconectado) o la del servidor, la sincronización se
   detiene sin tocar nada (`local_missing`, `remote_missing`). Un plan sólo se puede ejecutar con el mismo motor que lo
   calculó, para no guardar un estado equivocado.
7. **Se ignoran** enlaces (nunca se siguen), `.kbpart`, `.kbsync`, `~$…`, `.tmp`, `desktop.ini`, `Thumbs.db`,
   `.DS_Store` y `.kbcloud-trash`.
8. **App Windows**: ventana "Carpetas sincronizadas" (agregar la carpeta abierta en el explorador, sincronizar ahora,
   pausar, confirmar, dejar de sincronizar). Corre cada 5 minutos, 10 s después de cambios locales
   (`FileSystemWatcher`) y al cambiar la red, **una carpeta por vez** para no saturar el N4020; sigue desde la bandeja
   con la ventana cerrada. "Dejar de sincronizar" sólo olvida la configuración y el estado, nunca archivos.
   No se permite sincronizar un disco entero, la carpeta de configuración ni carpetas superpuestas.
9. **Modo offline**: sin conexión la carpeta queda "Sin conexión con el servidor" y los archivos locales siguen
   disponibles; al volver la red se sincroniza lo pendiente. No hizo falta cambiar la API del servidor.

## Consecuencias y límites
- El servidor no tiene un listado recursivo: se lista carpeta por carpeta (páginas de 1000). Para carpetas con decenas
  de miles de archivos cada pasada hace muchos pedidos; un endpoint de árbol o de cambios queda para más adelante.
- Transferencias secuenciales: más lento que en paralelo, pero predecible en el N4020.
- Se compara por tamaño y fecha, no por contenido (sin hash local en cada pasada): un cambio que conserve tamaño y fecha
  no se detecta (poco común).
- Android: por ahora sólo "archivos descargados" sin conexión (Fase 07/08); la sincronización de carpetas en el
  teléfono queda pendiente.
- **Pendiente de validación real**: Windows real con Papelera de reciclaje, USB/red (`.kbcloud-trash`), corte de red a
  mitad, archivos abiertos (Office), miles de archivos en KB-SERVER.
