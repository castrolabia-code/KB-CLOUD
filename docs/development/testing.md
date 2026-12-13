# Estrategia de pruebas

- **Unitarias** junto al código (`*_test.go`).
- **Integración/e2e del motor**: `internal/server/server_test.go` arranca el
  servidor real sobre TLS real en un puerto loopback, con un cliente que fija la
  huella SPKI — sin mocks.
- **Windows real**: job `server-windows` del CI ejecuta los tests en `windows-latest`
  y una prueba de humo de la CLI.
- **Pendiente de validación real** (no automatizable aquí): SCM/servicio, ACLs,
  firewall, desconexión física de USB, Windows X-Lite, RAM en el N4020.
- `tests/` alojará suites multi-componente (e2e clientes, seguridad, rendimiento).

Cobertura actual de la matriz §22 de la especificación:

| Caso | Estado |
|---|---|
| Path traversal | ✅ unit |
| Desconexión de discos | ✅ simulada (renombrado del directorio) / ⏳ física |
| Recuperación de base de datos (backup con WAL) | ✅ |
| Reinicio y persistencia | ✅ e2e |
| Certificados incorrectos (huella errónea rechazada) | ✅ |
| Creación de usuarios, autenticación, permisos de rol | ✅ unit + e2e HTTP |
| TOTP (vectores RFC 6238, anti-replay, recuperación) | ✅ |
| Revocación de dispositivos / reutilización de refresh | ✅ |
| Acceso no autorizado (401/403) y acceso horizontal (sesiones) | ✅ |
| Fuerza bruta (429 + Retry-After) | ✅ e2e |
| Consumo de memoria | ⏳ medición preliminar Linux |
| Resto (transferencias, sync, Android…) | ⚪ fases correspondientes |
