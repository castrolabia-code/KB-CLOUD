# Arquitectura — KB-CLOUD VALHALLA

## Vista general

```
 ┌──────────────┐  ┌──────────────┐  ┌──────────────┐  ┌───────────────┐
 │ KB CLOUD     │  │ KB CLOUD     │  │ Navegador    │  │ Admin WPF /   │
 │ WINDOWS (WPF)│  │ ANDROID      │  │ (cliente web)│  │ Integraciones │
 └──────┬───────┘  └──────┬───────┘  └──────┬───────┘  └──────┬────────┘
        │ HTTPS + huella SPKI fijada   (REST /api/v1 + eventos SSE, ADR-0013)
        └─────────────────┴────────┬────────┴─────────────────┘
                                   ▼
 ┌─────────────────────────── kbcloud-server (Go) ───────────────────────────┐
 │ httpapi: middleware (request-id, recover, headers, body limit, CSRF)      │
 │          handlers ── apierr (códigos estables)                            │
 │ ─────────────────────────────────────────────────────────────────────────│
 │ storage (áreas, rutas seguras) │ auth* │ files* │ transfers* │ sync* …    │
 │ audit │ identity (TLS) │ system (métricas) │ diag                         │
 │ ─────────────────────────────────────────────────────────────────────────│
 │ db: SQLite WAL (metadatos)          │  Sistema de archivos (contenido)    │
 └──────────────────────────────┬──────┴──────────────┬──────────────────────┘
          winsvc (SCM, LocalService + SID de servicio) │  Áreas: SSD interno,
                                                       │  HDD/SSD/USB externos
                                                         (* = fases futuras)
```

## Principios
1. **Motor separado de las interfaces.** El servicio funciona sin sesión de
   usuario; cerrar un panel nunca lo detiene.
2. **Metadatos en SQLite, contenido en el sistema de archivos** (ADR-0003).
3. **Una sola API** para todos los clientes y la administración (ADR-0001).
4. **Autorización en el servidor** para cada operación; los clientes no son de confianza.
5. **Fallar de forma segura con los datos:** disco ausente ⇒ área `unavailable`
   y operaciones pausadas, nunca "carpeta vacía" (ADR-0005).
6. **Recursos acotados:** streaming, pools pequeños, perfiles Eco/Equilibrado/Rendimiento.

## Directorio de datos (`%ProgramData%\KB-CLOUD` por defecto)
```
config.json        configuración (sin secretos), escritura atómica
server.lock        bloqueo de instancia única (liberado por el SO si el proceso muere)
db/kbcloud.db      SQLite WAL (+ -wal, -shm)
identity/          server.key (0600 / ACL), server.crt, server-id
logs/server.log    JSON rotativo con redacción de secretos
backups/           copias de la base (db backup)
```
En Windows, `init`/`service install` restringen la carpeta a SYSTEM,
Administradores y `NT SERVICE\KBCloudServer` usando SIDs (funciona en Windows en español).

## Ciclo de vida del motor
`lock` → `config.Load` → log → `db.Open` (WAL) → `quick_check` → migraciones →
identidad (crea/renueva cert) → verificación de áreas → HTTPS (TLS ≥ 1.2) →
tareas de fondo (métricas 5 s, áreas 30 s, mantenimiento 6 h) →
señal de parada → `Shutdown` (20 s) → checkpoint WAL → cierre.

## Evolución prevista
- Fase 02 agrega `auth` y reemplaza el gate loopback de `/admin`.
- Fase 03 sirve el panel web (archivos estáticos embebidos) y eventos en vivo por SSE (ADR-0013).
- Interfaces internas (`storage.Manager`, futuro `transport`/`remote`) permiten
  sumar Linux y otros proveedores de conectividad sin reescritura.
