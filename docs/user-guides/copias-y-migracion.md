# Copias de seguridad, restauración y migración

> Estado: probado en el entorno de desarrollo (Linux) y en las pruebas automáticas de Windows del CI.
> **Pendiente de validación real** en KB-SERVER con un disco USB.

## Qué se guarda
Cada copia guarda los archivos de las áreas que elijas, la base de datos (usuarios, permisos, álbumes, historial),
la configuración y —si ponés una contraseña de copias— la clave del servidor cifrada, para que los teléfonos y PCs
sigan reconociéndolo después de restaurar.

Las copias son carpetas comunes: `E:\Copias\KB-CLOUD-Backup\server-xxxxxxxx\2026-12-19_030000\files\…`. Se pueden
abrir con el Explorador. Los archivos que no cambiaron no ocupan lugar de nuevo (enlaces duros, en discos NTFS).

**Regla 3-2-1:** 3 copias de tus datos, en 2 discos distintos, 1 fuera de casa. Una copia en el mismo disco que
los datos no sirve si ese disco se rompe; el panel te avisa cuando pasa.

## Crear un plan (panel web → Copias de seguridad)
1. Conectá un disco externo y creá una carpeta, por ejemplo `E:\Copias`.
2. **Nuevo plan** → destino `E:\Copias` → **Comprobar destino** (dice si está en otro disco y cuánto espacio queda).
3. Elegí las áreas, la frecuencia (diaria a las 03:00 por defecto) y cuántas copias conservar.
4. Poné una **contraseña de copias** y anotala en papel. No se guarda en ningún lado: sin ella las copias no pueden
   restaurar la identidad del servidor (los archivos sí).
5. **Copiar ahora** para hacer la primera. Después corre sola. **Verificar** relee todo y avisa si algo se dañó.

Si el disco está desconectado a la hora programada, la copia falla con «el destino no está disponible» y se
reintenta en el próximo horario. Nunca se escribe en otro lado.

## Recuperar archivos sueltos
**Copias e historial** → elegí una fecha y un área → navegá → **Restaurar**. Siempre se restaura en una carpeta nueva
(por ejemplo «Fotos (copia del 2026-12-18 03.00)»); nunca se pisa nada de lo que tenés ahora.

## Restaurar el servidor completo o mudarlo a otra PC
Se hace desde una consola de administrador, con el servicio detenido. Ejemplo: la PC vieja murió, la copia está en
`E:\Copias` y en la PC nueva los datos van a ir a `D:\Nube`.

1. Instalá KB-CLOUD Server en la PC nueva **sin** hacer el asistente inicial (o con el servicio detenido y la
   carpeta de datos vacía).
2. Buscá la copia más nueva en `E:\Copias\KB-CLOUD-Backup\server-…\`.
3. Ejecutá:
   ```
   "C:\Program Files\KB-CLOUD\kbcloud-server.exe" restore --from "E:\Copias\KB-CLOUD-Backup\server-5f8f2736\2026-12-19_030000" --map Familia=D:\Nube\Familia --copy-files
   ```
   - Pide la contraseña de copias (no se escribe en la línea de comandos).
   - `--map ÁREA=CARPETA`: nueva ubicación de cada área (nombre o ID). La carpeta tiene que existir y, con
     `--copy-files`, estar vacía.
   - Sin `--copy-files`, el área se usa donde está (por ejemplo, el mismo disco de datos conectado a la PC nueva con
     otra letra): se comprueba su marcador.
   - `--no-identity`: genera una clave nueva (los dispositivos se vinculan de nuevo).
   - `--keep-sessions`: mantiene las sesiones abiertas (solo si se restaura la identidad).
4. Arrancá el servicio (`kbcloud-server service start`). La huella es la misma, así que los teléfonos y PCs se
   reconectan solos si la dirección no cambió.

Antes de escribir nada, `restore` comprueba la contraseña, la versión y los destinos; si algo no está bien, no toca
nada. Al terminar deja un informe en `logs\restore-*.json` dentro de la carpeta de datos.

`kbcloud-server backup verify --snapshot CARPETA` relee una copia sin restaurarla.

## Traer tus carpetas de FileBrowser
Panel web → **Almacenamiento** → **Traer desde FileBrowser**. Escribí la carpeta donde está FileBrowser (por defecto
`C:\FileBrowser`) y tocá **Buscar**. KB-CLOUD lee solo su `config.yaml` y muestra las carpetas que sirve (por ejemplo
«Nube Castro») y su puerto. Para cada carpeta podés:

- **Usar esta carpeta (sin copiar)**: KB-CLOUD la usa donde está. Agrega un archivo oculto `.kbcloud-area.json` para
  reconocer el disco; nada más cambia.
- **Copiar a KB-CLOUD**: copia todo a una carpeta nueva dentro de un área; la original queda igual.

FileBrowser, su base de datos y sus usuarios no se tocan: podés seguir usándolo mientras probás. Si los dos usan el
mismo puerto, el panel lo avisa; el puerto de KB-CLOUD se elige en el asistente de instalación.
