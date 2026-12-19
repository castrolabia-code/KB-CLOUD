# ADR-0029 — Crear y extraer ZIP de forma segura (Fase 11)

**Estado:** aceptado · 2026-12-19 · se apoya en ADR-0014 (archivos), ADR-0015 (cuotas y reservas)

## Contexto
La especificación (§12.5) pide crear y extraer ZIP con progreso, cancelación, control de rutas y de tamaños
descomprimidos y recursos. Un ZIP es entrada no confiable: puede traer rutas como `../../Windows/...` (zip slip),
enlaces simbólicos, encabezados que mienten sobre el tamaño o bombas de descompresión.

## Decisión
1. **Sólo la biblioteca estándar `archive/zip`** (Store y Deflate). ZIP con contraseña o con otros métodos de
   compresión se rechazan (`archive.invalid`); no hay dependencias nuevas.
2. **Nunca se reemplaza ni se mezcla nada**: el ZIP nuevo va junto a lo comprimido como `nombre.zip` o
   `nombre (2).zip`; la extracción crea una carpeta nueva junto al ZIP (`nombre`, `nombre (2)`…).
3. **Escritura atómica**: todo se escribe en un archivo o carpeta oculto temporal (`.nombre.kbtmp-…`) y sólo se
   publica con su nombre al terminar bien (bajo el bloqueo del área, comprobando que el nombre siga libre). Si falla o
   se cancela, se borra sólo ese temporal propio.
4. **Extracción defensiva**:
   - Antes de escribir nada se revisan todas las entradas: una ruta absoluta, con unidad (`C:`) o con `..` hace que
     **todo** el ZIP se rechace (`archive.unsafe`).
   - Los nombres que no son válidos en Windows (`:`, `?`…), los repetidos y los **enlaces simbólicos se omiten** y se
     informan como omitidos; nunca se crean enlaces.
   - Todas las escrituras pasan por un `os.Root` abierto en la carpeta temporal: ninguna entrada puede salir de ella.
   - Límites: 100 000 entradas, 256 GiB descomprimidos, y una entrada que se infla más de 1000 veces por encima de
     64 MiB se trata como bomba. Nunca se escribe más de lo que declara el encabezado (la biblioteca también lo
     verifica). El espacio declarado se **reserva** antes (cuotas y disco, ADR-0015).
   - Los archivos se crean sin permisos de ejecución y nunca se ejecutan.
5. **En segundo plano**, con progreso por bytes y cancelación (`/files/zip`, `/files/unzip`, `/files/archive-job`);
   **una operación por vez en el servidor** (Celeron, disco compartido). Cada usuario ve sólo la suya.
6. Permisos: lectura sobre lo que se comprime y escritura donde se crea el resultado; auditoría `file.zip` y
   `file.unzip`. Los enlaces dentro de carpetas no se comprimen.

## Consecuencias
- No se pueden abrir ZIP cifrados ni RAR/7z; el usuario debe descargarlos y abrirlos en su equipo.
- La extracción siempre crea una carpeta nueva (puede quedar una carpeta de más si el ZIP ya tenía una carpeta raíz).
