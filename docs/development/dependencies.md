# Dependencias y licencias

Verificadas el 2026-12-13. Todas permisivas, compatibles con distribución propietaria.

## apps/server (Go)
| Módulo | Versión | Licencia | Motivo |
|---|---|---|---|
| modernc.org/sqlite | v1.64.0 | BSD-3-Clause | SQLite sin CGO (ADR-0002) |
| modernc.org/libc, mathutil, memory | v1.80.1 / v1.7.1 / v1.12.1 | BSD-3-Clause | dependencias de sqlite |
| golang.org/x/sys | v0.51.0 | BSD-3-Clause | servicio Windows, Win32, statfs, flock |
| golang.org/x/crypto | v0.61.0 | BSD-3-Clause | Argon2id (Fase 02) |
| golang.org/x/term | v0.49.0 | BSD-3-Clause | lectura de contraseñas sin eco en la CLI |
| github.com/google/uuid | v1.6.0 | BSD-3-Clause | indirecta (sqlite) |
| github.com/dustin/go-humanize | v1.1.0 | MIT | indirecta |
| github.com/mattn/go-isatty | v0.0.24 | MIT | indirecta |
| github.com/ncruces/go-strftime | v1.1.0 | MIT | indirecta |
| github.com/remyoudompheng/bigfft | 2023-01-29 | BSD-3-Clause | indirecta |

## Herramientas (no se distribuyen)
Redocly CLI (MIT) para lint OpenAPI · govulncheck (BSD-3) · gitleaks (MIT) · Syft/anchore sbom-action (Apache-2.0).

El inventario SBOM SPDX se genera en CI en cada ejecución.
