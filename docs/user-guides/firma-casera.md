# Firmar los instaladores con la firma casera de Castro Labs

Los instaladores de KB-CLOUD no traen una firma comercial (cuesta cientos de dólares por año y el servicio barato de
Microsoft no está disponible en todos los países). La **firma casera** es gratis y usa sólo lo que trae Windows:

- El permiso de administrador muestra **«Castro Labs»** en vez de «Editor desconocido».
- Windows avisa si alguien modificó el instalador después de firmarlo.
- Sirve **sólo en las PCs donde la marques como confiable** (las de tu casa u oficina).
- No quita del todo el cartel azul de SmartScreen en archivos **bajados de Internet**. Si pasás el instalador por
  pendrive o por la red de casa, normalmente no aparece; también podés tocar **Propiedades → Desbloquear**.

Archivos (carpeta `packages/installer/windows/firma-casera/`, o el ZIP `KB-CLOUD-firma-casera.zip`):
`firmar.cmd`, `firmar.ps1`, `confiar.cmd`, `confiar.ps1`.

## 1. Firmar (en tu PC principal, una vez por cada versión nueva)
1. Poné en una misma carpeta los 4 archivos y los instaladores `KB-CLOUD-...exe`.
2. Doble clic en **firmar.cmd**. La primera vez crea el certificado «Castro Labs (firma casera KB-CLOUD)» en tu
   usuario de Windows (dura 10 años). Su clave privada **no se puede copiar** y nunca sale de esa PC.
3. Firma los instaladores, deja al lado **CastroLabs-firma.cer** (la parte pública) y muestra la **huella**. Anotala.

Si reinstalás Windows en esa PC se pierde la clave: `firmar.cmd` crea otra y hay que repetir el paso 2 en cada PC.

## 2. Confiar (en cada PC donde instales, también en la que firmó)
1. Copiá `confiar.cmd`, `confiar.ps1` y `CastroLabs-firma.cer` a esa PC.
2. Doble clic en **confiar.cmd** y aceptá el permiso de administrador.
3. Comprobá que la huella sea la que anotaste y escribí `SI`.

`confiar` sólo acepta el certificado de Castro Labs y sólo si sirve **únicamente para firmar programas**: no puede
usarse para sitios web ni correo. Para deshacerlo: `confiar.cmd -Quitar`.

## Comprobar
Clic derecho en el instalador → **Propiedades → Firmas digitales**: debe aparecer «Castro Labs (firma casera
KB-CLOUD)» y, en Detalles, «Esta firma digital es correcta».

> Estado: escrito y revisado, **pendiente de validación real** en Windows (este entorno no tiene PowerShell).
