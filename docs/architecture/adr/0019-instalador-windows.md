# ADR-0019 — Instalador de Windows (NSIS)

**Estado:** aceptado · 2026-12-15

## Contexto
El usuario pidió poder instalar KB-CLOUD "en cualquier computadora". Hasta ahora se entregaban ZIP con los
ejecutables. Además, los archivos grandes (≈55 MB) no se podían descargar desde su medio habitual.

## Decisión
- **NSIS 3** (`packages/installer/windows/kbcloud.nsi`, armado por `scripts/build-installer.sh`). Compila en Linux
  (CI y este entorno) y en Windows; licencia zlib; sin dependencias nuevas en tiempo de ejecución.
- Un solo instalador con componentes: **KB-CLOUD** (cliente, siempre), acceso directo en el escritorio (opcional) y
  **Servidor** (motor + app de administración, opcional; se preselecciona si ya estaba instalado).
- **Runtime .NET:** las apps WPF se publican dependientes del framework. Si falta
  `Microsoft.WindowsDesktop.App 10.*`, el instalador descarga el runtime del enlace oficial
  `https://aka.ms/dotnet/10.0/windowsdesktop-runtime-win-x64.exe` (el que usa `dotnet-install.ps1`), comprueba con
  `Get-AuthenticodeSignature` que la firma sea válida y de Microsoft Corporation, y sólo entonces lo instala en
  silencio. Si la firma no es válida, borra el archivo y aborta. Variante `OFFLINE=1`: runtime incluido (≈55 MB).
- Se instala en `Program Files\KB-CLOUD` (requiere administrador). La app se abre al final **sin** elevación
  (a través de `explorer.exe`).
- **Desinstalación conservadora:** detiene y da de baja el servicio, quita la regla de firewall propia y borra sólo los
  archivos que instaló (lista generada en el build). Nunca borra `ProgramData\KB-CLOUD`, áreas de almacenamiento, la
  base de datos ni datos de usuario; tampoco toca FileBrowser.
- Textos del instalador desde `packages/i18n` (`installer.*`), español/inglés/portugués.

## Consecuencias
- Instalador ≈6 MB; requiere Internet la primera vez en PCs sin .NET 10 (avisado en la guía).
- **Sin firma de código** (no hay certificado): SmartScreen advierte; se documenta y no se afirma lo contrario.
- No se ejecutó todavía en un Windows real: pendiente de validación (descarga del runtime, alta del servicio,
  actualización encima y desinstalación).
