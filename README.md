<p align="center">
  <img src="packages/design-system/assets/brand/kb-cloud-valhalla-logo.jpg" alt="KB-CLOUD VALHALLA" width="320">
</p>

# KB-CLOUD VALHALLA — by Castro Labs

Ecosistema de nube privada: tu infraestructura, tu almacenamiento, tus datos.
Sin suscripciones obligatorias, sin telemetría invasiva, sin dependencias
comerciales para el funcionamiento básico.

| Producto | Tecnología | Estado |
|---|---|---|
| **KB-CLOUD SERVER** (motor + servicio Windows) | Go, SQLite WAL | 🟡 Fases 01–02 implementadas — motor, usuarios, sesiones, 2FA |
| Panel web de administración (embebido) | Svelte 5 + TypeScript | 🟡 Fase 03 — panel funcional |
| Administración de escritorio | C# / WPF | ⚪ Fase 03 |
| **KB-CLOUD WINDOWS** (cliente) | C# / WPF | ⚪ Fase 06 |
| **KB-CLOUD ANDROID** | Kotlin / Jetpack Compose | ⚪ Fase 07 |

> ⚠️ **Estado actual: desarrollo temprano. No apto para uso con datos reales.**
> Todavía no hay explorador ni transferencia de archivos (Fases 04–05).
> Ver [PROJECT_STATUS.md](PROJECT_STATUS.md).

## Estructura

```
apps/server         Motor Go: servicio Windows, API HTTPS, SQLite, almacenamiento
apps/server-admin   Administración de escritorio (WPF)            — Fase 03
apps/web            Panel web (Svelte), embebido en el servidor    — Fase 03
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

Requisitos: Go 1.26+ (el `toolchain` de `go.mod` lo descarga automáticamente), Node 22.12+ para el panel web y los verificadores.

```bash
(cd apps/web && npm ci && npm run build)   # panel web embebido (opcional para la API)
cd apps/server
go test ./...
go run ./cmd/kbcloud-server diagnose --data-dir ./devdata
go run ./cmd/kbcloud-server init --data-dir ./devdata --name "Mi servidor" --port 8443 --admin-user admin
go run ./cmd/kbcloud-server storage add --data-dir ./devdata --name "Nube" --path /ruta/absoluta --kind folder
go run ./cmd/kbcloud-server run --data-dir ./devdata
# panel: https://127.0.0.1:8443/
```

En Windows (consola como Administrador), con el ejecutable compilado:

```powershell
kbcloud-server.exe diagnose
kbcloud-server.exe init --name "Juana Manso" --port 8443 --admin-user castro
kbcloud-server.exe service install
kbcloud-server.exe storage add --name "Nube Castro" --path "D:\Nube Castro" --kind external_hdd
kbcloud-server.exe service start
```

Guías: [consola](docs/user-guides/server-cli.md) · [panel web](docs/user-guides/panel-web.md).

## Documentación

- [Arquitectura](docs/architecture/overview.md) y [decisiones (ADR)](docs/architecture/adr/)
- [Modelo de amenazas](docs/security/threat-model.md) · [Política de seguridad](SECURITY.md)
- [Entorno de desarrollo](docs/development/setup.md) · [Pruebas](docs/development/testing.md) · [Rendimiento](docs/development/performance.md)
- [Hoja de ruta y criterios de aceptación](ROADMAP.md) · [Estado](PROJECT_STATUS.md) · [Cambios](CHANGELOG.md)

## Licencia

Código abierto bajo [Apache 2.0](LICENSE) — © 2026 Castro Labs. El nombre y el logo son marcas de Castro Labs: ver [TRADEMARKS.md](TRADEMARKS.md). [Licencias de terceros](docs/development/dependencies.md).
