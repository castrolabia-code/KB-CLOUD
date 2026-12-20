# KB-CLOUD para Android

App para entrar a tu nube desde el teléfono: ver tus carpetas, subir fotos y documentos y descargar archivos.
Funciona en Android 10 o posterior.

## Instalar (versión de prueba)
1. Pasá el archivo `KB-CLOUD-...-android-preview.apk` (unos 3 MB) al teléfono (por cable, o descargalo desde tu PC).
2. Abrilo. Android va a pedir permitir "instalar apps desconocidas" para la app con la que lo abriste: aceptá
   sólo para esta instalación.
3. Esta versión de prueba **no está firmada para publicación** (usa la clave de depuración; ver `actualizaciones.md`). Para actualizarla
   más adelante a una versión firmada habrá que desinstalarla primero.

## Conectar
1. El teléfono tiene que estar en el **mismo Wi-Fi** que el servidor.
2. Escribí la dirección que muestra el Panel del servidor en «Acceso desde otras PCs de la casa»
   (por ejemplo `https://192.168.1.110:8443`) y tocá **Conectar**.
3. La primera vez aparece la **huella** del servidor. Comparala con la «Huella del servidor» del Panel
   (pantalla Inicio). Si coincide, tocá **Coincide, confiar**. Si no coincide, cancelá.
4. Iniciá sesión con tu usuario. Si dejás marcado «Mantener la sesión iniciada», no te la vuelve a pedir;
   la sesión queda protegida por el almacén de claves del teléfono.

Podés agregar más servidores desde el nombre del servidor arriba a la izquierda.

## Archivos
- Tocá una ubicación para entrar (abajo de «Ubicaciones» ves cuánto espacio usás); tocá una carpeta para abrirla.
- Tocá un archivo (o mantené apretada una carpeta) para **Descargar**, **Renombrar** o enviarlo **A la papelera**
  (renombrar y papelera, si tenés permiso de escritura).
- **Papelera** (arriba) muestra lo que se envió a la papelera en esa ubicación; **Restaurar** lo devuelve a su lugar.
  Si ya hay algo con ese nombre, te ofrece conservar ambos. Desde el teléfono no se borra nada definitivamente.
- **Subir archivos** abre el selector del teléfono; podés elegir varios.
- **Transferencias** muestra el progreso. Siguen aunque salgas de la app (verás una notificación); si se corta
  el Wi-Fi esperan y continúan solas desde donde quedaron.
- Las descargas se guardan en **Descargas/KB-CLOUD**; cuando terminan, **Abrir** las muestra con la app que corresponda.

## Guardar desde otras apps (menú Compartir)
1. En la Galería, Archivos, WhatsApp u otra app, elegí una o varias fotos o archivos y tocá **Compartir**.
2. Elegí **KB-CLOUD** en la lista. Se abre la app con el aviso «Recibiste N archivo(s)…».
3. Entrá a la carpeta donde querés guardarlos y tocá **Subir aquí**. La subida sigue en **Transferencias**,
   aunque cierres la app.
- Si la otra app no permite leer el archivo más tarde, KB-CLOUD guarda una copia temporal en el teléfono hasta que
  termina la subida (se borra sola al terminar o al cancelar).
- Si ya existe un archivo con el mismo nombre, elegís **Conservar ambos** o **Reemplazar** (el anterior va a la
  papelera del servidor; no se borra).
- **Cancelar** una subida la descarta: para continuarla habría que empezar de nuevo.

## Backup de fotos y videos
1. En el explorador abrí la carpeta de la nube donde querés las fotos (por ejemplo `Fotos/Teléfono de Ana`).
2. Tocá el nombre del servidor arriba → **Backup de fotos y videos** → **Dar permiso** (elegí "Permitir todas";
   si das acceso sólo a algunas, se respaldan sólo esas).
3. **Usar la carpeta abierta en el explorador**, marcá los álbumes (la cámara viene marcada) y activá
   **Backup automático**.

Las fotos quedan ordenadas por año y mes (`2026/03/IMG_0001.jpg`) con su fecha original. Se respaldan solas cada
pocas horas, poco después de sacar fotos y con **Respaldar ahora**. Por defecto sólo con Wi-Fi: "Usar también datos
móviles" puede gastar mucho de tu plan. "Sólo mientras se carga" espera al cargador.

- **Nunca se borra nada del teléfono.** Se suben los originales (con su ubicación si diste el permiso) y el servidor
  verifica cada archivo antes de guardarlo.
- Lo que ya está en la nube no se sube de nuevo, ni siquiera si reinstalás la app. Una foto distinta con el mismo
  nombre se guarda aparte, no reemplaza a la otra.
- Android puede demorar el backup para ahorrar batería; la pantalla muestra cuántas faltan y si hubo algún problema
  (por ejemplo, espacio lleno en el servidor).

## Galería
En cualquier carpeta tocá **Galería**: aparecen las fotos y videos de esa carpeta y de todas sus subcarpetas
(por ejemplo, todo lo respaldado), del más nuevo al más viejo, agrupados por mes. Tocá una foto para verla grande;
**Anterior / Siguiente** para pasar, **Descargar** para guardarla en el teléfono y **Abrir su carpeta** para ir a donde
está. Los videos se descargan y se abren con el reproductor del teléfono. Las fotos HEIC aparecen sin miniatura.

## Desde afuera de casa
Con **Tailscale** en el teléfono y en el servidor podés usar KB-CLOUD con datos móviles o desde cualquier Wi-Fi.
Ver la guía [Acceso desde afuera](acceso-remoto.md). La forma más fácil de sumar el servidor es escanear con la cámara el
**código QR** del Panel web (Conectividad remota). La app recuerda todas las direcciones, elige la mejor (casa primero,
después Tailscale, después un dominio si lo configuraste) y vuelve a elegir al cambiar de Wi-Fi a datos. Arriba muestra
**En casa**, **Fuera de casa** o **Sin conexión**; sin conexión podés abrir los archivos que ya descargaste.

## Si no conecta
- Revisá que el teléfono no esté con datos móviles y que esté en el mismo Wi-Fi.
- En la PC del servidor, la red tiene que estar como **privada** y la regla del firewall creada (el Panel lo indica).
