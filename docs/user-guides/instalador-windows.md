# Instalar KB-CLOUD en Windows

El instalador `KB-CLOUD-VALHALLA-<versión>-Setup-x64.exe` sirve para **cualquier PC con Windows 10 u 11 de 64 bits**.

## Qué instala
- **KB-CLOUD** (siempre): la app para entrar a la nube desde esa PC. Se crea en el menú Inicio.
- **Acceso directo en el escritorio** (opcional).
- **Servidor KB-CLOUD** (opcional): sólo en la PC que guarda los archivos (por ejemplo KB-SERVER). Instala el
  motor y la app de administración; al terminar podés abrir el **asistente de configuración**.

En las demás PCs de la casa dejá el servidor sin marcar: sólo hace falta la app.

## Pasos
1. Abrí el instalador. Windows puede mostrar «Windows protegió su PC» porque el instalador **no está firmado
   digitalmente** (Castro Labs todavía no tiene un certificado de firma). Tocá **Más información → Ejecutar de todas formas**
   sólo si lo descargaste de un lugar de confianza.
2. Aceptá el permiso de administrador (hace falta para instalar en «Archivos de programa»).
3. Elegí los componentes y la carpeta, y tocá **Instalar**.
4. Si la PC no tiene el componente de Microsoft **.NET 10 para escritorio**, el instalador lo descarga de Microsoft
   (unos 60 MB, sólo la primera vez; hace falta Internet) y comprueba que esté firmado por Microsoft antes de instalarlo.
   Si no hay Internet, pedí la versión `...-Setup-x64-offline.exe`, que ya lo trae (≈55 MB).

## Actualizar
Ejecutá el instalador nuevo encima. Si el servidor está corriendo, se detiene un momento y vuelve a arrancar.

## Desinstalar
Desde **Configuración → Aplicaciones → KB-CLOUD → Desinstalar**. Se quitan los programas, el servicio y la regla del
firewall. **Nunca se borran** tus archivos, las carpetas de almacenamiento, la base de datos ni la configuración
(`C:\ProgramData\KB-CLOUD`). La instalación de FileBrowser no se toca.
