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
3. En KB-CLOUD tocá el nombre del servidor → **Agregar servidor**, escribí la dirección `https://100.x.y.z:8443`
   del paso 1.3 y tocá **Conectar**. Como es el mismo servidor, la app lo reconoce (misma huella) y **guarda las dos
   direcciones**: la de casa y la de Tailscale.
4. Listo: en casa o afuera, con Wi-Fi o datos móviles, la app usa la dirección que responda. Las subidas y descargas
   continúan solas al cambiar de red.

## 3. En la PC del trabajo u otra PC
Instalá Tailscale con la misma cuenta y KB-CLOUD (instalador de Windows, sólo la app). Conectate a
`https://100.x.y.z:8443`. Si la empresa bloquea las VPN, no va a funcionar: es una decisión de esa red.

## Seguridad
- Nadie fuera de tu cuenta de Tailscale puede llegar al servidor. No se abre ningún puerto en el router.
- Activá la **verificación en dos pasos** de KB-CLOUD (Mi cuenta) en las cuentas que uses afuera.
- Si perdés el teléfono: desde el panel de KB-CLOUD cerrá su sesión (Dispositivos) y en tailscale.com quitá el equipo.

## Si no conecta desde afuera
- ¿Tailscale está encendido en el teléfono y en KB-SERVER, con la misma cuenta?
- ¿El Panel muestra «Firewall: permitido solo desde tus dispositivos de Tailscale»?
- KB-SERVER tiene que estar prendido y con Internet.
