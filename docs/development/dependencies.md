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
| golang.org/x/image | v0.49.0 | BSD-3-Clause | miniaturas: escalado de calidad (`draw.BiLinear`) y lectura de WebP (Fase 10, ADR-0024). Mantenido por el equipo de Go; sin CGO |
| go.yaml.in/yaml/v3 | v3.0.6 | MIT + Apache-2.0 | leer el `config.yaml` de FileBrowser Quantum para importarlo (Fase 12, ADR-0035). Mantenido por la organización YAML (sucesor de gopkg.in/yaml.v3); sin dependencias; limita la expansión de alias |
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
| Microsoft.Windows.CsWin32 | 0.3.382 | MIT | **sólo en compilación** (`developmentDependency`, `PrivateAssets=all`): genera las declaraciones P/Invoke de la API Cloud Files (`cldapi.dll`) para la unidad virtual (Fase 13, ADR-0037) a partir de los metadatos oficiales de Microsoft, en lugar de escribirlas a mano. Mantenido por Microsoft (github.com/microsoft/CsWin32). No se distribuye nada: el código generado queda dentro de `KbCloud.CloudFiles.dll` |
| Microsoft.Windows.SDK.Win32Metadata / WDK.Win32Metadata / SDK.Win32Docs | 71.0.45-preview / 0.13.25-experimental / 0.1.42-alpha | Términos del Windows SDK (Microsoft) | arrastradas por CsWin32, **sólo en compilación**: son los metadatos y la documentación de las API de Windows que lee el generador; no se incluyen en ningún entregable |

## apps/android (Kotlin)
Versiones centralizadas en `apps/android/gradle/libs.versions.toml`, verificadas contra Maven Central / Google Maven el 2026-12-13.
Se compila con el **Android SDK** (plataforma 37.2, build-tools 36.1): su licencia ("Android Software Development Kit License Agreement")
se acepta en la máquina de compilación con `sdkmanager --licenses`; el SDK no se incluye en el repositorio ni en el APK.
Gradle 9.9.4 (Apache-2.0) mediante el wrapper; el wrapper se valida en CI.

| Biblioteca | Versión | Licencia | Motivo |
|---|---|---|---|
| Android Gradle Plugin (Kotlin integrado) | 9.5.3 | Apache-2.0 | compilación del APK |
| Kotlin (compilador, plugins Compose y serialization) | 2.5.0 | Apache-2.0 | lenguaje |
| AndroidX core-ktx / activity-compose / lifecycle | 1.19.1 / 1.13.0 / 2.11.1 | Apache-2.0 | base de la app |
| Jetpack Compose (BOM) + Material 3 | 2026.12.00 | Apache-2.0 | interfaz |
| WorkManager | 2.12.0 | Apache-2.0 | transferencias en segundo plano, reanudables, con notificación |
| OkHttp (+ Okio) | 5.5.1 | Apache-2.0 | HTTP/TLS con anclaje SPKI propio (ADR-0004), Range, subida por partes |
| kotlinx.serialization-json | 1.13.0 | Apache-2.0 | JSON del contrato |
| kotlinx.coroutines-android | 1.11.0 | Apache-2.0 | trabajo fuera del hilo principal |
| JUnit 4 | 4.13.2 | EPL-1.0 | sólo pruebas |
| Robolectric | 4.18.1 | MIT | sólo pruebas: pantallas reales en la JVM, con capturas |
| Compose ui-test / work-testing | BOM / 2.12.0 | Apache-2.0 | sólo pruebas |

## Instalador de Windows (packages/installer/windows)
| Herramienta | Versión | Licencia | Motivo |
|---|---|---|---|
| NSIS (makensis) | 3.09 (paquete `nsis` de Ubuntu; en Windows, el instalador oficial) | zlib/libpng (plugins y stub incluidos en el instalador generado, sin obligación de aviso) | arma `KB-CLOUD-VALHALLA-<versión>-Setup-x64.exe`; sólo se usan los plugins que trae NSIS (nsExec, MUI2, LogicLib, Sections) |
| .NET 10 Desktop Runtime | 10.x (lo descarga el instalador de `https://aka.ms/dotnet/10.0/windowsdesktop-runtime-win-x64.exe`, el mismo enlace oficial que usa `dotnet-install.ps1`) | MIT | lo necesitan `KbCloud.exe` y `KbCloudAdmin.exe`; se descarga sólo si falta y sólo se ejecuta si su firma Authenticode es válida y de Microsoft. La variante `OFFLINE=1` lo incluye (≈55 MB) |

## Herramientas (no se distribuyen)
Redocly CLI (MIT) para lint OpenAPI · govulncheck (BSD-3) · gitleaks (MIT) · Syft/anchore sbom-action (Apache-2.0).

El inventario SBOM SPDX se genera en CI en cada ejecución.
