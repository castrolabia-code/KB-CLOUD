# ADR-0028 — Búsqueda avanzada y duplicados (Fase 11)

**Estado:** aceptado · 2026-12-19 · se apoya en ADR-0014 (archivos y permisos) y ADR-0027 (papelera)

## Contexto
La especificación pide un buscador por nombre, extensión, fecha, tamaño, tipo y ubicación, con índice de contenido
opcional y desactivable (§12.4), y un detector de duplicados que compare primero tamaño y luego hash, agrupe, deje
revisar y **nunca borre por coincidencia de nombre** (§12.3). El servidor real es un Celeron N4020 con 4 GB.

## Decisión
### Búsqueda (`GET /api/v1/files/search`)
1. **Sin índice: recorre la carpeta en vivo**. Los resultados nunca quedan desactualizados, no se copia ningún dato
   de archivos privados a la base de datos y no hay nada que mantener. Para que una búsqueda no trabe el servidor:
   máximo 500 000 entradas recorridas, 1000 resultados (los más recientes) y 60 s; si se corta, la respuesta lo dice
   (`truncated`) y se pide achicar la carpeta.
2. Filtros: texto en el nombre (o patrón con `*`/`?`), extensiones, tipo (fotos, videos, audio, documentos,
   comprimidos, carpetas), tamaño mínimo/máximo y rango de fechas de modificación. **No se busca dentro del
   contenido** (ni OCR ni IA): el índice de contenido queda para más adelante y, si se hace, será opcional y apagado
   por defecto.
3. Mismos permisos que listar: hace falta lectura sobre la carpeta; los enlaces no se siguen; la papelera, las
   subidas parciales y el marcador del área no aparecen.

### Duplicados (`POST/GET/DELETE /api/v1/files/duplicates`)
1. **Tamaño → hash de los primeros 64 KiB → SHA-256 completo**. El nombre no interviene. Un archivo que cambió de
   tamaño durante la búsqueda se descarta. Archivos vacíos y menores al mínimo elegido se ignoran.
2. **En segundo plano**, con progreso (bytes comparados / total) y cancelación; **una búsqueda por vez en todo el
   servidor** (el disco y la CPU son chicos; la segunda recibe 409). Cada usuario ve sólo la suya; el resultado
   queda en memoria 24 h (no sobrevive a un reinicio: queda viejo enseguida y se rehace fácil).
3. **Nunca se borra nada automáticamente.** El panel deja marcar copias (con un atajo "todas menos la más antigua")
   y siempre exige que quede al menos una por grupo; lo marcado va **a la papelera**, de donde se puede restaurar, y
   pide confirmación con la cantidad y el espacio.

## Consecuencias
- En carpetas enormes la búsqueda en vivo es más lenta que un índice; se acepta a cambio de exactitud y de no
  duplicar metadatos privados. Un índice SQLite FTS de nombres puede agregarse después sin cambiar la API.
- Pendiente: búsquedas de duplicados programadas, y búsqueda/duplicados en las apps Windows y Android.
