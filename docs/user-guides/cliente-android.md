# KB-CLOUD para Android

App para entrar a tu nube desde el teléfono: ver tus carpetas, subir fotos y documentos y descargar archivos.
Funciona en Android 10 o posterior.

## Instalar (versión de prueba)
1. Pasá el archivo `KB-CLOUD-...-android-debug.apk` al teléfono (por cable, o descargalo desde tu PC).
2. Abrilo. Android va a pedir permitir "instalar apps desconocidas" para la app con la que lo abriste: aceptá
   sólo para esta instalación.
3. Esta versión de prueba **no está firmada para publicación** (usa la clave de depuración). Para actualizarla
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
- Tocá una ubicación para entrar; tocá una carpeta para abrirla y un archivo para **Descargar** o enviarlo
  **A la papelera** (si tenés permiso de escritura).
- **Subir archivos** abre el selector del teléfono; podés elegir varios.
- **Transferencias** muestra el progreso. Siguen aunque salgas de la app (verás una notificación); si se corta
  el Wi-Fi esperan y continúan solas desde donde quedaron.
- Las descargas se guardan en **Descargas/KB-CLOUD**.
- Si ya existe un archivo con el mismo nombre, elegís **Conservar ambos** o **Reemplazar** (el anterior va a la
  papelera del servidor; no se borra).
- **Cancelar** una subida la descarta: para continuarla habría que empezar de nuevo.

## Si no conecta
- Revisá que el teléfono no esté con datos móviles y que esté en el mismo Wi-Fi.
- En la PC del servidor, la red tiene que estar como **privada** y la regla del firewall creada (el Panel lo indica).
