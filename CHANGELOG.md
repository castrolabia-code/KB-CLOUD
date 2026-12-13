# Changelog

Formato: [Keep a Changelog](https://keepachangelog.com/es-ES/1.1.0/) · Versionado: [SemVer](https://semver.org/lang/es/).

## [Unreleased]

### Added — Fase 00 (repositorio y arquitectura)
- Monorepositorio con estructura de apps, paquetes, documentación, instaladores y pruebas.
- Contrato OpenAPI 3.1 único (`packages/api-contracts`), validado con Redocly.
- Catálogos i18n centralizados es/en/pt y verificador `scripts/check-contracts.mjs`.
- Sistema de diseño: tokens (oscuro/claro/automático, movimiento reducido), logo oficial y emblema SVG.
- ADR-0001 a ADR-0009, modelo de amenazas, guías de desarrollo, pruebas y rendimiento.
- CI de GitHub Actions: Go (Linux + runner Windows real), contratos, govulncheck, gitleaks, SBOM.

### Added — Fase 01 (motor base)
- `kbcloud-server`: comandos `diagnose`, `init`, `run`, `service`, `firewall`, `identity`, `storage`, `db`.
- Servicio Windows (LocalService + SID de servicio, inicio automático diferido, reinicio ante fallos).
- SQLite en modo WAL (driver Go puro), migraciones transaccionales, `quick_check`, backup consistente con `VACUUM INTO` verificado.
- Identidad criptográfica (ECDSA P-256, certificado autofirmado, huella SPKI SHA-256, renovación con la misma clave).
- API HTTPS: `/health`, `/server/info`, métricas y gestión de áreas de almacenamiento (admin sólo loopback).
- Áreas de almacenamiento con marcador UUID persistente: detección de desconexión, de disco distinto en la misma ruta y reubicación por cambio de letra.
- Validación de rutas (traversal, nombres reservados de Windows, ADS, enlaces y junctions).
- Registro de actividad en SQLite y log rotativo con redacción de secretos.
- Diagnóstico de compatibilidad (versión y soporte de Windows, Firewall, Windows Update, espacio, puerto, red, reloj).
- Bloqueo de instancia única por directorio de datos.
