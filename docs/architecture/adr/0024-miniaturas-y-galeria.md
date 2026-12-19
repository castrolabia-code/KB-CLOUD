# ADR-0024 — Miniaturas en el servidor y galería (Fase 10)

**Estado:** aceptado · 2026-12-19 · se apoya en ADR-0014 (archivos y permisos) y ADR-0023 (backup de fotos)

## Contexto
La especificación (§15) pide ver las fotos y videos respaldados como galería: miniaturas, orden por fecha, búsqueda,
visor, desde el panel web y desde el teléfono, sin inteligencia artificial ni reconocimiento facial y sin reproductor de
video integrado. El servidor de referencia es un Celeron N4020 con 4 GB de RAM: generar miniaturas no puede tumbarlo
y una carpeta enorme no puede dejarlo sin memoria.

## Decisión
1. **Miniaturas bajo demanda en el servidor** (`GET /api/v1/files/thumbnail?area&path&size`), sólo en dos tamaños:
   256 px (grilla) y 1024 px (visor). Siempre JPEG, nunca se agrandan, se respeta la orientación EXIF y la
   transparencia queda sobre fondo blanco. Formatos: JPEG, PNG, GIF (primer cuadro) y WebP, con la biblioteca estándar
   de Go y `golang.org/x/image` (BSD-3; sin cgo ni programas externos).
2. **Límites**: se rechaza (415 `file.no_preview`) una imagen de más de 50 megapíxeles o más de 64 MB, leyendo sólo
   la cabecera antes de decodificar. Como mucho la mitad de los núcleos generan miniaturas a la vez; si el cliente se
   va, la espera se cancela. HEIC, RAW, TIFF, BMP y los videos **no tienen miniatura** (se muestra un recuadro con el
   nombre o "Video"); no se agregan decodificadores externos ni ffmpeg en esta versión.
3. **Caché en disco** en `datos/cache/thumbs` (nunca dentro de las áreas del usuario, que no se tocan), con clave
   SHA-256 de (área, ruta, tamaño, tamaño del archivo, fecha de modificación): si la foto cambia, la miniatura vieja deja
   de usarse. Tope de 512 MB; al pasarlo se borran las menos usadas hasta el 80 %. Se escribe a un temporal y se
   renombra, así un corte nunca deja una miniatura a medias. La respuesta lleva ETag y `Cache-Control: private`.
4. **Permisos**: la miniatura pasa por el mismo `Files.Open` que la descarga (lectura en esa ruta, enlaces bloqueados);
   sin permiso responde 404 como el resto de la API. No se expone ninguna ruta del disco.
5. **Listado de fotos y videos** (`GET /api/v1/files/media?area&path&offset&limit`): recorre la carpeta y sus
   subcarpetas (sin seguir enlaces, sin entrar a la papelera ni a temporales), devuelve imágenes y videos por extensión,
   del más nuevo al más viejo por fecha de modificación (la que conserva el backup), paginado. Corta en 50 000 elementos
   (`truncated`) para acotar memoria. **Sin índice ni base de datos** por ahora: se recorre en cada consulta; un índice
   queda para cuando haga falta por rendimiento real.
6. **Clientes**: panel web (botón "Galería" en Archivos) y app Android (fila "Galería" en cada carpeta), ambos con
   grilla agrupada por mes, visor con anterior/siguiente, descargar y "abrir su carpeta". Los videos se descargan y se
   abren con la app del sistema. Android guarda las miniaturas sólo en memoria (1/8 del heap) y pide 4 a la vez.

## Consecuencias
- La primera apertura de una carpeta con miles de fotos genera miniaturas de a poco (las de la parte visible, porque
  la grilla las pide en forma diferida); las siguientes salen de la caché.
- Fotos del iPhone en HEIC se ven sin miniatura hasta que se agregue un decodificador (dependencia nueva a evaluar).
- Favoritos, búsqueda por fecha y álbumes familiares quedan para el siguiente paso de la fase.
- Pendiente de validación real: tiempos y consumo en el Celeron N4020 con una biblioteca grande.
