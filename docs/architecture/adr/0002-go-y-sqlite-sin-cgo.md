# ADR-0002 — Go 1.26 y SQLite mediante driver Go puro (sin CGO)

**Estado:** aceptado · **Fecha:** 2026-12-13

## Contexto
El motor debe ser liviano, instalarse en Windows x64 sin dependencias y poder
portarse a Linux. Las versiones actuales de `golang.org/x/sys`, `x/crypto` y
`modernc.org/sqlite` requieren Go ≥ 1.26.

## Decisión
- Go 1.26 (`toolchain go1.26.12`), versión estable con soporte de seguridad.
- `modernc.org/sqlite` (BSD-3-Clause): SQLite traducido a Go. Permite compilación
  cruzada sin CGO ni compilador C, binario único estático.
- Enrutamiento con `net/http.ServeMux` estándar (patrones con método, Go ≥ 1.22): sin framework.
- `golang.org/x/sys/windows/svc` para el servicio.

## Alternativas
`mattn/go-sqlite3` (CGO: complica builds cruzados para Windows); bases externas
(prohibidas por la especificación).

## Consecuencias
Rendimiento de SQLite algo menor que la versión C (aceptable para metadatos).
Medir en hardware de referencia (Fase 13).
