# Changelog

Formato: [Keep a Changelog](https://keepachangelog.com/es-ES/1.1.0/) · Versionado: [SemVer](https://semver.org/lang/es/).

## [Unreleased]

### Changed
- Identidad visual: paleta tomada del logo oficial (grafito, acero, plata, oro bronce), logo integrado en el inicio de sesión y en la cabecera del panel web y de la app WPF; etiquetas en versalitas espaciadas, cifras tabulares, oro sólo para la acción principal y la sección activa. Contraste AA verificado en tema oscuro y claro.
- Licencia: el código pasa a Apache-2.0 (decisión de Castro Labs). Nombre y logo reservados como marcas (`NOTICE`, `TRADEMARKS.md`).

### Added — Acceso desde afuera sin intermediarios
- **Conexión directa** (ADR-0039, guía `docs/user-guides/acceso-remoto.md`): el teléfono y cualquier computadora entran a tu servidor por Internet a través de tu router, sin Tailscale ni ningún servicio de terceros. El panel le pregunta la IP pública a tu router (sin servicios externos), detecta CGNAT, guía el reenvío del puerto y la incluye en el QR. KB-CLOUD Admin agrega la regla del firewall. Desde Internet se exige verificación en dos pasos y la administración queda sólo para la casa; apagada, todo lo que llega de afuera se rechaza.
- Tailscale pasa a ser una alternativa opcional, sólo si no se puede abrir el puerto.

### Fixed
- Las apps de Android y Windows trataban cualquier IP numérica como red de la casa; ahora una IP pública cuenta como conexión desde afuera.

### Added — Fase 14: actualizaciones y distribución
- **Avisos de versión nueva** (ADR-0038, guía `docs/user-guides/actualizaciones.md`): el panel muestra versión instalada y disponible, notas y si cambia la base; descarga los instaladores y los acepta sólo si coinciden con el manifiesto firmado (Ed25519 + SHA-256). Las apps de Windows, Admin y Android avisan y, si confirmás, instalan la versión verificada que guarda tu servidor. Nada se instala solo.
- `kbcloud-server release keygen | sign | verify` para firmar versiones (la clave privada nunca puede quedar dentro de un repositorio Git).
- Copia automática de la base de datos antes de cada migración (`backups/pre-update`, las 3 últimas) y procedimiento de recuperación.
- Versión mínima de app informada por el servidor; las apps avisan si tienen que actualizarse.
- Android: firma opcional con claves fuera del repositorio y AAB para Google Play (sin el permiso de instalar paquetes) en el CI.

### Fixed
- Guardar otro ajuste del acceso remoto ya no devuelve la dirección pública al valor anterior.

### Added — Fase 13: unidad virtual de Windows
- **Unidad KB CLOUD** en la app de Windows: toda la nube aparece como una carpeta del Explorador sin ocupar espacio; los archivos se descargan al abrirlos, lo nuevo y lo editado se sube solo, borrar va a la papelera de la nube, renombrar y mover se hacen en el servidor y un cambio en los dos lados guarda las dos versiones. «Liberar espacio» y aviso claro en Windows sin el componente Cloud Files (ADR-0037, guía `docs/user-guides/unidad-virtual.md`). Sin controladores propios: usa la API Cloud Files de Windows.

### Added — Fase 12: copias del servidor
- **Copias de seguridad** programadas a otro disco: archivos, base de datos, configuración e identidad del servidor cifrada con una contraseña que no se guarda; copias incrementales navegables, verificación, retención y aviso si el destino está en el mismo disco (ADR-0034).
- **Restaurar** archivos o carpetas desde cualquier copia a una carpeta nueva (panel web) y el **servidor completo o mudarlo a otra PC** con `kbcloud-server restore --map ÁREA=CARPETA` (guía `docs/user-guides/copias-y-migracion.md`).

- **Traer desde FileBrowser** (Almacenamiento): encuentra la instalación de FileBrowser Quantum, muestra sus carpetas y su puerto, y permite usarlas como áreas sin copiar o copiarlas; FileBrowser no se modifica (ADR-0035).

- **Credenciales de integración** para otros programas de Castro Labs: una carpeta cada una, solo lectura o escritura, vencimiento y revocación inmediata (ADR-0036).
- **Protección preventiva**: un dispositivo o integración que borra, mueve o renombra cientos de archivos en pocos minutos queda en pausa hasta que un administrador lo revise; la app de Windows detiene la sincronización.

### Fixed
- Panel web: las acciones que el servidor acepta con «202» sin contenido ya no muestran un error falso.

### Added — Fase 11: herramientas de archivos
- **Papelera** con días de conservación configurables, vaciado, restaurar varios y limpieza automática (ADR-0027).
- **Búsqueda avanzada y duplicados** en el panel web (ADR-0028); **ZIP**: comprimir y extraer de forma segura (ADR-0029); **versiones** por carpeta (ADR-0030).
- **Pedir archivos (buzón)**: enlace temporal para que alguien suba a una carpeta sin ver nada, con vencimiento, límites y anulación (ADR-0031).
- **Centro de descargas**: el servidor descarga URLs a tus carpetas con cola, pausa/reanudación, prioridades, límite de velocidad, reintentos, SHA-256 y protección contra SSRF (ADR-0032).
- **Caja fuerte** cifrada por usuario: AES-256-GCM, contraseña aparte, clave de recuperación mostrada una vez, cierre automático; cifrado en el servidor, no de extremo a extremo (ADR-0033).

### Changed — Instaladores
- El instalador único se separa en dos: `KB-CLOUD-VALHALLA-<versión>-Server-Setup-x64.exe` (servidor + panel web + app Admin, en `Archivos de programa\KB-CLOUD`, actualiza una instalación anterior sin tocar el servicio ni los datos) y `KB-CLOUD-VALHALLA-<versión>-Setup-x64.exe` (la app KB-CLOUD para cualquier PC, en `Archivos de programa\KB-CLOUD Client`). Ambos instalan solos el componente .NET 10 si falta.

### Added — Fase 10: backup de fotos y videos (Android)
- **Álbumes familiares** (ADR-0026): creá un álbum, elegí fotos desde la Galería y compartilo con usuarios del servidor (sólo ver, o ver y agregar). Es privado hasta que agregás miembros, quitar a alguien le corta el acceso en el acto y las fotos nunca se copian ni se borran.
- **Ver documentos y escuchar música** en el panel web (ADR-0025): al tocar un PDF, una imagen o un texto se abre en pantalla; al tocar un tema suena la carpeta entera con anterior/siguiente, carátula y volumen, y sigue sonando mientras usás otras secciones. HTML, SVG y demás tipos se descargan, nunca se ejecutan en el panel.
- **Galería** en el panel web y en la app Android (ADR-0024): fotos y videos de una carpeta y todas sus subcarpetas, agrupados por mes, con miniaturas que genera el servidor (guardadas en caché), visor a pantalla completa, búsqueda por nombre (web), descargar y "abrir su carpeta". HEIC y videos se muestran sin miniatura.
- **Backup automático de fotos y videos** desde el teléfono (ADR-0023): elegís la carpeta de la nube y los álbumes; se suben los originales, ordenados por año y mes, cada pocas horas, al sacar fotos nuevas y con "Respaldar ahora". Sólo con Wi-Fi salvo que permitas datos móviles (con aviso), opcionalmente sólo cargando. Nunca borra nada del teléfono; lo ya respaldado no se vuelve a subir, ni tras reinstalar.

### Added — Fase 09: carpetas sincronizadas
- **KB-CLOUD para Windows sincroniza carpetas** de la PC con carpetas de la nube, en los dos sentidos, cada 5 minutos, al cambiar algo y al volver la conexión, también con la ventana cerrada (ADR-0022, guía `sincronizacion.md`).
- Nada se borra para siempre: lo reemplazado o borrado va a la papelera de la nube o a la Papelera de reciclaje (`.kbcloud-trash` en pendrives). Si un archivo cambió en los dos lados se guardan las dos versiones.
- Muchos borrados de golpe esperan tu confirmación; un disco desconectado o una carpeta faltante detienen la sincronización sin tocar nada.

### Added — Conectividad remota (corrección prioritaria)
- **Panel web → Conectividad remota**: estado del servidor, dirección local, dirección de Tailscale, dominio remoto con botón **Comprobar**, diagnóstico de errores, dispositivos conectados (por dónde entran, con **Cerrar sesión**), **código QR** para sumar el teléfono y asistente paso a paso. La app Admin tiene un botón que abre esta sección.
- **Android y Windows eligen solos la mejor conexión** (casa → Tailscale → dominio) y vuelven a elegir al cambiar de Wi-Fi a datos móviles o de red. Indicador **En casa / Fuera de casa / Sin conexión**.
- Android: sin conexión muestra los archivos ya descargados y las transferencias pendientes. Escanear el QR del Panel con la cámara abre KB-CLOUD con todas las direcciones del servidor (el QR no lleva contraseñas). Windows: la ventana de conexión acepta el enlace `kbcloud://…`.
- **Dominio HTTPS opcional** (por ejemplo Cloudflare Tunnel, ADR-0021): los clientes sólo lo usan si el certificado es válido y el servidor demuestra su identidad firmando un desafío (`GET /server/proof`). `kbcloud-server identity export-cert` exporta el certificado para el túnel.
- API: `GET /server/proof`, `GET /admin/connectivity`, `PUT /admin/connectivity/public-url`, `POST /admin/connectivity/check`.

### Fixed — Conectividad remota
- Windows: reintentar un pedido (sesión renovada o cambio de dirección) podía fallar porque se reutilizaba un contenido ya descartado.

### Added — Fase 08 (adelantada): acceso desde afuera
- **Usar KB-CLOUD desde cualquier lugar** (datos móviles, trabajo) mediante **Tailscale**, sin abrir puertos en el router (ADR-0020, guía `acceso-remoto.md`). El Panel (web y app Admin) muestra la dirección de Tailscale y ofrece **Permitir acceso desde afuera**, que crea una regla de firewall aparte que sólo acepta direcciones de Tailscale (`kbcloud-server firewall add --vpn --yes`).
- Android: cada servidor recuerda varias direcciones (casa y Tailscale) y usa la que responda, con la misma huella; las transferencias siguen al cambiar de red.
- API: `GET /admin/system/access` agrega `vpnAddresses` y `vpnFirewallRule`.

### Added — Instalador de Windows
- `KB-CLOUD-VALHALLA-<versión>-Setup-x64.exe` (≈6 MB, NSIS): instala en cualquier PC con Windows 10/11 de 64 bits la app **KB-CLOUD** y, opcionalmente, el **servidor** y la app de administración. Si falta el componente de Microsoft .NET 10 para escritorio, lo descarga de Microsoft y verifica su firma antes de instalarlo. Español, inglés y portugués. Al desinstalar sólo borra los programas: nunca los archivos, la base de datos ni la configuración. `OFFLINE=1 scripts/build-installer.sh` arma la variante sin descarga (≈55 MB). No está firmado digitalmente (Windows SmartScreen avisa).

### Added — Fase 07 (en curso)
- **KB CLOUD ANDROID**: app para el teléfono (Android 10+). Se conecta comparando la huella del servidor, recuerda varios servidores y guarda la sesión protegida por el almacén de claves del teléfono. Explorador con crear carpeta y papelera; subidas (varios archivos) y descargas a Descargas/KB-CLOUD que siguen con la app cerrada, esperan si se corta el Wi-Fi y continúan desde donde quedaron, con notificación de progreso. Mismos textos en español, inglés y portugués.
- Android: **KB-CLOUD aparece en el menú Compartir** de otras apps (una o varias fotos/archivos → elegir carpeta → «Subir aquí»); renombrar, papelera con restaurar, **Abrir** una descarga terminada y espacio usado. APK de prueba reducido (≈3 MB, R8).

### Added — Fase 06 (en curso)
- **KB CLOUD WINDOWS** (`KbCloud.exe`): cliente de escritorio para todos los usuarios de la familia, no sólo administradores. Recuerda varios servidores y se cambia desde la cabecera; explorador con subidas y descargas reanudables (archivos y carpetas, arrastrar y soltar, límite de velocidad); la sesión queda guardada cifrada para el usuario de Windows. Al cerrar la ventana con transferencias en curso, siguen desde el ícono de la bandeja y avisa al terminar. "Mi cuenta" abre el panel web para contraseña, verificación en dos pasos y dispositivos.
- Biblioteca compartida `KbCloud.Wpf`: la app de administración y el cliente usan el mismo explorador, cola de transferencias y conexión segura (ADR-0017).
- Ícono de KB-CLOUD derivado del logo para las apps de Windows.

### Fixed — Fase 05
- Cancelar una subida en curso podía no descartar lo ya enviado (el servidor respondía "ocupado" mientras terminaba la parte interrumpida), y al volver a subir el archivo continuaba desde ahí. Ahora el servidor espera a que termine esa parte y descarta la subida.
- La prueba automática de la app de Windows quedaba colgada al cerrar (pedía confirmar con una transferencia de ejemplo activa).

### Added — Fase 05 (en curso)
- Subida de archivos reanudable (ADR-0016) desde el panel web: botón "Subir archivos" y arrastrar y soltar, progreso por archivo, reintento automático si se corta la conexión, y si se cierra la pestaña basta con volver a elegir el mismo archivo para continuar desde donde quedó. Se pregunta antes de enviar si el nombre ya existe ("Conservar ambos" o "Reemplazar"; el archivo reemplazado va a la papelera). El espacio se reserva al empezar: si no entra, no se envía nada. Se conserva la fecha de modificación original.
- Subida de carpetas completas ("Subir carpeta" o arrastrando la carpeta): se recrea la estructura y, si la carpeta ya existe, se combina con ella; ante varios nombres repetidos se responde una sola vez ("Conservar ambos en todos" / "Reemplazar todos").
- App de Windows: nueva pestaña **Archivos** con explorador completo, cola de subidas y descargas reanudables (archivos y carpetas, arrastrar desde el Explorador), verificación SHA-256 antes de publicar, descargas que nunca sobrescriben archivos locales, y límite de velocidad de subida y descarga.
- Cliente .NET (`KbCloud.Client`): API de archivos, subidas y descargas reanudables con límite de ancho de banda; probado contra el servidor real.
- Acceso desde otras PCs de la casa: el Panel (web y app de Windows) muestra la dirección para entrar desde la red local (p. ej. `https://192.168.1.110:8443/`), avisa si Windows tiene la red marcada como **pública** (motivo habitual de que las otras PCs no puedan entrar) y si falta la regla del firewall. En la app, botón **Permitir acceso desde otras PCs** (pide confirmación y permiso de administrador; la regla sólo vale para la red local y redes privadas). API `GET /admin/system/access`.
- `kbcloud-server firewall add` ahora confirma lo que hizo, acepta `--port` y no duplica la regla si se ejecuta dos veces.
- API: `/files/uploads`, `/files/uploads/{id}` (PUT de partes con `Upload-Offset`), `/files/uploads/{id}/complete`; 6 códigos de error `upload.*`. Verificación SHA-256 opcional al completar.

### Added — Fase 04
- Explorador de archivos (ADR-0014): navegar, crear carpetas, renombrar, copiar y mover (también entre discos), enviar a la papelera, restaurar y descargar, desde el panel web. Nunca se sobrescribe: ante un nombre repetido se ofrece "conservar ambos".
- Permisos por carpeta: el administrador asigna lectura o lectura y escritura por usuario desde Almacenamiento → Permisos. Los invitados sólo pueden leer. Los usuarios estándar ahora ven la sección Archivos.
- Papelera por almacenamiento (`.kbcloud-trash`), recuperable aun sin la base de datos; sólo un administrador puede eliminar definitivamente.
- Un disco desconectado o reemplazado se informa como "no disponible" (`storage.area_unavailable`), nunca como carpeta vacía.
- Cuotas (ADR-0015): límite por usuario (Usuarios → Cuota) y por almacenamiento (Almacenamiento → Cuota), medición del uso real ("Medir ahora", al iniciar y cada 6 h) y una reserva libre que nunca se usa (1 % del disco, entre 256 MiB y 4 GiB). Las copias reservan el espacio antes de escribir: si no entra, no se escribe nada (HTTP 507, `quota.*`). Cada usuario ve "Tu espacio" en Archivos.
- API: `/files/roots|list|stat|download|mkdir|rename|copy|move|trash`, `/files/trash/{id}/restore`, `/admin/files/grants`; 10 códigos de error estables nuevos.

### Fixed — Fase 04
- Panel web en móvil: el menú superior se estiraba ocupando media pantalla cuando había pocas secciones.
- OpenAPI declaraba una licencia propietaria; corregido a Apache-2.0.

### Added — Fase 03
- Panel web de administración (Svelte 5 + TypeScript + Vite) embebido en `kbcloud-server`; guía `docs/user-guides/panel-web.md`.
- Sesiones de navegador con cookies `__Host-kb_at` / `__Secure-kb_rt` HttpOnly + `X-KB-CSRF` (ADR-0011); OpenAPI 0.2.0 con `cookieAuth` y `BrowserSession`.
- App de administración de escritorio WPF (.NET 10, `apps/server-admin`): conexión con verificación de huella, login con 2FA, sesión recordada con DPAPI, panel de métricas, almacenamiento, usuarios, dispositivos, actividad; `--self-test` para el CI de Windows.
- Biblioteca `packages/dotnet/KbCloud.Client` (pinning SPKI, refresh rotativo, i18n compartido) con pruebas de integración contra el servidor Go real (ADR-0012).
- Asistente de primer arranque `KbCloudAdmin.exe --setup` (pide elevación UAC): diagnóstico, administrador, servicio, carpeta opcional, firewall sólo con consentimiento, arranque y huella. Usa la CLI de `kbcloud-server` (`ServerCli`); la contraseña viaja sólo por stdin; conserva instalaciones existentes.
- Eventos en vivo por Server-Sent Events (`GET /api/v1/admin/events`, ADR-0013): el panel se actualiza sin recargar y muestra "En vivo"; la sesión se revalida cada 25 s.
- Métrica de actividad del disco de datos (`dataDirIO`: lectura/escritura por segundo y % ocupado) en la API, el panel y la app WPF.
- Métrica de red (`network`: B/s recibidos/enviados de adaptadores físicos activos) en la API, el panel web y la app WPF. `null` en la primera muestra o si cambian los adaptadores (sin picos falsos).
- QR para activar la verificación en dos pasos (SVG propio con `uqr`, compatible con la CSP; verificado con un decodificador independiente).
- `check-contracts.mjs` verifica que cada clave i18n usada por el panel exista; 110 claves nuevas es/en/pt.
- CI: job del panel (svelte-check, build, árbol limpio, npm audit); binarios de release con el panel embebido.

### Fixed
- App WPF y asistente: contraste ilegible (texto claro sobre fondo blanco, pestañas invisibles).
- `service start`/`service stop` ya no fallan si el servicio ya está en ese estado (el asistente puede reejecutarse).
- Asistente: instala el servicio desde `%ProgramFiles%\KB-CLOUD` (la cuenta LocalService no puede leer `Descargas`).
- Windows: `storage add` antes de `service install` fallaba al dar permisos a `NT SERVICE\KBCloudServer` (la cuenta aún no existe). Guía, mensajes y script de prueba usan el orden correcto.

### Added — Fase 00 (repositorio y arquitectura)
- Monorepositorio con estructura de apps, paquetes, documentación, instaladores y pruebas.
- Contrato OpenAPI 3.1 único (`packages/api-contracts`), validado con Redocly.
- Catálogos i18n centralizados es/en/pt y verificador `scripts/check-contracts.mjs`.
- Sistema de diseño: tokens (oscuro/claro/automático, movimiento reducido), logo oficial y emblema SVG.
- ADR-0001 a ADR-0009, modelo de amenazas, guías de desarrollo, pruebas y rendimiento.
- CI de GitHub Actions: Go (Linux + runner Windows real), contratos, govulncheck, gitleaks, SBOM.

### Added — Fase 02 (usuarios y autenticación)
- Cuentas con roles admin/estándar/invitado, cuotas, deshabilitación y protección del último administrador.
- Argon2id (PHC), política de contraseñas, comandos `init --admin-user` y `user …` (contraseña sin eco o por stdin).
- Login con sesiones por dispositivo, tokens de acceso de 15 min y refresh rotativo con detección de reutilización.
- TOTP opcional con códigos de recuperación; secreto cifrado con AES-256-GCM.
- Limitación de intentos por cuenta e IP sin enumeración de usuarios (429 + Retry-After).
- Endpoints `/auth/*`, `/admin/users`, `/admin/sessions`, `/admin/activity`; `bearerAuth` en el OpenAPI.

### Changed
- `/api/v1/admin/*` ya no se limita a loopback: exige un token de administrador (ADR-0010 reemplaza a ADR-0008).

### Fixed
- Tests de permisos de archivos que fallaban en Windows real (detectado por el CI en `windows-latest`).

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
