# Integraciones y protección preventiva

> Estado: probado en el entorno de desarrollo. Pendiente de validación real con programas de Castro Labs.

## Conectar otro programa (KB Musiquero, CHIPI, KB ZONA…)
Panel web → **Integraciones y protección** → *Credenciales de integración*:

1. Poné un nombre, elegí el área y la carpeta (por ejemplo `Familia` / `Musica`).
2. Marcá *Puede crear, mover y borrar* solo si el programa lo necesita; si no, queda en solo lectura.
3. Elegí cuándo vence y tocá **Crear credencial**. Copiá el código `kbi_…` y pegalo en el programa: **no se vuelve a
   mostrar**. Si lo perdés, revocalo y creá otro.

La credencial ve **solo** esa carpeta, nunca puede administrar ni entrar a la caja fuerte, y deja de funcionar en el
acto al tocar **Revocar**.

### Para quien programa la integración
- Dirección: `https://<servidor>:8443/api/v1/` (API versión 1, contrato en `packages/api-contracts/openapi.yaml`).
- Cabecera: `Authorization: Bearer kbi_…`. Verificar la huella del certificado del servidor como hacen las apps.
- `GET /api/v1/integration` devuelve el área, la carpeta y si puede escribir.
- Operaciones permitidas: `GET /files/roots|list|stat|download|view|thumbnail|media`,
  `POST /files/mkdir|rename|copy|move|trash` y las subidas reanudables `/files/uploads…`.
  Cualquier otra responde 403 `integration.forbidden`.

## Protección preventiva
Si una PC, un teléfono o una integración borra, mueve o renombra **más de 200 archivos en 10 minutos**, el servidor
lo pone **en pausa**: puede seguir viendo y subiendo, pero no borrar ni mover. Aparece en *Protección preventiva*.

Antes de tocar **Dejar seguir**, revisá en **Actividad** y en la **papelera** qué cambió. Si no lo reconocés (por
ejemplo, nombres raros o archivos cifrados), cerrá la sesión de ese dispositivo en *Dispositivos* o revocá la
integración, y recuperá los archivos desde la papelera o desde una copia de seguridad.

Lo que hagas desde el panel web no se cuenta.
