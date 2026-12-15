# Usar KB-CLOUD desde afuera de casa (datos móviles, trabajo)

KB-CLOUD no se publica en Internet ni toca el router. Para usarlo desde cualquier lugar se usa **Tailscale**, una red
privada cifrada entre **tus** dispositivos. Es gratis para uso personal (hasta 6 personas). Tus archivos siguen
viajando cifrados por KB-CLOUD, y además dentro del túnel de Tailscale.

## 1. En la PC del servidor (KB-SERVER)
1. Descargá Tailscale para Windows desde **tailscale.com/download** e instalalo.
2. Abrilo e iniciá sesión (por ejemplo con tu cuenta de Google). Esa cuenta va a ser la de toda la familia.
3. Abrí **KB-CLOUD Admin** → Panel. En «Acceso desde afuera» aparece una dirección como `https://100.x.y.z:8443/`.
4. Tocá **Permitir acceso desde afuera (Tailscale)** y aceptá el permiso de administrador. Esto crea una regla del
   firewall que deja entrar **sólo** a tus dispositivos de Tailscale. (Por consola, como administrador:
   `kbcloud-server firewall add --vpn --yes`.)

## 2. En el teléfono
1. Instalá **Tailscale** desde Play Store e iniciá sesión con **la misma cuenta**. Aceptá crear la conexión VPN.
2. Dejá Tailscale encendido (podés activarlo siempre desde sus ajustes).
3. **Lo más fácil (código QR):** en la PC abrí el Panel web → **Conectividad remota**. Con la cámara del teléfono
   escaneá el código QR: se abre KB-CLOUD con todas las direcciones del servidor (casa y Tailscale). Si el servidor es
   nuevo en el teléfono, compará la huella y confirmá. El QR no contiene contraseñas.
   *A mano:* nombre del servidor → **Agregar servidor**, escribí `https://100.x.y.z:8443` y **Conectar**; como es el
   mismo servidor (misma huella) la app guarda las dos direcciones.
4. Listo: la app elige sola la mejor conexión (primero la de casa, después Tailscale) y arriba muestra
   **En casa · red local**, **Fuera de casa · Tailscale** o **Sin conexión**. Al cambiar de Wi-Fi a datos móviles
   vuelve a elegir sola, y las subidas y descargas continúan desde donde quedaron.
5. Sin conexión con el servidor, la app muestra los archivos que ya descargaste (en Descargas/KB-CLOUD) y las
   transferencias pendientes, que siguen solas cuando vuelve la conexión.

## 3. En la PC del trabajo u otra PC
Instalá Tailscale con la misma cuenta y KB-CLOUD (instalador de Windows, sólo la app). En la ventana de conexión pegá el
enlace `kbcloud://…` (Panel web → Conectividad remota → Copiar enlace) o escribí `https://100.x.y.z:8443`. La app
recuerda todas las direcciones, usa la mejor y muestra arriba si está en casa, afuera o sin conexión. Si la empresa
bloquea las VPN, no va a funcionar: es una decisión de esa red.

## Seguridad
- Nadie fuera de tu cuenta de Tailscale puede llegar al servidor. No se abre ningún puerto en el router.
- Activá la **verificación en dos pasos** de KB-CLOUD (Mi cuenta) en las cuentas que uses afuera.
- Si perdés el teléfono: desde el panel de KB-CLOUD cerrá su sesión (Dispositivos) y en tailscale.com quitá el equipo.

## Si no conecta desde afuera
- ¿Tailscale está encendido en el teléfono y en KB-SERVER, con la misma cuenta?
- ¿El Panel muestra «Firewall: permitido solo desde tus dispositivos de Tailscale»?
- KB-SERVER tiene que estar prendido y con Internet.

## Opcional: dominio propio con Cloudflare Tunnel (ADR-0021)
Sirve para entrar desde un equipo **sin** Tailscale, con una dirección como `https://nube.tudominio.com`. Antes de
elegirlo, tené en cuenta:
- **Cloudflare ve tus archivos y contraseñas descifrados** al pasar por su red. Con Tailscale, no.
- En el plan gratuito, sus términos piden un servicio pago para **video y archivos grandes**.
- Necesitás un dominio propio (cuesta dinero) y una cuenta de Cloudflare. KB-CLOUD no crea nada de eso por vos.

Si igual lo querés:
1. En KB-SERVER, como administrador: `kbcloud-server identity export-cert --out C:\ProgramData\KB-CLOUD\kbcloud.pem`.
2. Instalá `cloudflared` y creá el túnel hacia `https://127.0.0.1:8443` con `originRequest.caPool` apuntando a ese
   archivo y `originServerName` igual al nombre del certificado. **No uses `noTLSVerify`.**
3. Panel web → Conectividad remota → **Dominio remoto**: guardá `https://nube.tudominio.com` y tocá **Comprobar**.
   Tiene que decir que respondió *este* servidor.
4. Volvé a escanear el QR: ahora incluye el dominio. Los clientes lo usan sólo si no responde la red de casa ni Tailscale,
   y antes de enviar la contraseña comprueban la firma del servidor.
