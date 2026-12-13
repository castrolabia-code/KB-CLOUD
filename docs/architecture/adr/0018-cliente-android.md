# ADR-0018 — Cliente Android (KB CLOUD ANDROID)

**Estado:** aceptado · **Fecha:** 2026-12-13 · **Fase:** 07

## Contexto
La Fase 07 pide una app Android para la familia con la misma API, la misma confianza por huella (ADR-0004)
y transferencias que sobrevivan a cortes de red y al cierre de la app, sin depender de servicios de Google.

## Decisión
- **Kotlin + Jetpack Compose (Material 3)**, `apps/android`, Gradle 9.9.4 con wrapper validado en CI.
  minSdk 29 (Android 10), targetSdk 36, compileSdk 37.2 (exigido por las bibliotecas AndroidX/OkHttp actuales).
  Paquete `com.castrolabs.kbcloud`.
- **Núcleo sin Android** (`core/`): `KbApi` bloqueante sobre OkHttp, espejo del cliente .NET (login con
  `deviceKind: android`, refresh rotativo, códigos de error estables, subida por partes verificada con
  SHA-256, descarga con `Range` + `If-Range` en formato fecha HTTP). Se prueba en la JVM contra el binario
  real del servidor (`KBCLOUD_SERVER_BIN`).
- **TLS**: `PinnedTrustManager` acepta sólo la clave SPKI confirmada por el usuario; el nombre de host no se
  verifica porque se compara la clave (el servidor se alcanza por IP de la LAN). La primera conexión
  (`probe`) sólo pide `/server/info`, que es público, y exige que la clave presentada coincida con la que el
  servidor declara; después el usuario compara la huella con la del Panel. Si cambia la clave de un
  servidor conocido, se avisa y la sesión anterior se descarta.
- **Sesión**: el refresh token se cifra con AES-256-GCM con una clave del **Android Keystore** (no
  exportable) y el id del servidor como dato asociado. "No mantener la sesión" lo deja sólo en memoria.
  Sin copias de seguridad ni transferencia entre dispositivos (`allowBackup=false` + reglas de extracción).
- **Transferencias** en **WorkManager**: cada una es un trabajo con red requerida, reintento exponencial y
  notificación en primer plano (`dataSync`). Las subidas retoman desde el último byte confirmado por el
  servidor (se vuelve a calcular el SHA-256 del archivo, que identifica la sesión); los documentos elegidos
  conservan el permiso de lectura (`takePersistableUriPermission`) hasta terminar. Las descargas van a
  `Descargas/KB-CLOUD` vía MediaStore, ocultas (`IS_PENDING`) hasta completarse, y continúan desde lo ya
  escrito si el archivo no cambió en el servidor. Cancelar es explícito: descarta la sesión de subida en el
  servidor o el archivo parcial. Ante un nombre repetido se ofrece "Conservar ambos" o "Reemplazar" (el
  anterior va a la papelera), como en las demás apps.
- **Textos**: los mismos catálogos `packages/i18n/locales` se empaquetan como assets; `check-contracts`
  verifica las claves usadas en Kotlin.
- **Pruebas**: unitarias, integración contra el motor real y un recorrido de pantallas con Robolectric
  (conectar → comparar huella → iniciar sesión → explorar → encolar una descarga) que guarda capturas PNG.

## Consecuencias
- APK de depuración en CI (firmado sólo con la clave de depuración). La firma de versión requiere un
  almacén de claves fuera del repositorio (`keystore.properties`, ignorado por Git): pendiente para la Fase 14.
- No hay prueba en teléfono real todavía (sin emulador acelerado en el entorno): **pendiente de validación real**.
- El recálculo del SHA-256 al reanudar una subida grande cuesta tiempo de lectura en el teléfono; se acepta
  a cambio de no confiar en un estado local que podría no corresponder al archivo.
- Pendiente: subida de carpetas, renombrar/mover, papelera y permisos desde la app, vinculación por QR (Fase 08).
