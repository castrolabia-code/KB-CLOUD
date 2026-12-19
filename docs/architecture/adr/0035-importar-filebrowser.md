# ADR-0035 — Importación desde FileBrowser Quantum (Fase 12)

**Estado:** aceptado · 2026-12-19 · se apoya en ADR-0013 (áreas), ADR-0014 (archivos), ADR-0034 (copia a carpeta nueva)

## Contexto
El usuario ya tiene FileBrowser Quantum en `C:\FileBrowser` sirviendo la carpeta «Nube Castro». La especificación
prohíbe modificar o eliminar esa instalación, reutilizar sus contraseñas, base de datos o configuración sin un
procedimiento explícito, y alterar archivos originales en la importación sin autorización; pide detectar conflictos
de puertos.

## Decisión
1. **Detección de solo lectura.** Se lee únicamente `config.yaml` (o `config.yml`, hasta 1 MiB) de la carpeta indicada
   (por defecto `C:\FileBrowser`) con `go.yaml.in/yaml/v3`. Se toman `http.port` (o `server.port` en versiones
   anteriores), `http.listen`, `server.sources[].path|name|config.readOnly|config.disabled` (o `server.root` antiguo)
   y la ruta de `server.database` solo para informar que existe. Las rutas relativas se resuelven contra la carpeta de
   FileBrowser. La base de datos **no se abre**: las cuentas se crean de nuevo en KB-CLOUD.
2. **Puerto.** Se informa el puerto de FileBrowser, si hay algo escuchando ahí y si coincide con el de KB-CLOUD. El
   cambio de puerto de KB-CLOUD sigue siendo del asistente / `init --port` / `diagnose`, que ya detectan puertos
   ocupados. Nunca se toca la configuración de FileBrowser.
3. **Dos caminos, a elección del administrador:**
   - *Usar la carpeta como área* (sin copiar): el alta normal de áreas, que agrega el marcador oculto
     `.kbcloud-area.json`. Se pide confirmación explicando ese archivo. Carpetas del sistema no se ofrecen.
   - *Copiar a un área*: `files.ImportTree` en segundo plano a una carpeta nueva (nunca sobrescribe), con cuota y
     auditoría; el original solo se lee y no recibe marcador. Una copia a la vez.
4. **Origen acotado.** La API de copia recibe el índice de la carpeta, no una ruta: el servidor vuelve a leer la
   configuración de FileBrowser y rechaza un origen inexistente o que se superpone con el área de destino.

## Consecuencias
- FileBrowser puede seguir funcionando en paralelo (si los puertos difieren) hasta que el usuario decida retirarlo a mano.
- No se migran usuarios, permisos, enlaces compartidos ni miniaturas de FileBrowser.
- Pendiente de validación real con la instalación del usuario.
