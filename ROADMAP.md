# Hoja de ruta — KB-CLOUD VALHALLA

Cada fase deja una base funcional **verificable**. Una fase se cierra sólo cuando
sus criterios de aceptación se cumplen con pruebas reales; lo que requiera
hardware o redes no disponibles se marca *pendiente de validación real*.

Leyenda: ✅ cumplido · 🟡 parcial · ⏳ pendiente de validación real · ⚪ no iniciado

## FASE 00 — Repositorio, arquitectura, documentación, CI ✅
- ✅ Estructura de monorepo y convenciones (ADR-0001).
- ✅ Contrato OpenAPI único validado por linter.
- ✅ Catálogos i18n es/en/pt con verificación automática de paridad y de códigos de error.
- ✅ Tokens de diseño, modo claro/oscuro/automático, movimiento reducido, logo.
- ✅ ADRs, modelo de amenazas, guías de desarrollo/pruebas/rendimiento.
- ⏳ Workflow de CI escrito; su primera ejecución en GitHub está pendiente (no se afirma que pase hasta verlo).

## FASE 01 — Motor Go, servicio Windows, SQLite, configuración, salud, almacenamiento inicial 🟡
- ✅ Motor arranca, sirve HTTPS y se detiene limpiamente (checkpoint WAL, sin corrupción) — test e2e con TLS real.
- ✅ Configuración validada, escritura atómica, sin secretos.
- ✅ SQLite WAL, migraciones transaccionales, rechazo de esquemas más nuevos, `quick_check` al iniciar.
- ✅ Backup consistente con WAL sin checkpoint (test).
- ✅ Datos persisten tras reinicio (test).
- ✅ Instancia única por directorio de datos.
- ✅ Registro de áreas por UUID persistente; disco ausente ≠ carpeta vacía; reubicación por cambio de letra (tests).
- ✅ Métricas reales; valores no disponibles = `null`.
- ✅ Diagnóstico de compatibilidad.
- ⏳ Servicio Windows: instalar, iniciar sin sesión de usuario, reinicio ante fallos, permisos ACL — **compilado pero no ejecutado en Windows real** (CI con runner Windows cubre tests unitarios; el SCM requiere prueba manual).
- ⏳ Consumo < 300 MB en reposo en el hardware de referencia (medición preliminar en Linux: ~16 MB RSS).

## FASE 02 — Usuarios, autenticación, permisos, sesiones, certificados 🟡
- ✅ Argon2id + sal individual; re-hash por cambio de parámetros; contraseñas nunca en logs ni BD (verificado).
- ✅ Sin usuarios por defecto; admin inicial con `init --admin-user` (sin eco / stdin).
- ✅ Tokens de acceso cortos + refresh rotativo con detección de reutilización; revocación inmediata.
- ✅ Sesiones por dispositivo: listar y revocar (propias / todas para admin); acceso horizontal entre usuarios probado.
- ✅ Limitación de intentos por cuenta e IP sin enumeración de cuentas; 429 + `Retry-After`.
- ✅ TOTP opcional (vectores RFC 6238) + 10 códigos de recuperación de un solo uso; reset por admin.
- ✅ Roles admin/estándar/invitado; `/admin` exige admin; protección del último administrador.
- ✅ Registro de inicios de sesión, fallos, cambios de usuarios y revocaciones; consulta paginada.
- ✅ Certificados: renovación automática con la misma clave (Fase 01).
- ⚪ Permisos por carpeta y por dispositivo → Fase 04 (requieren el explorador). Rol invitado: restricciones de archivos → Fase 04.
- ⚪ Vinculación QR/PIN → Fase 08.
- ⏳ Tiempo de login y RAM con Argon2id en el N4020.

## FASE 03 — Asistente de instalación, administración Windows, panel web, monitorización 🟡
Criterios: asistente gráfico (nombre, admin, carpeta de datos, discos, puerto, idioma, firewall con consentimiento, QR); panel web Svelte servido por el motor; app WPF de administración; ambas sobre la misma API; dashboards con métricas reales.
- ✅ Panel web Svelte 5 + TS embebido en el binario (`go:embed`): login con 2FA/recuperación, panel de métricas reales, almacenamiento, usuarios, dispositivos, actividad, mi cuenta; es/en/pt; tema claro/oscuro/automático; adaptable a móvil.
- ✅ Sesión de navegador con cookies HttpOnly/SameSite=Strict + cabecera anti-CSRF (ADR-0011), probada con navegador real (Playwright): JS no puede leer las cookies.
- ✅ CSP estricta sin excepciones; assets con hash inmutables; svelte-check + `npm audit` en CI.
- ✅ App WPF de administración (.NET 10) + biblioteca cliente compartida con pinning SPKI, probada contra el servidor real en Linux y Windows (ADR-0012). ⏳ Uso interactivo en Windows real.
- ✅ Asistente de primer arranque (`KbCloudAdmin.exe --setup`, elevado, sobre la CLI probada). ⏳ Prueba real en Windows.
- ✅ Métrica de red (adaptadores físicos). ✅ eventos en vivo (SSE, ADR-0013) · ⚪ métricas de E/S de disco / SMART.
- ⏳ Prueba del panel en Windows real (Edge/Chrome) con certificado autofirmado.

## FASE 04 — Explorador, multidisco, cuotas, operaciones de archivos ⚪
Criterios: listar/crear/renombrar/copiar/mover/eliminar a papelera con `os.Root`; paginación; nombres Unicode; políticas de conflicto; espacio lógico unificado (sin RAID); cuotas por usuario/carpeta/área con reservas concurrentes; pausa de operaciones en áreas no disponibles.

## FASE 05 — Motor de transferencias ⚪
Criterios: subida por bloques reanudable e idempotente; archivos parciales aislados; SHA-256 antes de publicar; reemplazo atómico; colas persistentes, prioridades, límites de ancho de banda; recuperación tras reinicio de cliente y servidor; prueba > 4 GB.

## FASE 06 — KB CLOUD WINDOWS ⚪
## FASE 07 — KB CLOUD ANDROID ⚪
## FASE 08 — Descubrimiento mDNS, QR, múltiples servidores, VPN (Tailscale), diagnóstico de red ⚪
## FASE 09 — Sincronización, conflictos, modo offline ⚪
## FASE 10 — Backup de fotos/videos, galería, álbum familiar, música, documentos ⚪
## FASE 11 — Duplicados, papelera, versiones, caja fuerte, búsqueda, ZIP, buzón, descargas ⚪
## FASE 12 — Backups del servidor, restauración, migración (incl. FileBrowser Quantum), integraciones ⚪
## FASE 13 — Unidad virtual (Cloud Files API), auditoría integral, pruebas en dispositivos reales ⚪
## FASE 14 — Instaladores, APK/AAB, documentación final, distribución ⚪

Los criterios completos de cada fase se detallan al iniciarla, a partir de la
especificación maestra (§22–§23) y se registran aquí antes de implementar.
