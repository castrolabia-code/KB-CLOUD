# Instalar KB-CLOUD en Windows

Hay **dos instaladores**, para Windows 10 u 11 de 64 bits:

| Archivo | Dónde va | Qué instala |
|---|---|---|
| `KB-CLOUD-VALHALLA-<versión>-Server-Setup-x64.exe` | **Sólo** en la PC que guarda la nube (por ejemplo KB-SERVER) | El motor del servidor con el panel web y la app **KB-CLOUD Admin**. Al terminar abre el **asistente de configuración** (o, si ya estaba configurado, la app Admin). |
| `KB-CLOUD-VALHALLA-<versión>-Setup-x64.exe` | En **todas** las PCs desde donde quieras entrar a la nube (también en el servidor, si querés) | La app **KB-CLOUD**: explorar, subir, descargar y sincronizar carpetas. |

Los dos pueden estar instalados en la misma PC: cada uno tiene su carpeta (`Archivos de programa\KB-CLOUD` y
`Archivos de programa\KB-CLOUD Client`) y su entrada en «Aplicaciones».

## Pasos
1. Abrí el instalador. Windows puede mostrar «Windows protegió su PC» porque el instalador **no está firmado
   digitalmente** (Castro Labs todavía no tiene un certificado de firma). Tocá **Más información → Ejecutar de todas formas**
   sólo si lo descargaste de un lugar de confianza.
2. Aceptá el permiso de administrador (hace falta para instalar en «Archivos de programa»).
3. Tocá **Instalar** (podés elegir el acceso directo en el escritorio y la carpeta).
4. **No hay que instalar nada aparte.** Si la PC no tiene el componente de Microsoft **.NET 10 para escritorio**, el
   instalador lo descarga de Microsoft (unos 60 MB, sólo la primera vez; hace falta Internet en ese momento) y comprueba
   que esté firmado por Microsoft antes de instalarlo. Para una PC sin Internet existen las versiones `...-offline.exe`
   (≈50 MB cada una), que ya lo traen.

## Actualizar
Ejecutá el instalador nuevo encima. En el servidor, si el servicio está corriendo, se detiene un momento y vuelve a
arrancar; la configuración, los usuarios y los archivos se conservan.

Si venías del **instalador único anterior** (que traía todo junto):
- En el servidor, el instalador del servidor lo actualiza en el lugar y quita de esa carpeta la app KB-CLOUD vieja;
  instalá también el de la app si la querés usar en esa PC.
- En las demás PCs, el instalador de la app desinstala la versión anterior (te pide confirmación) y se instala en su
  carpeta nueva. Tus sesiones y carpetas sincronizadas se conservan.

## Desinstalar
Desde **Configuración → Aplicaciones → KB-CLOUD VALHALLA (o KB-CLOUD VALHALLA Servidor) → Desinstalar**. Se quitan los
programas y, en el servidor, el servicio y la regla del firewall. **Nunca se borran** tus archivos, las carpetas de
almacenamiento, la base de datos ni la configuración (`C:\ProgramData\KB-CLOUD`). La instalación de FileBrowser no se toca.
