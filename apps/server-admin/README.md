# KB-CLOUD Admin — administración de escritorio (WPF, .NET 10)

App de Windows para administrar un servidor KB-CLOUD VALHALLA por la misma API que el panel web.
Se ejecuta como usuario normal (sin elevación): todo pasa por la API autenticada.

## Funciones (Fase 03)
- **Conexión segura:** la primera vez muestra la huella SPKI del servidor para compararla con
  `kbcloud-server identity show`; después sólo acepta ese servidor con esa clave (ADR-0004).
  Si la clave cambia, avisa y no continúa en silencio.
- **Inicio de sesión** con verificación en dos pasos o código de recuperación. "Mantener la sesión" guarda
  el refresh token cifrado con **DPAPI** del usuario de Windows (`%LOCALAPPDATA%\KB-CLOUD\Admin\tokens`).
  `settings.json` sólo guarda servidor, huella y usuario: nunca contraseñas ni tokens.
- **Panel** (métricas reales cada 5 s), **Almacenamiento** (estado, comprobar ahora), **Usuarios**
  (habilitar/deshabilitar), **Dispositivos** (desconectar), **Actividad** (paginada).
- Botón **Abrir panel web** para crear usuarios, restablecer contraseñas, autorizar carpetas, etc.
- Idiomas es/en/pt desde `packages/i18n` (los mismos catálogos que el panel web).

## Asistente de primer arranque (`--setup`)
`KbCloudAdmin.exe --setup` (o el botón en la ventana de conexión) pide elevación UAC y guía la instalación
llamando a `kbcloud-server.exe` de la misma carpeta, en este orden:
0. Copia `kbcloud-server.exe` a `%ProgramFiles%\KB-CLOUD` (la cuenta del servicio no puede leer `Descargas`);
   si ya estaba instalado, detiene el servicio antes de reemplazarlo (actualización).
1. `diagnose --json` (puerto, carpeta de datos, permisos) con cada chequeo traducido.
2. `init --admin-user … --password-stdin` — la contraseña sólo viaja por stdin, nunca por argumentos ni logs.
   Si ya existe una instalación, se conserva (no se reinicializa).
3. `service install` (si no está instalado) → `storage add` (opcional; la carpeta debe existir, nunca se crea)
   → `firewall add --yes` **sólo si marcás la casilla** (perfil privado, subred local) → `service start`.
4. Muestra la URL y la huella para comparar desde otros equipos.

## Compilar
```bash
dotnet build KbCloud.slnx                     # también en Linux (EnableWindowsTargeting)
dotnet publish apps/server-admin/KbCloud.Admin/KbCloud.Admin.csproj -c Release -r win-x64 \
  --self-contained true -p:PublishSingleFile=true -p:IncludeNativeLibrariesForSelfExtract=true \
  -p:EnableCompressionInSingleFile=true -o dist/admin
KbCloudAdmin.exe --self-test                  # Windows: construye todas las ventanas y sale 0/1
```

## Estado de validación
- Compila sin advertencias (advertencias = errores). La lógica de red vive en `packages/dotnet/KbCloud.Client`,
  probada en Linux y Windows contra el servidor Go real.
- `--self-test` corre en el CI de Windows. **Pendiente de validación real:** uso interactivo en la PC del usuario.
- El ejecutable no está firmado digitalmente (SmartScreen puede advertirlo).
