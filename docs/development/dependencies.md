# Dependencias y licencias

Verificadas el 2026-12-13. Todas permisivas (BSD/MIT/Apache-2.0), compatibles con la licencia del proyecto (Apache-2.0).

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

## apps/web (sólo en compilación; se embebe el resultado)
El bundle contiene JS/CSS propio + el runtime de Svelte + `uqr` (codificador QR).
`npm audit`: 0 vulnerabilidades (2026-12-13).

| Paquete | Versión | Licencia | Motivo |
|---|---|---|---|
| svelte | 5.61.0 | MIT | UI reactiva compilada, runtime pequeño (~36 KB gzip el bundle completo) |
| vite | 8.4.2 | MIT | empaquetado y compilación |
| @sveltejs/vite-plugin-svelte | 7.3.3 | MIT | integración Svelte–Vite |
| typescript | 6.0.3 | Apache-2.0 | tipado; 7.0 aún no es compatible con svelte-check 4.8 |
| svelte-check | 4.8.0 | MIT | verificación de tipos y accesibilidad en CI |
| @tsconfig/svelte | 5.0.9 | MIT | configuración base de TypeScript |
| uqr | 0.1.3 | MIT | codificador QR sin dependencias (unjs); sólo `encode()`, el SVG lo dibuja el panel. Se incluye en el bundle (QR del secreto TOTP) |

## .NET (packages/dotnet, apps/server-admin)
SDK .NET 10 LTS (10.0.116, paquete `dotnet-sdk-10.0` de Ubuntu; MIT). Versiones centralizadas en `Directory.Packages.props`.
La biblioteca `KbCloud.Client` y la app WPF usan **sólo el framework** (System.Net.Http, System.Text.Json con generación de código, DPAPI de WindowsDesktop): ninguna dependencia de NuGet en ejecución.

| Paquete | Versión | Licencia | Uso |
|---|---|---|---|
| xunit.v3 | 4.0.4 | Apache-2.0 | sólo pruebas (Microsoft.Testing.Platform, `global.json`) |

## Herramientas (no se distribuyen)
Redocly CLI (MIT) para lint OpenAPI · govulncheck (BSD-3) · gitleaks (MIT) · Syft/anchore sbom-action (Apache-2.0).

El inventario SBOM SPDX se genera en CI en cada ejecución.
