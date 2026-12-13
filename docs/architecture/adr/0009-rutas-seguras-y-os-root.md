# ADR-0009 — Rutas seguras: validación + rechazo de enlaces + os.Root

**Estado:** aceptado · **Fecha:** 2026-12-13

1. `storage.CleanRelative`: separadores `/` y `\`; rechaza `..`, `.`, UNC,
   unidades, `:` (ADS), NUL y control, `<>"|?*`, nombres reservados de Windows
   (`CON`, `COM1`, `LPT¹`…, también con extensión), punto/espacio final, >255 bytes,
   >128 niveles. Unicode se preserva sin normalizar.
2. `storage.Resolve`: rechaza cualquier componente existente que sea symlink,
   junction o punto de reanálisis. Desde Go 1.23 las junctions no se reportan
   como `ModeSymlink`, por eso en Windows se consulta
   `FILE_ATTRIBUTE_REPARSE_POINT` directamente.
3. Las operaciones de archivo (Fase 04) se harán a través de `os.Root`
   (Go ≥ 1.24), que impide escapar del directorio aun ante carreras TOCTOU.
