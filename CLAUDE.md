# CLAUDE.md — instrucciones para agentes que trabajen en KB-CLOUD

Leé **PROJECT_STATUS.md** primero: indica la fase actual, lo pendiente y los próximos pasos.
No re-analices todo el repositorio si PROJECT_STATUS y los ADR están vigentes.

## Reglas del proyecto
- Especificación maestra: prioridades → seguridad y conservación de datos > funcionamiento real > estabilidad > rendimiento > facilidad de uso > estética > escalabilidad > extras.
- Nada simulado presentado como real. Métricas no disponibles = `null`. Pruebas que requieren hardware físico → "pendiente de validación real".
- No inventar APIs ni dependencias: verificar en el módulo descargado o documentación antes de usar.
- Toda dependencia nueva: registrar licencia, mantenimiento y motivo en `docs/development/dependencies.md`.
- Cada cambio de API: actualizar `packages/api-contracts/openapi.yaml` + `packages/i18n/locales/*` en el mismo commit. `ErrorCode` nunca se renombra.
- Textos de interfaz: siempre claves i18n, nunca literales.
- Nunca borrar datos del usuario implícitamente; nunca crear la raíz de un área de almacenamiento.
- Operaciones de archivos dentro de áreas: `storage.Resolve` + `os.Root`.
- No exponer a Internet, no tocar routers, no desactivar firewall.
- Commits pequeños y descriptivos; mantener el repo compilable y los tests en verde.

## Comandos
```bash
cd apps/server && gofmt -l . && go vet ./... && GOOS=windows go vet ./... && go test -race ./...
node scripts/check-contracts.mjs
cd apps/web && npm ci && npm run check && npm run build   # panel → apps/server/internal/webui/dist
KBCLOUD_SERVER_BIN=/ruta/kbcloud-server dotnet test --solution KbCloud.slnx   # .NET: cliente + WPF (compila en Linux)
npx --yes @redocly/cli@2 lint --config packages/api-contracts/redocly.yaml packages/api-contracts/openapi.yaml
bash scripts/build-server.sh
```

## Mapa del motor (`apps/server/internal`)
`config` (config.json) · `events` (eventos en vivo, SSE) · `db` (SQLite WAL, migraciones en `db/migrations/NNNN_*.sql`) · `identity` (clave/cert/huella) ·
`auth` (usuarios, Argon2id, sesiones, TOTP, throttle) · `storage` (áreas + rutas seguras) · `httpapi` (rutas y middleware) · `server` (ciclo de vida) · `winsvc` (SCM, ACL, firewall) ·
`webui` (panel embebido, build de `apps/web`) · `files` (explorador, subidas, galería) · `thumbs` (miniaturas) · `albums` (álbumes familiares) · `diag` · `system` (métricas) · `audit` · `logging` · `lock` · `apierr` · `buildinfo`.
