# ADR-0034 — Copias de seguridad del servidor, restauración y migración (Fase 12)

**Estado:** aceptado · 2026-12-19 · se apoya en ADR-0003 (SQLite), ADR-0005 (identidad), ADR-0013 (áreas), ADR-0014 (archivos)

## Contexto
La especificación (§12) pide copias programadas de los archivos, la base de datos, la configuración y la identidad
del servidor; verificación; retención; restauración de archivos sueltos y del servidor completo, incluida la
migración a otra PC con otras letras de unidad; y advertir cuando la copia queda en el mismo disco. El equipo es un
Celeron N4020 con 4 GB de RAM, así que nada puede cargar listas enteras en memoria ni recomprimir todo cada vez.

## Decisión
1. **Instantáneas navegables con enlaces duros.** Cada copia es una carpeta normal
   `<destino>\KB-CLOUD-Backup\server-<id8>\AAAA-MM-DD_HHMMSS` con `server\` (base, configuración, identidad) y
   `files\<área>\…`. Un archivo sin cambios (mismo tamaño y fecha) se **enlaza** a la copia anterior en vez de
   copiarse: cada copia parece completa y se puede abrir con el Explorador, pero solo ocupa lo nuevo. Si el disco no
   admite enlaces (FAT32/exFAT), se copia. No hay formato propio: se puede recuperar a mano aunque KB-CLOUD no exista.
2. **Atomicidad.** Se escribe en `<nombre>.partial` y se renombra al final; las `.partial` que dejó un corte se borran
   al empezar la siguiente. Cada archivo nuevo se copia con SHA-256, `fsync` y su fecha original. Un
   `manifest.jsonl.gz` (ruta, tamaño, fecha, hash) y un `snapshot.json` (informe) acompañan cada copia.
3. **Base de datos** con la API de copia en caliente de SQLite (ya usada por `db backup`) y `quick_check` al verificar.
4. **Identidad sin guardar contraseñas.** La clave privada del servidor se sella para una **clave pública X25519**
   derivada de la contraseña de copias con Argon2id (m = 64 MiB, t = 3, p = 1). El plan guarda solo la sal y la
   clave pública: las copias programadas cifran sin conocer la contraseña, y solo quien la sabe puede descifrar
   (ECIES: X25519 efímera + SHA-256 + AES-256-GCM). Sin contraseña hay que confirmar explícitamente que se deja
   afuera la identidad; entonces se guardan solo el ID y el certificado público, y una restauración genera clave nueva
   (los dispositivos se vinculan de nuevo).
5. **Destino seguro.** Debe ser una carpeta absoluta existente, sin enlaces, fuera del directorio de datos y de toda
   área, que no sea una carpeta del sistema, y donde se pueda escribir (sonda). Una carpeta con copias de **otro**
   servidor se rechaza. Antes de copiar se calcula el espacio necesario (+2 % +64 MiB) y se aborta sin escribir.
6. **Mismo disco físico.** Se averigua el disco físico de cada ruta (Windows: `IOCTL_VOLUME_GET_VOLUME_DISK_EXTENTS`;
   Linux: `/sys/dev/block`). Si coincide con el de un área se advierte en el panel; si no se puede saber, se dice.
   La interfaz recuerda la regla 3-2-1.
7. **Qué se copia.** Las áreas elegidas; nunca las subidas a medio terminar; versiones y papelera solo si se piden;
   nunca enlaces ni archivos especiales (se cuentan como salteados). La caja fuerte va cifrada tal como está.
8. **Programación y retención.** Manual, cada 6/12 h, diaria o semanal a una hora; se conservan las últimas N (1–365).
   Al reiniciar el servicio, una ejecución en curso queda como «interrumpida». Solo corre una tarea a la vez.
9. **Verificación** relee cada archivo contra su SHA-256 y revisa la base; informa dañados y faltantes.
10. **Restaurar archivos** desde el panel siempre a una **carpeta nueva** (nunca sobrescribe), con la cuota del área
    y auditoría (`files.ImportTree`).
11. **Restaurar el servidor completo / migrar** solo por línea de comandos (`kbcloud-server restore`), con el servicio
    detenido y en un directorio de datos **vacío**. Todo se comprueba antes de escribir (esquema compatible, contraseña,
    destinos de áreas absolutos, no protegidos, sin solaparse y vacíos si se copian). `--map ÁREA=CARPETA` cambia la
    ruta de un área (otra letra de unidad). Sin `--copy-files` el área se usa en su lugar si su marcador coincide. Al
    terminar se cierran las sesiones (salvo `--keep-sessions` con identidad restaurada), se quitan las subidas a medio
    hacer y, si no hay identidad, se desactiva el 2FA (sus secretos estaban sellados con la clave anterior). Se deja un
    informe en `logs\restore-*.json`.

## Consecuencias
- La primera copia es completa; las siguientes son rápidas y chicas. Una corrupción silenciosa de un archivo sin
  cambiar de tamaño ni de fecha no se recopia: la verificación periódica la detecta.
- Perder la contraseña de copias = esas copias no restauran la identidad (los archivos sí).
- No hay copia a la nube ni cifrado de los archivos dentro de la copia: para la copia «fuera de casa» del 3-2-1 se
  recomienda un disco que se guarde en otro lugar. Queda como evolución posible.
- Pendiente de validación real: Windows con NTFS y disco USB real (enlaces duros, detección del disco físico,
  desconexión durante la copia) y tiempos en el N4020 con 1–2 TB.
