# ADR-0027 — Política de la papelera (Fase 11)

**Estado:** aceptado · 2026-12-19 · amplía ADR-0014 (archivos, permisos y papelera)

## Contexto
La especificación (§12.1) pide retención configurable, restauración individual y múltiple, espacio ocupado visible,
vaciado autorizado, limpieza automática por política y confirmación antes de borrar para siempre. Hasta ahora la
papelera nunca borraba nada sola y el tamaño de las carpetas en la papelera no se conocía.

## Decisión
1. **Retención en `config.json` (`trash.retentionDays`)**, 0–3650 días. **El valor por defecto es 0 = nunca se borra
   nada automáticamente** (prioridad: conservación de datos). Sólo un administrador puede cambiarla
   (`GET/PUT /api/v1/admin/files/trash-policy`); cada cambio queda en la auditoría (`trash.policy_set`).
2. **Limpieza automática** dentro de la tarea de mantenimiento existente (cada 6 h): borra los elementos cuyo
   `deleted_at` es anterior a la retención. Las áreas no disponibles se saltean (una unidad ausente no es una papelera
   vacía) y cada borrado pasa por el mismo camino auditado que el borrado manual, con el actor `system`.
3. **Vaciar papelera** (`DELETE /api/v1/files/trash[?area=]`): sólo administradores, con confirmación en la interfaz;
   devuelve cuántos elementos se borraron y cuántos bytes se liberaron.
4. **Tamaño de carpetas**: al enviar una carpeta a la papelera se mide su contenido (sin seguir enlaces), así el espacio
   ocupado mostrado incluye carpetas. Elementos viejos sin tamaño se muestran sin él (no se inventa).
5. **Restauración múltiple** en el panel: restaura uno por uno; si el nombre ya existe se conservan ambos (nunca se
   reemplaza) y los fallos se informan por elemento.
6. La lista de la papelera incluye `retentionDays` para que cualquier usuario sepa si sus elementos vencen.

## Consecuencias
- Activar la retención borra datos para siempre sin preguntar al vencer el plazo: por eso es opt-in y sólo admin.
- La papelera vive en el mismo disco que los datos: no es una copia de seguridad.
