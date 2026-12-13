# ADR-0014 — Explorador de archivos: espacio unificado, permisos por carpeta y papelera

**Estado:** aceptado · **Fecha:** 2026-12-13

## Contexto
La Fase 04 abre los archivos de las áreas autorizadas a los usuarios. Prioridades: conservar los datos
(nada se borra de forma implícita), no escapar de las áreas, funcionar con discos que se desconectan
y no depender de KB-CLOUD para recuperar los archivos.

## Decisión
- **Espacio lógico unificado, sin RAID:** la raíz del explorador lista las áreas a las que el usuario
  tiene acceso, cada una como carpeta (por su nombre). Una ruta lógica es `"<área>/<ruta relativa>"`
  en la API se envía como `area` (UUID) + `path` (relativa, separador `/`). Un archivo vive en una sola
  área; no se reparten archivos entre discos.
- **Permisos por área o carpeta** (`file_grants`): `(área, usuario, ruta, read|write)`, donde la ruta
  vacía es el área entera. Gana la concesión de **prefijo más largo** que cubra la ruta (por
  componentes, sin distinguir mayúsculas en Windows), así se puede dar lectura a un área y escritura
  a una subcarpeta, o al revés. Los administradores tienen acceso total. Sin concesión, el área ni
  siquiera aparece. Los invitados sólo pueden recibir `read`.
- **Acceso al disco:** todas las operaciones pasan por `os.Root` abierto en la raíz del área (ADR-0009)
  y además rechazan cualquier componente que sea enlace simbólico, junction o punto de reanálisis
  (los listados los muestran como no navegables, nunca los siguen). Nombres validados con
  `storage.ValidateName`; Unicode se conserva tal cual.
- **Áreas no disponibles:** antes de cada operación se comprueba el marcador del área; si falta o no
  coincide, la operación se rechaza con `storage.area_unavailable` (nunca se trata como carpeta vacía).
- **Entradas ocultas:** el marcador `.kbcloud-area.json` y la papelera `.kbcloud-trash` no se listan ni
  se pueden tocar por la API de archivos.
- **Papelera por área:** "eliminar" mueve a `<área>/.kbcloud-trash/<id>/item` (renombrado en el mismo
  volumen: instantáneo y sin copia) y escribe `info.json` con la ruta original, para que sea
  recuperable incluso sin la base. **No hay purga automática**: vaciar la papelera es una acción
  explícita de un administrador (definitiva, registrada en la actividad).
- **Conflictos:** al crear, renombrar, mover, copiar o restaurar sobre un nombre existente:
  `fail` (409, por defecto) o `rename` ("nombre (2).ext"). **No existe sobrescritura**: reemplazar
  exige eliminar antes (a la papelera), así ninguna operación destruye datos en silencio.
- **Mover** entre carpetas del mismo área = renombrado atómico. Entre áreas = copia verificada +
  envío del origen a la papelera (el origen nunca se borra antes de terminar la copia).
- **Copias:** escritura a un archivo temporal oculto `.<nombre>.kbtmp-<id>` + `fsync` + renombrado,
  así un corte nunca deja un archivo a medias con el nombre final. Respeta cancelación del cliente.
  Copias grandes en segundo plano llegan con el motor de transferencias (Fase 05).
- **Concurrencia:** las mutaciones toman un candado por área dentro del proceso; los listados no.
- **Descarga:** `GET` con `http.ServeContent` (rangos, `If-Modified-Since`), `Content-Disposition`
  `attachment` siempre (nunca se interpreta el contenido en el origen del panel) y
  `X-Content-Type-Options: nosniff`.

## Consecuencias
- Cambios hechos por fuera de KB-CLOUD (Explorador de Windows, FileBrowser) se ven al instante: el
  disco es la fuente de verdad; no hay índice que sincronizar en esta fase.
- Cuotas por usuario necesitan saber quién escribió qué: se contabilizan con las escrituras que pasan
  por KB-CLOUD (copias ahora, subidas en la Fase 05) mediante reservas atómicas.
- La papelera ocupa espacio en el mismo disco hasta que un administrador la vacía; el panel lo muestra.
