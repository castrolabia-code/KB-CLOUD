# PROJECT_STATUS — KB-CLOUD VALHALLA

> Fuente de continuidad entre sesiones. Actualizar al cerrar cada bloque de trabajo.

**Última actualización:** 2026-12-13
**Fase actual:** 02 (usuarios y autenticación) — núcleo implementado. Próxima: **Fase 03** (asistente, panel web, admin WPF, monitorización).
**Rama de trabajo:** `claude/kind-faraday-u62zmd`

## Completado
- **Fase 00**: monorepo, OpenAPI, i18n, design system, ADR-0001…0010, modelo de amenazas, CI.
- **Fase 01**: motor Go (`apps/server`): servicio Windows, SQLite WAL, identidad TLS, áreas de almacenamiento, diagnóstico.
- **Fase 02**: cuentas, roles, Argon2id, sesiones por dispositivo, refresh rotativo, TOTP + recuperación, limitación de intentos, API `/auth` y `/admin/users|sessions|activity`, CLI `user`.

## CI (GitHub Actions) — resultados observados
- Commit `e8b02b1` (Fases 00–01 + fix): **todos los jobs en verde**, incluido `windows-latest` (tests reales en Windows), govulncheck sin hallazgos, gitleaks sin secretos, SBOM generado.
- Primer commit (`102b84a`): falló en Windows por 2 aserciones de permisos de tests → corregido.

## Pendiente / bloqueado
| Ítem | Motivo |
|---|---|
| Servicio Windows real (SCM, LocalService, ACLs `icacls`, firewall `netsh`) | Requiere prueba manual en la Juana Manso SF20GM7; el CI sólo cubre tests y la CLI. |
| RAM en reposo y tiempo de login en el N4020 | Requiere el equipo físico. |
| Permisos por carpeta / por dispositivo y restricciones de invitado sobre archivos | Dependen del explorador (Fase 04). |
| Vinculación QR/PIN | Fase 08. |
| .NET SDK / Android SDK | No instalados en el entorno de desarrollo (Fases 03, 06, 07). |
| Modelo de licencia definitivo | Decisión de Castro Labs (LICENSE provisional). |

## Resultados locales (2026-12-13, Linux x64)
- `go vet` (linux + windows) OK · `go test -race ./...` 10 paquetes OK.
- Redocly: OpenAPI válido · `check-contracts.mjs`: 32 códigos × 3 idiomas, 71 claves.
- Humo Fase 02: init con admin → servidor → CLI crea usuario con el servidor en marcha → login HTTPS 75 ms → 8 logins concurrentes OK, pico RSS ≈ 95 MB → apagado limpio; 0 errores en el log; la contraseña no aparece en logs ni BD.

## Decisiones técnicas clave
Ver `docs/architecture/adr/`. Resumen: Go 1.26 + SQLite Go puro; archivos en disco / metadatos en SQLite; TLS con huella SPKI fijada; áreas por marcador UUID; códigos de error estables + i18n; tokens opacos (no JWT) con revocación inmediata; Argon2id m=19 MiB con semáforo de 2.

## Problemas detectados y corregidos
- Solapamiento área/datos con `--data-dir` relativo → rutas absolutas + test.
- `build-server.sh` en repos sin commits → corregido.
- Tests de permisos Unix en Windows (CI) → condicionados por SO.
- Política de contraseñas: falso positivo por subcadena del usuario ("ana" en "manzanas") → ahora exige ≥10 caracteres sin el nombre de usuario + test.

## Próximos pasos (Fase 03)
1. Decidir versión de .NET (LTS vigente) e instalar SDK; WPF compila en Linux con `EnableWindowsTargeting`, se ejecuta sólo en Windows.
2. `apps/web` (Svelte + TS + Vite): login, panel de métricas, áreas, usuarios, sesiones, actividad; embebido en el binario con `embed`; estrategia de tokens para navegador (cookie HttpOnly + SameSite=Strict + CSRF) → ADR.
3. Endpoint de primer arranque para el asistente gráfico (sólo si no hay usuarios y sólo desde loopback) o asistente WPF que invoque la CLI.
4. WebSocket de eventos (estado de áreas, métricas).
5. Métricas pendientes: red, E/S de disco (Windows PDH), SMART si accesible.
