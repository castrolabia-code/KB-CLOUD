<p align="center">
  <img src="packages/design-system/assets/brand/kb-cloud-valhalla-logo.jpg" alt="KB-CLOUD VALHALLA" width="320">
</p>

# KB-CLOUD VALHALLA — by Castro Labs

Ecosistema de nube privada: tu infraestructura, tu almacenamiento, tus datos.
Sin suscripciones obligatorias, sin telemetría invasiva, sin dependencias
comerciales para el funcionamiento básico.

| Producto | Tecnología | Estado |
|---|---|---|
| **KB-CLOUD SERVER** (motor + servicio Windows) | Go, SQLite WAL | 🟡 Fase 01 implementada — motor base, sin usuarios todavía |
| Panel web / administración | Svelte + TypeScript | ⚪ Fase 03 |
| Administración de escritorio | C# / WPF | ⚪ Fase 03 |
| **KB-CLOUD WINDOWS** (cliente) | C# / WPF | ⚪ Fase 06 |
| **KB-CLOUD ANDROID** | Kotlin / Jetpack Compose | ⚪ Fase 07 |

> ⚠️ **Estado actual: desarrollo temprano. No apto para uso con datos reales.**
> Todavía no existe autenticación de usuarios (Fase 02): la API administrativa
> sólo responde a conexiones desde el propio servidor (loopback).
> Ver [PROJECT_STATUS.md](PROJECT_STATUS.md).

## Estructura

```
apps/server         Motor Go: servicio Windows, API HTTPS, SQLite, almacenamiento
apps/server-admin   Administración de escritorio (WPF)            — Fase 03
apps/web            Cliente web y panel de administración (Svelte) — Fase 03
apps/windows        Cliente Windows (WPF)                          — Fase 06
apps/android        App Android (Compose)                          — Fase 07
packages/api-contracts  Contrato OpenAPI único
packages/design-system  Tokens de diseño, logo y emblema vectorial
packages/i18n           Traducciones centralizadas es / en / pt
docs/               Arquitectura, ADRs, seguridad, desarrollo, despliegue, guías
installers/windows  Instaladores Inno Setup                        — Fase 14
scripts/            Compilación y verificación de contratos
tests/              Integración, e2e, seguridad y rendimiento
```

## Inicio rápido (desarrollo)

Requisitos: Go 1.26+ (el `toolchain` de `go.mod` lo descarga automáticamente), Node 22 para los verificadores.

```bash
cd apps/server
go test ./...
go run ./cmd/kbcloud-server diagnose --data-dir ./devdata
go run ./cmd/kbcloud-server init --data-dir ./devdata --name "Mi servidor" --port 8443
go run ./cmd/kbcloud-server storage add --data-dir ./devdata --name "Nube" --path /ruta/absoluta --kind folder
go run ./cmd/kbcloud-server run --data-dir ./devdata
```

En Windows (consola como Administrador), con el ejecutable compilado:

```powershell
kbcloud-server.exe diagnose
kbcloud-server.exe init --name "Juana Manso" --port 8443
kbcloud-server.exe storage add --name "Nube Castro" --path "D:\Nube Castro" --kind external_hdd
kbcloud-server.exe service install
kbcloud-server.exe service start
```

Guía completa: [docs/user-guides/server-cli.md](docs/user-guides/server-cli.md).

## Documentación

- [Arquitectura](docs/architecture/overview.md) y [decisiones (ADR)](docs/architecture/adr/)
- [Modelo de amenazas](docs/security/threat-model.md) · [Política de seguridad](SECURITY.md)
- [Entorno de desarrollo](docs/development/setup.md) · [Pruebas](docs/development/testing.md) · [Rendimiento](docs/development/performance.md)
- [Hoja de ruta y criterios de aceptación](ROADMAP.md) · [Estado](PROJECT_STATUS.md) · [Cambios](CHANGELOG.md)

## Licencia

Propietaria — © Castro Labs. Ver [LICENSE](LICENSE) y [licencias de terceros](docs/development/dependencies.md).
