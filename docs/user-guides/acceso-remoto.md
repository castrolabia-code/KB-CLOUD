# Usar KB-CLOUD desde afuera de casa (datos móviles, trabajo)

Hay dos formas. La principal no depende de nadie: **conexión directa** a tu servidor a través de tu router.

# A. Conexión directa (sin intermediarios) — recomendada

El teléfono, o cualquier computadora, entra directo a tu servidor por Internet. Sin cuentas ni programas de terceros.
Lo único que KB-CLOUD no puede hacer por vos es abrir el puerto en tu router: se hace una sola vez, a mano.

**Necesitás** que tu proveedor de Internet te dé una IP pública (la mayoría lo hace). Si usa **CGNAT**, la conexión
directa no puede funcionar: pedile una «IP pública» o usá la forma B.

## A1. En la PC del servidor
1. Panel web → **Conectividad remota** → «Desde afuera: conexión directa».
2. Tocá **Preguntarle la dirección a mi router**. Si el router responde, completa tu IP pública y te avisa si es CGNAT.
   Si no responde, entrá a la página del router (suele ser `http://192.168.1.1`) y copiá la «IP WAN» o «IP pública».
3. En el **router**, buscá «Reenvío de puertos», «Port forwarding», «NAT» o «Servidor virtual» y creá una regla:
   protocolo **TCP**, puerto externo **8443**, IP interna **la de esta PC** (la que muestra el panel, por ejemplo
   `192.168.1.110`), puerto interno **8443**. Conviene reservarle a esta PC siempre la misma IP («reserva DHCP»).
4. En **KB-CLOUD Admin** tocá **Permitir conexión directa (puerto del router)** y aceptá el permiso de administrador.
   Crea una regla del firewall de Windows que sólo vale mientras la PC está en la red de tu casa.
   (Por consola, como administrador: `kbcloud-server firewall add --internet --yes`.)
5. En el panel, tildá **Permitir entrar desde Internet** y **Guardar**.
6. En **Mi cuenta**, activá la **verificación en dos pasos** (con una app de códigos en el teléfono). Desde afuera
   no se puede iniciar sesión sin ella.

## A2. En el teléfono
1. Estando en casa, escaneá con la app KB-CLOUD el **código QR** de Conectividad remota (ya incluye la dirección
   de afuera). Iniciá sesión.
2. Apagá el Wi-Fi y abrí tus archivos con datos móviles. Arriba dice **Fuera de casa · por Internet**.
   La app elige sola: en casa usa la red local, afuera la conexión directa.

## A3. Desde cualquier computadora (trabajo, etc.)
Abrí en el navegador la dirección del panel, por ejemplo `https://TU-IP:8443/`. La primera vez el navegador avisa que
el certificado no es de una autoridad conocida: es el de tu propio servidor. Comprobá que la **huella** coincida
con la que muestra el panel en casa y continuá. O instalá la app KB-CLOUD para Windows y agregá esa dirección.

## Qué protege a tu servidor
- Desde Internet sólo se entra con usuario, contraseña **y** código de dos pasos; tras varios intentos fallidos la
  cuenta se bloquea un rato.
- La **administración** (usuarios, áreas, ajustes) sólo funciona desde la red de casa.
- Todo viaja cifrado (HTTPS) y las apps comprueban la huella del servidor: nadie puede hacerse pasar por él.
- Si apagás «Permitir entrar desde Internet», el servidor rechaza todo lo que llegue de afuera aunque el puerto
  siga abierto. Para cerrar del todo, borrá la regla del router.

## Si tu IP cambia
Muchos proveedores cambian la IP de vez en cuando (por ejemplo al reiniciar el router). Volvé a tocar
**Preguntarle la dirección a mi router**, guardá y escaneá el QR de nuevo en casa. Si tu router tiene **DDNS**
(un nombre fijo como `minube.ddns.net`), usá ese nombre en lugar de la IP y no hay que hacer nada más.

## Si no conecta desde afuera
- El diagnóstico del panel dice si falta la regla del firewall.
- Revisá que el reenvío del router apunte a la IP actual de la PC y al puerto correcto.
- Si el router dice que su IP WAN empieza con 100.64–100.127, o es 192.168.x / 10.x, hay CGNAT u otro módem adelante:
  hay que pedir IP pública o poner el módem del proveedor en modo «bridge».
- Probalo con datos móviles: desde el Wi-Fi de tu casa muchos routers no dejan usar la IP pública.

# B. Alternativa: Tailscale (sólo si no podés abrir el puerto)

Tailscale es un programa aparte, gratis para uso personal, que une tus dispositivos sin abrir puertos. Sirve si tu
proveedor usa CGNAT.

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
