# PROJECT_STATUS — KB-CLOUD VALHALLA

> Fuente de continuidad entre sesiones. Actualizar al cerrar cada bloque de trabajo.

**Última actualización:** 2026-12-13
**Fase actual:** 01 (motor base) — implementada; pendiente validación en Windows real. Próxima: **Fase 02**.
**Rama de trabajo:** `claude/kind-faraday-u62zmd`

## Completado
- **Fase 00**: monorepo, OpenAPI, i18n, design system, ADR-0001…0009, modelo de amenazas, CI.
- **Fase 01**: motor Go (`apps/server`) — ver CHANGELOG.

## Pendiente / bloqueado
| Ítem | Motivo |
|---|---|
| Ejecución real del servicio Windows (SCM, LocalService, ACLs con `icacls`, firewall con `netsh`) | No hay Windows en el entorno de desarrollo; código compilado y vetado para `windows/amd64`. Requiere prueba manual en la Juana Manso SF20GM7. |
| Primera ejecución del CI | Workflow escrito; resultado aún no observado. |
| `govulncheck` | `vuln.go.dev` bloqueado por la red del entorno de desarrollo; se ejecuta en CI. |
| Medición de RAM en el hardware de referencia | Requiere el equipo físico. |
| .NET SDK / Android SDK | No instalados en el entorno; necesarios desde Fase 03 (WPF) y Fase 07 (Android). WPF puede compilarse en Linux con `EnableWindowsTargeting`, pero sólo ejecutarse en Windows. |
| Modelo de licencia definitivo | Decisión de Castro Labs (LICENSE provisional: todos los derechos reservados). |

## Resultados de compilación y pruebas (2026-12-13, entorno Linux x64)
- `go vet ./...` (linux y `GOOS=windows`): OK.
- `go test -race ./...`: 9 paquetes OK (incluye e2e con TLS real, reinicio y persistencia, instancia única, simulación de desconexión de disco).
- Binarios: `windows/amd64` (PE32+, ~11 MB) y `linux/amd64`, sin CGO.
- Redocly lint del OpenAPI: válido. `check-contracts.mjs`: 20 códigos × 3 idiomas OK.
- Prueba de humo del binario: init → storage add → run → `/health`, `/server/info`, métricas → SIGTERM → apagado limpio → backup verificado.
- RSS en reposo (Linux, 10 s tras inicio, sin carga): **~16 MB**. *No es una medición del hardware de referencia.*

## Decisiones técnicas clave
Ver `docs/architecture/adr/`. Resumen: Go 1.26 + SQLite Go puro (sin CGO); archivos en disco y metadatos en SQLite; confianza TLS por fijación de huella SPKI; áreas identificadas por marcador UUID; códigos de error estables traducidos por el cliente; API admin restringida a loopback hasta Fase 02.

## Problemas detectados y corregidos
- Solapamiento área/datos no detectado con `--data-dir` relativo → corregido (rutas absolutas) + test.
- `build-server.sh` fallaba en repos sin commits → corregido.

## Próximos pasos (Fase 02)
1. Migración `0002`: `users`, `credentials` (Argon2id), `sessions`, `refresh_tokens`, `devices`, `totp`, `recovery_codes`, `login_attempts`.
2. Paquete `auth`: hash Argon2id (parámetros calibrados para N4020), tokens opacos aleatorios almacenados como SHA-256, rotación de refresh, revocación.
3. `init` interactivo / `--admin-user` + contraseña por stdin (nunca por argumento de línea de comandos).
4. Middleware de autenticación + autorización por rol; reemplazar `localOnly` en `/admin`.
5. Rate limiting por IP y por usuario; bloqueo progresivo.
6. TOTP (RFC 6238) con verificación de ventana y anti-reuso; códigos de recuperación hasheados.
7. Actualizar OpenAPI (`securitySchemes`), i18n y tests (incluye acceso horizontal entre usuarios).
