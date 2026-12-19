# KB-CLOUD para Windows (`KbCloud.exe`)

La app para todos los de la casa: cada persona entra con su propio usuario (no hace falta ser administrador).

## Primera vez
1. Abrí `KbCloud.exe`. Escribí la dirección del servidor, la que aparece en el **Panel** del servidor en
   "Acceso desde otras PCs de la casa" (por ejemplo `https://192.168.1.110:8443`), o pegá el enlace `kbcloud://…`
   de Panel web → Conectividad remota: así la app guarda también la dirección de Tailscale (y el dominio, si hay)
   y usa la que responda, también fuera de casa. Arriba a la derecha muestra En casa / Fuera de casa / Sin conexión.
2. La app muestra la **huella** del servidor. Compará con la del Panel: si coincide, tocá "Confiar".
   Si alguna vez la app avisa que la clave cambió, no sigas y avisale al administrador.
3. Usuario y contraseña (y el código de verificación si lo activaste). Con "Recordarme" no vuelve a pedirla
   en esta PC: queda guardada cifrada para tu usuario de Windows.

## Uso
- **Archivos**: igual que en el panel web (carpetas, renombrar, copiar, mover, papelera) y además subir y
  descargar carpetas enteras, arrastrar desde el Explorador de Windows y limitar la velocidad.
- **Varios servidores** (por ejemplo, el de tu casa y el de un familiar): "Agregar servidor…" y después se elige
  en la lista de arriba. "Olvidar este servidor" lo quita de esta PC (no borra nada en el servidor).
- **Cerrar la ventana**: si hay transferencias en curso, KB-CLOUD sigue en el área de notificación (junto al reloj)
  y avisa cuando terminan. Para salir del todo: clic derecho en el ícono → "Salir".
- **Sincronizar carpetas**: mantiene una carpeta de la PC igual a una de la nube, con conflictos y borrados
  protegidos (nada se borra para siempre). Ver [sincronizacion.md](sincronizacion.md).
- **Unidad KB CLOUD**: toda la nube como una carpeta del Explorador, con archivos que se descargan al abrirlos.
  Ver [unidad-virtual.md](unidad-virtual.md).
- **Mi cuenta** abre el panel web para cambiar la contraseña, la verificación en dos pasos y ver tus dispositivos.

## Dónde guarda las cosas
- Ajustes y sesión: `%LOCALAPPDATA%\KB-CLOUD\Client` (el estado de cada carpeta sincronizada, en `sync\`). Desinstalar la app no toca nada del servidor.
- Las descargas sin terminar quedan como `nombre.kbpart` en la carpeta elegida y se retoman al volver a descargar.
