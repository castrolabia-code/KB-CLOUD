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
- ✅ Métrica de red (adaptadores físicos). ✅ eventos en vivo (SSE, ADR-0013) · ✅ E/S del disco de datos · ⚪ SMART.
- ⏳ Prueba del panel en Windows real (Edge/Chrome) con certificado autofirmado.

## FASE 04 — Explorador, multidisco, cuotas, operaciones de archivos 🟡
Criterios: listar/crear/renombrar/copiar/mover/eliminar a papelera con `os.Root`; paginación; nombres Unicode; políticas de conflicto; espacio lógico unificado (sin RAID); cuotas por usuario/carpeta/área con reservas concurrentes; pausa de operaciones en áreas no disponibles.
- ✅ Explorador con `os.Root`, rechazo de enlaces, papelera por área, copiar/mover entre áreas, permisos por carpeta (ADR-0014), en el panel web, la app de administración y el cliente Windows.
- ✅ Cuotas por usuario y por área con reservas atómicas y piso de disco libre (ADR-0015). Cuotas por carpeta pospuestas.
- ⏳ Prueba en Windows real con discos grandes y NTFS (rutas, junctions).

## FASE 05 — Motor de transferencias 🟡
Criterios: subida por bloques reanudable e idempotente; archivos parciales aislados; SHA-256 antes de publicar; reemplazo atómico; colas persistentes, prioridades, límites de ancho de banda; recuperación tras reinicio de cliente y servidor; prueba > 4 GB.
- ✅ Subida reanudable (ADR-0016): bloques ≤16 MiB con fsync, parciales en `.kbcloud-uploads`, SHA-256 verificado antes de publicar, conflicto fail/rename/replace, recuperación al reiniciar el servidor, vencimiento a 7 días.
- ✅ Panel web: archivos y carpetas, reintento automático, reanudación tras recargar. Apps Windows: cola, descargas reanudables con `Range`/`If-Range` que nunca sobrescriben, límites de velocidad.
- ✅ Reanudación observada por el usuario desde otra PC (1,2 GB). ⏳ Prueba > 4 GB con corte de red en KB-SERVER. ⚪ Prioridades de cola. ✅ Colas en Android (Fase 07).

## FASE 06 — KB CLOUD WINDOWS 🟡
Criterios: cliente de escritorio para todos los roles; varios servidores; transferencias en segundo plano; bandeja; sesión protegida; misma API y confianza por huella.
- ✅ `KbCloud.exe` (ADR-0017) sobre la biblioteca compartida `KbCloud.Wpf`: servidores recordados con selector, conexión con huella SPKI, explorador y cola reanudable, sesión cifrada con DPAPI, ícono de bandeja que mantiene las transferencias con la ventana cerrada y avisa al terminar, instancia única. Compila y pasa su autotest en Windows real (CI).
- ⏳ Uso interactivo en la PC del usuario. ⚪ Inicio con Windows (opcional), ✅ sincronización de carpetas (Fase 09), ✅ unidad virtual (Fase 13, ⏳ prueba en la PC del usuario).
## FASE 07 — KB CLOUD ANDROID 🟡
Criterios: app para todos los roles; varios servidores; conexión con huella; sesión protegida por el sistema; explorador; subidas y descargas en segundo plano, reanudables y con notificación; mismos textos y códigos de error.
- ✅ App Kotlin + Compose (ADR-0018): huella SPKI, sesión cifrada con el Android Keystore, explorador, crear carpeta, papelera, subidas/descargas con WorkManager (reanudables, red requerida, notificación), conflicto conservar ambos / reemplazar, descargas a Descargas/KB-CLOUD. Probado en la JVM contra el motor real, con recorrido de pantallas y capturas (Robolectric); APK de depuración en CI.
- ⏳ Prueba en un teléfono real. ✅ Menú Compartir de Android, renombrar, papelera/restaurar, abrir descargas, espacio usado. ⚪ Subida de carpetas, mover, vinculación por QR (Fase 08), ✅ backup de fotos (Fase 10), ✅ firma de publicación con claves fuera del repositorio y AAB (Fase 14).
## FASE 08 — Descubrimiento mDNS, QR, múltiples servidores, VPN (Tailscale), diagnóstico de red 🟡
- ✅ Acceso desde afuera por Tailscale (ADR-0020): direcciones de Tailscale en el Panel, regla de firewall sólo para la red Tailscale (`firewall add --vpn`).
- ✅ Corrección prioritaria de conectividad remota (ADR-0021, `docs/architecture/conectividad-remota.md`): sección **Conectividad remota** en el Panel (estado, direcciones, dominio, diagnóstico, dispositivos, QR, asistente); modos En casa / Fuera de casa / Sin conexión; mejor conexión automática y reconexión al cambiar de red en Android y Windows; alta por IP, nombre, dominio o QR; dominio HTTPS opcional (Cloudflare Tunnel preparado) con prueba de identidad firmada. ⏳ Pruebas físicas F1–F10 (datos móviles, otra red, reanudación, cambio de red, reinicio, QR). ⚪ mDNS.
## FASE 09 — Sincronización, conflictos, modo offline 🟡
Criterios: carpetas de la PC iguales a carpetas de la nube en ambos sentidos; conflictos sin pérdida; borrados a la papelera; protección contra borrados masivos y unidades ausentes; funcionamiento sin conexión.
- ✅ Motor de sincronización en tres vías (ADR-0022) en `KbCloud.Client`, probado contra el motor real: conflictos conservan ambas versiones, borrados a la papelera del servidor y a la Papelera de reciclaje, confirmación de borrados masivos, carpeta ausente = detenerse.
- ✅ App Windows: ventana "Carpetas sincronizadas", sincronización automática (5 min, cambios locales, cambio de red) también desde la bandeja, pausa y confirmación.
- ⏳ Prueba en Windows real (Papelera, pendrive, corte de red, miles de archivos). ⚪ Sincronización en Android, endpoint de árbol/cambios en el servidor.
## FASE 10 — Backup de fotos/videos, galería, álbum familiar, música, documentos ✅ (salvo pruebas reales y extras ⚪)
Criterios (§14.3–14.4, §15): backup de fotos y videos manual y automático por álbum, originales, Wi-Fi/datos/carga, reintentos, detección de lo respaldado, integridad, estado, sin borrar del teléfono; galería con miniaturas, fechas, favoritos y búsqueda; álbumes familiares privados con miembros y permisos; reproductor de música básico; visor de PDF/imágenes/texto.
- ✅ Backup de fotos y videos en Android (ADR-0023): álbumes elegidos, originales con ubicación, año/mes, Wi-Fi o datos (con aviso), sólo cargando, WorkManager (cada 6 h, fotos nuevas, ahora), registro local + detección en el servidor, SHA-256 verificado. Probado contra el motor real (JVM). ⏳ Teléfono real. ⚪ Compresión opcional.
- ✅ Miniaturas en el servidor y galería (ADR-0024): JPEG/PNG/GIF/WebP a 256 y 1024 px con caché en disco, listado de fotos y videos de una carpeta y sus subcarpetas; galería por mes con visor en el panel web y en Android. ⏳ Rendimiento en el Celeron con una biblioteca grande. ⚪ Miniaturas HEIC/video, favoritos.
- ✅ Visor de documentos y reproductor de música en el panel web (ADR-0025): PDF, imágenes y texto sin descargar (lista cerrada de tipos, aislados); música con cola por carpeta, carátula, volumen y avance automático que sigue sonando al navegar. ⏳ PDF en Chrome/Edge/Firefox reales. ⚪ Reproductor en Android.
- ✅ Álbumes familiares (ADR-0026): privados por defecto, miembros por usuario con permiso ver o ver y agregar, revocación inmediata, fotos por referencia (nunca copias) servidas con el acceso actual de quien las agregó; sección Álbumes y "agregar al álbum" en la Galería del panel web. ⚪ Pantalla de álbumes en Android, favoritos, compresión opcional del backup.
## FASE 11 — Duplicados, papelera, versiones, caja fuerte, búsqueda, ZIP, buzón, descargas ✅ (salvo pruebas reales ⏳)
- ✅ Papelera con retención configurable, vaciado, restauración múltiple y limpieza automática (ADR-0027).
- ✅ Búsqueda avanzada (nombre, tipo, tamaño, fecha) y duplicados por SHA-256 en el panel web (ADR-0028).
- ✅ Crear y extraer ZIP con protección contra ZIP Slip y bombas de descompresión (ADR-0029).
- ✅ Historial de versiones por carpeta, con restaurar (ADR-0030).
- ✅ Buzón: enlaces temporales para que alguien suba sin ver nada, con límites y revocación (ADR-0031).
- ✅ Centro de descargas: cola persistente, pausa/reanudación, prioridades, límite de velocidad, reintentos, SHA-256, protección SSRF (ADR-0032). ⏳ Descarga real desde Internet en KB-SERVER.
- ✅ Caja fuerte cifrada por usuario (AES-256-GCM, contraseña aparte, clave de recuperación; no es de extremo a extremo) en el panel web (ADR-0033). ⚪ En las apps Windows y Android.
## FASE 12 — Backups del servidor, restauración, migración (incl. FileBrowser Quantum), integraciones ✅ (salvo pruebas reales ⏳)
- ✅ Copias programadas del servidor (ADR-0034): instantáneas navegables con enlaces duros, base de datos en caliente, configuración e identidad cifrada sin guardar la contraseña, verificación SHA-256, retención, aviso de mismo disco físico y regla 3-2-1; panel web «Copias de seguridad». ⏳ Disco USB real en KB-SERVER.
- ✅ Restaurar archivos desde una copia a una carpeta nueva (panel web) y restauración completa / migración a otra PC por CLI con remapeo de áreas (`restore --map`), probada de punta a punta (misma huella, login, áreas). ⏳ En Windows real.
- ✅ Importación desde FileBrowser Quantum (ADR-0035): detección de solo lectura de su `config.yaml` (puerto, carpetas), aviso de puerto en conflicto, usar la carpeta como área sin copiar o copiarla a un área; nunca se modifica FileBrowser ni se leen sus contraseñas. ⏳ Con la instalación real de `C:\FileBrowser`.
- ✅ Credenciales de integración (ADR-0036): API v1, una carpeta por credencial, solo lectura o escritura, vencimiento, revocación inmediata, nunca administradoras. ✅ Protección preventiva: pausa a un dispositivo o integración tras más de 200 borrados/movimientos/renombres en 10 minutos hasta que un administrador lo revise; la sincronización de Windows se detiene. ⏳ Con programas de Castro Labs reales.
## FASE 13 — Unidad virtual (Cloud Files API), auditoría integral, pruebas en dispositivos reales 🟡
- ✅ Unidad virtual de Windows sobre Cloud Files API (ADR-0037), probada en Windows real del CI. ⏳ Prueba en la PC del usuario.
- ✅ Auditoría integral de seguridad, dependencias y rendimiento (`docs/security/auditoria-fase13.md`).
- ✅ Plan de pruebas en equipos reales (`docs/development/pruebas-reales.md`). ⏳ Ejecución por el usuario.
## FASE 14 — Instaladores, APK/AAB, documentación final, distribución 🟡
- ✅ (adelantado) Instaladores NSIS de Windows separados: **servidor** (motor + panel + app Admin) y **cliente** (app KB-CLOUD), que conviven en la misma PC; descarga verificada del runtime .NET, desinstalación que conserva datos. ⏳ Prueba en Windows real. ✅ Firma casera gratuita (`packages/installer/windows/firma-casera`, guía `docs/user-guides/firma-casera.md`) ⏳ prueba en Windows real. ⚪ Firma comercial (requiere certificado pago).
- ✅ Avisos de actualización (§21, ADR-0038): manifiesto firmado con Ed25519, CLI `release keygen/sign/verify` (clave fuera de Git), sección «Actualizaciones» del panel (versión instalada/disponible, notas, descarga verificada por SHA-256, claves de confianza), aviso con instalación confirmada en la app de Windows, Admin y Android, versión mínima de app, copia de la base antes de cada migración y procedimiento de recuperación (`docs/user-guides/actualizaciones.md`). ⏳ Prueba con una versión publicada real.
- ✅ AAB para Google Play en el CI (sin el permiso de instalar paquetes), firma opcional de APK/AAB con claves fuera del repositorio o en los *secrets* del CI. ⚪ AAB firmado y publicación en Play: requieren la clave y la cuenta de desarrollador del usuario.
- ✅ Documentación final: índice de guías (`docs/user-guides/README.md`).

Los criterios completos de cada fase se detallan al iniciarla, a partir de la
especificación maestra (§22–§23) y se registran aquí antes de implementar.
