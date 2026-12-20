# PROJECT_STATUS — KB-CLOUD VALHALLA

> Fuente de continuidad entre sesiones. Actualizar al cerrar cada bloque de trabajo.

**Última actualización:** 2026-12-20
**Prioridad del usuario (2026-12-20):** usar la nube desde afuera **sin depender de nadie** → **conexión directa** por el puerto del router (ADR-0039, guía `acceso-remoto.md` parte A, pruebas D1–D7 ⏳). Tailscale queda como alternativa opcional. El servidor ya arranca solo como servicio de Windows; el usuario dejó la notebook siempre encendida.

**Fase actual:** 14 — desarrollo completo; quedan sólo pasos que requieren equipos, cuentas o claves del usuario. **Actualizaciones** (§21, ADR-0038, `docs/user-guides/actualizaciones.md`): manifiesto firmado con Ed25519 (`kbcloud-server release keygen|sign|verify`, clave privada fuera de Git), sección «Actualizaciones» del panel, avisos con instalación verificada (SHA-256) y confirmada en las apps de Windows, Admin y Android, versión mínima de app, copia de la base antes de migrar y recuperación documentada. **Android**: firma opcional con `keystore.properties` fuera del repositorio, variante Play sin `REQUEST_INSTALL_PACKAGES`, AAB en el CI. **Documentación final**: índice `docs/user-guides/README.md`. Pendiente: pruebas reales (`docs/development/pruebas-reales.md`), firma comercial (pago), publicación en Play (cuenta y clave del usuario). Antes: 13 — **unidad virtual de Windows** hecha (ADR-0037, `docs/user-guides/unidad-virtual.md`): biblioteca `KbCloud.CloudFiles` sobre la API Cloud Files (P/Invoke generado por CsWin32, sin controladores), lógica independiente en `KbCloud.Client/Drive` con pruebas unitarias, prueba de punta a punta **aprobada en Windows real del CI** (listar, descargar por rangos, subir nuevo/editado, renombrar, borrar a la papelera, cambios del servidor, liberar espacio) y ventana «Unidad KB CLOUD» en la app; falta probarla en la PC del usuario. **Auditoría integral** hecha (`docs/security/auditoria-fase13.md`: sin vulnerabilidades en dependencias Go/npm/NuGet, avisos de gosec revisados, dos endurecimientos de la unidad) y **plan de pruebas en equipos reales** escrito (`docs/development/pruebas-reales.md`, todo ⏳ hasta que el usuario lo ejecute). Siguiente: Fase 14 (actualizaciones con manifiesto firmado §21, AAB, documentación final). Antes: 12 — completa salvo pruebas reales: copias de seguridad del servidor (ADR-0034), importación desde FileBrowser Quantum (ADR-0035), credenciales de integración y protección preventiva (ADR-0036). Antes: 11 — **papelera con retención configurable, vaciado y restauración múltiple** (ADR-0027), **búsqueda avanzada y duplicados** en el panel web (ADR-0028), **crear y extraer ZIP de forma segura** (ADR-0029), **historial de versiones** por carpeta (ADR-0030), **buzón de archivos** con enlaces de un solo uso visible, límites y revocación (ADR-0031), **centro de descargas** con cola persistente, pausa/reanudación, prioridades, límite de velocidad, reintentos, SHA-256 y protección SSRF (ADR-0032), **caja fuerte cifrada** por usuario (AES-256-GCM, contraseña aparte con Argon2id, clave de recuperación, cierre automático; cifrado en el servidor, no de extremo a extremo; ADR-0033, solo en el panel web por ahora); **entregables separados** (r16): instalador del servidor (motor + panel + app Admin), instalador de la app KB-CLOUD para cualquier PC (ambos instalan solos .NET 10 si falta) y APK de Android. Fase 11 completa salvo pruebas reales. Antes: 10 — **backup de fotos y videos en Android** hecho (ADR-0023, probado contra el motor real en la JVM, falta teléfono real) y **miniaturas + galería** en el servidor, el panel web y Android (ADR-0024), **visor de documentos y reproductor de música** en el panel web (ADR-0025) y **álbumes familiares** (ADR-0026). Fase 10 completa salvo pruebas en teléfono/PC reales y extras (álbumes y música en la app Android, favoritos, compresión). Antes: 09 — **carpetas sincronizadas** en la app Windows (ADR-0022, `docs/user-guides/sincronizacion.md`): motor en tres vías en `KbCloud.Client/Sync` probado contra el motor real, ventana y servicio en `apps/windows`; falta prueba en Windows real y sincronización en Android. Antes: corrección prioritaria de **conectividad remota** (ADR-0020/0021, `docs/architecture/conectividad-remota.md`): Panel web "Conectividad remota", modos LAN/WAN/OFFLINE, mejor conexión y reconexión al cambiar de red en Android y Windows, alta por QR/enlace, dominio HTTPS opcional con prueba de identidad; faltan las pruebas físicas F1–F10. Antes: 07 — **app Android** (ADR-0018, `apps/android`): conexión con huella, sesión en Android Keystore, explorador, transferencias WorkManager reanudables; probada en la JVM contra el motor real y con recorrido de pantallas (Robolectric); falta probar en un teléfono real. Antes: 06 — **cliente Windows `KbCloud.exe`** (ADR-0017) sobre la biblioteca compartida `KbCloud.Wpf`: varios servidores, explorador y transferencias reanudables, bandeja, sesión DPAPI, instancia única; pendiente de uso real en la PC del usuario. Fases 04–05 completas salvo validaciones reales (prueba >4 GB en KB-SERVER). Acceso LAN verificado por el usuario. Falta: cliente Android (Fase 07), SMART (Fase 03), sincronización (Fase 09).
**Rama de trabajo:** `claude/kind-faraday-u62zmd`

## Completado
- **Fase 00**: monorepo, OpenAPI, i18n, design system, ADR-0001…0010, modelo de amenazas, CI.
- **Fase 01**: motor Go (`apps/server`): servicio Windows, SQLite WAL, identidad TLS, áreas de almacenamiento, diagnóstico.
- **Fase 03 (parcial)**: panel web Svelte embebido + sesiones de navegador por cookie (ADR-0011); QR para 2FA; app WPF de administración + biblioteca `KbCloud.Client` (ADR-0012); licencia Apache-2.0. Paquete de prueba Windows entregado al usuario (0.2.0-dev, sin panel).
- **Fase 04 (núcleo)**: ADR-0014; paquete `files` sobre `os.Root` con rechazo de enlaces; permisos por carpeta (prefijo más largo, invitados sólo lectura); papelera por área con `info.json` y sin purga automática; copia temp+fsync+rename; mover entre áreas = copiar + papelera; API `/files/*` y `/admin/files/grants`; explorador y gestión de permisos en el panel web (verificado con Playwright en escritorio y móvil).
- **Fase 02**: cuentas, roles, Argon2id, sesiones por dispositivo, refresh rotativo, TOTP + recuperación, limitación de intentos, API `/auth` y `/admin/users|sessions|activity`, CLI `user`.

## CI (GitHub Actions) — resultados observados
- Commit `2758f6f` (Fase 13: unidad virtual): **todos los jobs de .NET en verde en Windows real**, 63/63 pruebas sin omitidas, incluida la de punta a punta de la unidad. Aprendido en el camino (commits anteriores fallidos): los marcadores sin identidad dan `ERROR_CLOUD_FILE_INVALID_REQUEST`, la raíz se puebla mejor desde el proveedor, y Windows no pide listados para accesos del propio proceso proveedor (la prueba usa `cmd.exe`).
- Commit `25bd950` (Fase 10: backup Android, miniaturas, galería web y Android, visor de documentos, música, álbumes familiares): **todos los jobs en verde**. El commit anterior `f15a722` falló en la prueba de álbumes por un orden no determinista de fotos agregadas juntas (corregido: orden de inserción). Compilación r14: instalador 6,1 MB, APK 3,3 MB. Visor de PDF y reproducción en navegadores reales: pendiente de validación real.
- Commit `c2cdb59` (Fase 09: sincronización de carpetas): **todos los jobs en verde**, incluido el self-test del cliente Windows con la ventana nueva (el commit anterior `6541ae6` falló ahí por una ventana sin mostrar usada como dueña; corregido). Compilación r13: instalador 5,9 MB (el APK no cambió desde r12).
- Commit `84ca3b8` (conectividad remota: servidor, panel, Android, Windows, docs): **todos los jobs en verde**, incluidos tests en Windows real, self-test WPF, Android (unitarias, integración con el motor, pantallas) e instalador NSIS. Compilación r12 entregada (instalador 5,8 MB, APK 3,2 MB).
- Commit `35fcc5b` (app WPF): todos los jobs en verde, incluido el self-test WPF en `windows-latest`.
- Commit `624d88c` (Fase 02): todos los jobs en verde.
- Commit `e8b02b1` (Fases 00–01 + fix): **todos los jobs en verde**, incluido `windows-latest` (tests reales en Windows), govulncheck sin hallazgos, gitleaks sin secretos, SBOM generado.
- Primer commit (`102b84a`): falló en Windows por 2 aserciones de permisos de tests → corregido.

## Pendiente / bloqueado
| Ítem | Motivo |
|---|---|
| Servicio Windows real (SCM, LocalService, ACLs `icacls`, firewall `netsh`) | Requiere prueba manual en la Juana Manso SF20GM7; el CI sólo cubre tests y la CLI. |
| RAM en reposo y tiempo de login en el N4020 | Requiere el equipo físico. |
| Permisos por dispositivo | Pendiente (los permisos por carpeta y por rol ya están). |
| Cuotas por carpeta | Pospuestas (ADR-0015); los permisos por carpeta ya limitan dónde se escribe. |
| Medición de uso en discos grandes reales (1–2 TB, N4020) | Recorrido con pausas; falta medir tiempo/CPU en el equipo físico. |
| Explorador en Windows real (rutas con mayúsculas, NTFS, junctions) | La lógica corre en el CI de Windows; falta prueba manual del usuario. |
| Vinculación QR/PIN | Fase 08. |
| Panel web en Windows real (Edge/Chrome, advertencia de certificado autofirmado) | Requiere prueba manual del usuario. |
| App WPF y asistente `--setup` en uso interactivo | Compilan y pasan `--self-test` en CI (Windows real); requieren prueba manual: elevación UAC, alta del servicio, ACLs y firewall. |
| Android en teléfono real | Sin emulador acelerado en el entorno (sin KVM): la app se prueba en la JVM (Robolectric + motor real). Pendiente de validación real: instalación del APK, notificaciones, transferencias en segundo plano, Keystore. |
| Acceso desde afuera por Tailscale (ADR-0020) | Probado: detección y API (Go), conmutación de direcciones en Android contra el motor real. Falta: Tailscale real en KB-SERVER y el teléfono con datos móviles, y la regla `firewall add --vpn` en Windows real. |
| Conectividad remota (ADR-0021): pruebas físicas F1–F10 | Datos móviles con Wi-Fi apagado, otra red, ≥1 GB por Internet, reanudación, cambio Wi-Fi ↔ datos, reinicio del servidor, dispositivo no autorizado, integridad, QR con la cámara, dominio (opcional). Ver `docs/architecture/conectividad-remota.md`. Ninguna aprobada todavía. |
| Cloudflare Tunnel real | Preparado y probado con un proxy TLS de prueba; requiere dominio y cuenta del usuario (costos y términos: ADR-0021). Tailscale sigue siendo lo recomendado. |
| Instaladores de Windows servidor y cliente (`scripts/build-installer.sh`) | Se compilan con NSIS en Linux; falta probar en Windows real la actualización desde el instalador único anterior; falta ejecutarlo en un Windows real (descarga del runtime, alta del servicio, desinstalación). Sin firma de código. |
| Backup de fotos en un teléfono real (ADR-0023) | Probado en la JVM contra el motor real (subida, año/mes, fecha, detección tras reinstalar, nombres repetidos, corte a mitad) y con la pantalla en Robolectric. Falta: permisos reales y acceso parcial de Android 14, ubicación en los originales, disparador de fotos nuevas, Wi-Fi ↔ datos, carga, miles de fotos. |
| Sincronización de carpetas en Windows real (ADR-0022) | Motor probado contra el servidor real en Linux y CI; la ventana compila y pasa el self-test. Falta: Papelera de reciclaje real, pendrive (`.kbcloud-trash`), corte de red a mitad, archivos abiertos en Office, miles de archivos en KB-SERVER. |
| Menú Compartir de Android en teléfono real | Probado en la JVM (Robolectric, proveedor de contenido simulado como galería); falta probar con la Galería/WhatsApp reales. |
| Copias del servidor en Windows real (ADR-0034) | Probadas en Linux (enlaces duros, verificación, restauración completa con la misma huella). Falta: NTFS y disco USB real, detección del disco físico por IOCTL, desconexión del disco a mitad de copia, tiempos con 1–2 TB en el N4020, `restore` en otra PC real. |
| Importación de FileBrowser con la instalación real (ADR-0035) | Probada con configuraciones de ejemplo del repositorio oficial y una carpeta simulada. Falta: `C:\FileBrowser` y «Nube Castro» reales en KB-SERVER (formato de su versión, rutas de Windows, tamaño). |
| APK/AAB firmado y Google Play | Firma lista para usar con `keystore.properties` fuera del repositorio o *secrets* del CI; el CI genera el AAB sin firmar hasta que el usuario cargue su clave. Publicar requiere su cuenta de Play. |
| Actualizaciones con una versión publicada real (ADR-0038) | Probado de punta a punta con manifiestos firmados en Linux (servidor, panel en Chromium, cliente .NET, Android en la JVM). Falta: publicar una versión real, instalar desde la app en Windows y en un teléfono, recuperación con la copia `pre-update` en KB-SERVER. |
| `distributionSha256Sum` del wrapper de Gradle | downloads.gradle.org bloqueado en el entorno; el CI valida el `gradle-wrapper.jar`. |

## Resultados locales (2026-12-13, Linux x64)
- `go vet` (linux + windows) OK · `go test -race ./...` 11 paquetes OK (nuevo: `webui`, `TestBrowserCookieSession`).
- Redocly: OpenAPI 0.2.0 válido, sin advertencias · `check-contracts.mjs`: 32 códigos × 3 idiomas, 259 claves, 161 usos en el panel web + 124 en la app WPF.
- .NET: `dotnet build KbCloud.slnx` sin advertencias; `dotnet test` 17/17 (13 unitarias + 3 de integración contra el binario Go real: huella igual a la CLI, pin incorrecto rechazado, login/refresh/logout + 1 de la CLI que usa el asistente: diagnose/init/identity reales, cada chequeo con título traducido). Publicación autocontenida `KbCloudAdmin.exe` 65 MB.
- Panel: `svelte-check` 0 errores / 0 advertencias; bundle 107 KB JS (37 KB gzip) + 7 KB CSS; `npm audit` 0 vulnerabilidades.
- Navegador real (Chromium/Playwright) contra el binario: login erróneo traducido; cookies HttpOnly+Secure+SameSite=Strict, `document.cookie` vacío; crear usuario; recarga conserva sesión; cambio de idioma y tema; activar 2FA (10 códigos), login con código de recuperación; logout borra cookies; 0 errores de CSP en consola.
- Humo Fase 02: init con admin → servidor → CLI crea usuario con el servidor en marcha → login HTTPS 75 ms → 8 logins concurrentes OK, pico RSS ≈ 95 MB → apagado limpio; 0 errores en el log; la contraseña no aparece en logs ni BD.

## Decisiones del usuario
- **Licencia:** abierta → Apache-2.0 (marcas reservadas, `TRADEMARKS.md`). 2026-12-13.
- **Estética:** "menos IA", integrar mejor el logo y usar sus colores → paleta muestreada del logo (grafito, acero, plata, oro bronce) en lugar del cian de la especificación §3. 2026-12-13.
- **.NET SDK:** autorizado para la app WPF de administración. 2026-12-13.

## Decisiones técnicas clave
Ver `docs/architecture/adr/`. Resumen: Go 1.26 + SQLite Go puro; archivos en disco / metadatos en SQLite; TLS con huella SPKI fijada; áreas por marcador UUID; códigos de error estables + i18n; tokens opacos (no JWT) con revocación inmediata; Argon2id m=19 MiB con semáforo de 2.

## Problemas detectados y corregidos
- App WPF (informe del usuario): textos casi invisibles en el asistente y pestañas ilegibles. Causa: el estilo implícito de `Window` no se aplica a ventanas derivadas (fondo blanco del sistema) y el estilo global de `TextBlock` forzaba texto claro también dentro de controles del sistema. Corregido; el self-test del CI ahora guarda capturas PNG de cada ventana (artefacto `wpf-snapshots-*`).
- Solapamiento área/datos con `--data-dir` relativo → rutas absolutas + test.
- `build-server.sh` en repos sin commits → corregido.
- Tests de permisos Unix en Windows (CI) → condicionados por SO.
- Política de contraseñas: falso positivo por subcadena del usuario ("ana" en "manzanas") → ahora exige ≥10 caracteres sin el nombre de usuario + test.

## Próximos pasos (Fase 07)
1. ~~App Android~~ ✅ `apps/android` (compilar: `cd apps/android && ./gradlew :app:testDebugUnitTest :app:lintDebug :app:assembleDebug`, con `ANDROID_HOME` y `KBCLOUD_SERVER_BIN`). Si Maven Central responde 429 en este entorno, usar un init script local con el espejo de Google (`maven-central.storage-download.googleapis.com`).
2. ~~Prueba del usuario en su teléfono~~ ✅ (APK preview R8, conectó y subió fotos). Hecho después: menú Compartir, renombrar, papelera/restaurar, abrir descargas; instalador de Windows (`bash scripts/build-installer.sh`, necesita `makensis`; `OFFLINE=1` incluye el runtime). Luego: subida de carpetas, renombrar/mover, inicio de la Fase 08 (mDNS, QR).

## Próximos pasos (Fase 06 → 07, histórico)
1. ~~Biblioteca WPF compartida~~ ✅ `packages/dotnet/KbCloud.Wpf` (`KbHost` configura cada app).
2. ~~Cliente Windows~~ ✅ `apps/windows/KbCloud.Windows` → `KbCloud.exe`; CI publica y ejecuta `--self-test` en Windows real.
3. Pendiente Fase 06: inicio con Windows opcional (con consentimiento), validación interactiva del usuario.
4. Fase 07 (Android): el SDK se puede descargar (dl.google.com y maven.google.com están permitidos en este entorno); Kotlin + Compose, colas de transferencia, Keystore para el refresh token, pinning SPKI.

## Próximos pasos (Fase 04 → 05, histórico)
1. ~~Cuotas con reservas concurrentes~~ ✅ ADR-0015: piso de disco libre, cuota de área (medición + delta), cuota de usuario (registro `file_usage`), reservas atómicas; UI en Almacenamiento, Usuarios y Archivos.
2. ~~Fase 05: subida reanudable~~ ✅ ADR-0016: sesiones en SQLite, parcial en `<área>/.kbcloud-uploads`, chunks ≤16 MiB con fsync antes de confirmar, SHA-256 incremental persistido, `Upload-Offset`, conflicto fail/rename/replace (replace → papelera), recuperación al iniciar y vencimiento a 7 días; sólo el PUT de chunk acepta `application/octet-stream`. Probado: 40 MB con corte de red, 60 MB reanudado tras recargar, conflicto, reemplazo, arrastrar y soltar, cuota en móvil.
3. Pendiente Fase 05: ~~subida de carpetas~~ ✅, ~~colas y límites de velocidad en la app WPF~~ ✅ (cliente .NET probado contra el servidor real; la interfaz WPF sólo se valida en CI con capturas), colas en Android, prueba >4 GB en KB-SERVER (pendiente de validación real).
4. ~~Explorador en la app WPF~~ ✅; falta gestión de permisos desde la app y eventos SSE `files.changed`.

## Próximos pasos (Fase 03, histórico)
1. ~~.NET~~ ✅ .NET 10 LTS; app WPF base hecha. Ampliar: crear usuarios / autorizar carpetas desde la app.
2. ~~Panel web~~ ✅ (incluye QR del secreto TOTP, verificado decodificándolo con jsQR).
3. ~~Asistente de primer arranque~~ ✅ `KbCloudAdmin.exe --setup` (elevado) que usa la CLI probada; sin endpoint nuevo en la API.
4. ~~Eventos en vivo~~ ✅ SSE `GET /admin/events` (ADR-0013) en el panel web; la app WPF sigue con consulta cada 5 s.
5. Métricas: ~~red~~ ✅ (adaptadores físicos activos, Linux `/proc/net/dev` + Windows `GetIfTable2Ex`, sin filtros WFP ni virtuales; probado contra el endpoint real). ~~E/S de disco~~ ✅ (volumen de la carpeta de datos: Linux `/proc/diskstats`, Windows `IOCTL_DISK_PERFORMANCE`; `null` si el sistema no expone contadores). Pendiente: SMART si accesible.
