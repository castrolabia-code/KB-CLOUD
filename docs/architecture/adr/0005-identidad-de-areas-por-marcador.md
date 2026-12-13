# ADR-0005 — Identidad persistente de áreas de almacenamiento

**Estado:** aceptado · **Fecha:** 2026-12-13

## Contexto
Las letras de unidad cambian; un disco USB puede desconectarse; otro disco puede
recibir la misma letra. Tratar un disco ausente como vacío puede propagar
eliminaciones (sincronización) o escribir datos en el disco del sistema.

## Decisión
- Al registrar un área se escribe `.kbcloud-area.json` con un UUID en su raíz.
- Estados: `available` (marcador coincide), `unavailable` (ruta ausente),
  `marker_mismatch` (hay carpeta pero no es el área), `disabled`.
- El servidor **nunca crea la raíz de un área**.
- Si el área no está `available`, las operaciones que la usan se pausan (Fase 04+).
- `relocate` actualiza la ruta sólo si el marcador del nuevo destino coincide.
- El GUID de volumen de Windows se guarda como dato informativo.
- Áreas no pueden solaparse entre sí ni con el directorio de datos; rutas
  protegidas del sistema rechazadas.
- "Espacio lógico unificado" (Fase 04) será una capa de asignación sobre áreas,
  con cada archivo completo en un único disco; no es RAID ni redundancia.
