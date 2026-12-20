# Actualizaciones de KB-CLOUD

KB-CLOUD **avisa** cuando hay una versión nueva y **vos decidís** cuándo instalarla. Nada se instala solo.
Cada versión viene con un archivo `kbcloud-update.json` (el *manifiesto*) firmado por quien la publica; el servidor
sólo lo acepta si la firma corresponde a una clave en la que vos confiás, y sólo acepta los instaladores si coinciden
exactamente (tamaño y huella SHA-256) con lo firmado.

## Para quien usa KB-CLOUD

### 1. Confiar en la clave de quien publica (una sola vez)
Panel web → **Actualizaciones** → *Ajustes*:
- **Claves de confianza**: pegá la clave pública que te dio quien publica (empieza con `kbup1:`), una por línea.
  Si la compilación ya trae una clave incorporada, aparece aparte y no hace falta pegarla.
- **Dirección del manifiesto** (opcional): la URL `https://…/kbcloud-update.json` donde se publica. Con
  «Comprobar automáticamente» el servidor la revisa a los 2 minutos de arrancar y una vez por día.

Sin ninguna clave, el servidor no acepta ninguna actualización.

### 2. Ver qué hay de nuevo
- **Comprobar ahora** consulta la dirección configurada.
- **Cargar un manifiesto** sirve si te pasaron los archivos a mano (pendrive, correo): elegí `kbcloud-update.json`.

Se muestran la versión instalada, la disponible, las notas de cambios, quién la firmó y si **la base de datos se va a
actualizar** (en ese caso el servidor hace una copia antes; ver Recuperación).

### 3. Descargar y verificar
**Descargar y verificar** baja los instaladores al servidor y comprueba tamaño y SHA-256. Si alguno no coincide, se
descarta. Si cargaste el manifiesto a mano, poné los instaladores en la misma dirección que indica el manifiesto
(o publicalos junto a él).

### 4. Instalar
- **Servidor**: en el panel, botón **Guardar** junto al instalador del servidor → ejecutalo en la PC del servidor.
  El servicio se detiene unos segundos y vuelve a arrancar con tus datos intactos.
- **App de Windows**: muestra una barra «Hay una versión nueva…» → **Instalar** (pide confirmación, descarga desde tu
  servidor, verifica y abre el instalador). **Más tarde** la oculta hasta la próxima versión.
- **App de Android**: aparece un aviso en la lista de archivos → **Descargar e instalar**. La primera vez Android pide
  permitir que KB-CLOUD instale apps. La versión de Google Play no descarga nada: sólo avisa y se actualiza desde la tienda.
- **Administración (Windows)**: barra de aviso con **Abrir actualizaciones**, que lleva a la sección del panel.

Si la app es más vieja que la mínima que necesita el servidor, el aviso dice que **hay que actualizar** para seguir.

## Recuperación
- **Volver a la versión anterior**: ejecutá el instalador anterior. Tus archivos y ajustes no se tocan.
- **El servidor anterior no arranca** y el registro dice *database schema is newer*: la versión nueva ya actualizó la
  base. Antes de hacerlo, el servidor guardó una copia en `C:\ProgramData\KB-CLOUD\backups\pre-update\`
  (`kbcloud-schemaNNNN-fecha.db`, las 3 últimas):
  1. Detené el servicio KB-CLOUD.
  2. Mové a otra carpeta `kbcloud.db`, `kbcloud.db-wal` y `kbcloud.db-shm` de `C:\ProgramData\KB-CLOUD`.
  3. Copiá la copia más reciente de `pre-update` como `C:\ProgramData\KB-CLOUD\kbcloud.db`.
  4. Iniciá el servicio.
  Lo que cambió en la base desde la actualización (usuarios nuevos, enlaces, etc.) se pierde; los archivos de tus
  áreas no se tocan. Para más seguridad hacé una copia completa (`copias-y-migracion.md`) antes de actualizar.

## Para quien publica versiones
Necesitás `kbcloud-server.exe` (o el binario de Linux) en tu PC. Ejemplos en PowerShell:

1. **Crear la clave** (una sola vez), **fuera de cualquier repositorio Git**:
   ```
   kbcloud-server release keygen --out D:\Claves\kbcloud-update.key
   ```
   Muestra la clave pública `kbup1:…`: es la que se reparte. Guardá una copia de la privada fuera de la PC
   (pendrive en un cajón). Si se pierde, hay que crear otra y repartir la pública nueva; si alguien la copia,
   quitala de todos los servidores.
2. **Firmar una versión**, con los instaladores ya compilados:
   ```
   kbcloud-server release sign --key D:\Claves\kbcloud-update.key --version 0.4.0 --notes notas.txt `
     --out kbcloud-update.json KB-CLOUD-VALHALLA-0.4.0-Server-Setup.exe KB-CLOUD-VALHALLA-0.4.0-Client-Setup.exe KB-CLOUD-VALHALLA-0.4.0-Android.apk
   ```
   El tipo de paquete se deduce del nombre (`*.apk`, `*server-setup*.exe`, `*setup*.exe`). Con `--base-url https://…/`
   las URL apuntan a otra carpeta; si no, a la misma carpeta que el manifiesto. `--min-client` fija la app mínima.
3. **Comprobar** antes de publicar:
   ```
   kbcloud-server release verify --trust kbup1:… kbcloud-update.json
   ```
4. **Publicar** el manifiesto y los instaladores juntos en un servidor https (o entregarlos a mano).

Para incorporar la clave en las compilaciones: `KBCLOUD_UPDATE_KEYS=kbup1:… bash scripts/build-server.sh`.

### Android: firma de publicación y Google Play
- La APK de prueba usa la clave de depuración. Para una APK/AAB firmada, creá tu almacén de claves y un archivo
  `keystore.properties` **fuera del repositorio** con `storeFile`, `storePassword`, `keyAlias` y `keyPassword`, y
  compilá con `KBCLOUD_ANDROID_SIGNING=D:\Claves\keystore.properties`. Sin ese archivo la versión *release* sale sin firmar.
- Para Google Play: `./gradlew -Pkbcloud.play=true :app:bundleRelease` (AAB sin el permiso de instalar paquetes).
  En CI, el AAB se firma sólo si cargaste la clave en los *secrets* del repositorio (`KBCLOUD_ANDROID_KEYSTORE_B64`,
  `KBCLOUD_ANDROID_STORE_PASSWORD`, `KBCLOUD_ANDROID_KEY_ALIAS`, `KBCLOUD_ANDROID_KEY_PASSWORD`).
- Publicar en Play requiere tu cuenta de desarrollador; KB-CLOUD no publica nada por su cuenta.
