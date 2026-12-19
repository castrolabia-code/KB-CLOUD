# ADR-0036 — Credenciales de integración y protección preventiva (Fase 12)

**Estado:** aceptado · 2026-12-19 · se apoya en ADR-0006 (tokens opacos), ADR-0014 (permisos), ADR-0022 (sincronización)

## Contexto
La especificación (§20) pide una API versionada para otros productos de Castro Labs (CHIPI, KB ZONA, KB PLAYBOOK,
KB MUSIQUERO PLAYER…) con credenciales independientes, de permisos restringidos y revocables, sin dar acceso
administrativo completo. También (§11) pide pausar cuando se detectan cambios masivos sospechosos.

## Decisión — credenciales de integración
1. **Token opaco `kbi_…`** de 256 bits; se guarda solo su SHA-256 y se muestra una única vez al crearlo. Se usa como
   `Authorization: Bearer`; nunca por cookie.
2. **Una carpeta por credencial** (área + ruta), **solo lectura** o **lectura y escritura**, vencimiento opcional.
   El alcance **reemplaza** cualquier otro permiso: no importa que la haya creado un administrador, la credencial
   nunca es administradora (`Principal.IsAdmin()` es falso y el `files.Actor` lleva `Scope`). Lo que esté fuera de su
   carpeta se responde como inexistente (404), igual que para un usuario sin permiso.
3. **Lista cerrada de operaciones** (API v1): `GET /integration` (qué alcanza), ver/listar/descargar/miniaturas/medios,
   crear carpeta, renombrar, copiar, mover, papelera y subidas reanudables. Todo lo demás —administración, búsqueda
   global, caja fuerte, centro de descargas, buzones, sesiones— responde 403 `integration.forbidden`.
4. Usa la cuenta del administrador que la creó para cuotas e historial (las subidas de ese administrador fuera de la
   carpeta no se le muestran). Revocar es inmediato; una credencial revocada o vencida se puede quitar de la lista.

## Decisión — protección preventiva
1. Se cuentan los cambios destructivos (papelera, mover, renombrar, borrar definitivamente) **por cliente**: cada
   sesión de dispositivo que no sea el navegador (app Windows, Android, CLI) y cada credencial de integración.
2. Más de **200 cambios en 10 minutos** ⇒ el cliente queda **en pausa**: el cambio que cruza el límite se completa y
   los siguientes cambios destructivos responden 423 `protect.paused`. Puede seguir leyendo y subiendo. La pausa se
   guarda en la base (sobrevive a reinicios), se registra en Actividad y emite un evento en vivo.
3. Un administrador la levanta en el panel («Integraciones y protección») después de revisar Actividad y la papelera.
4. El panel web no se cuenta: borrar muchas fotos a mano es una acción deliberada, y un programa malicioso en la PC
   no tiene la cookie de sesión del navegador. La app de Windows detiene la sincronización al recibir `protect.paused`
   en lugar de repetirlo archivo por archivo; además conserva su propio freno de borrados masivos (ADR-0022).
5. Todo lo que va a la papelera sigue recuperable: la pausa limita el daño, la papelera y las copias (ADR-0034) lo
   reparan.

## Consecuencias
- Límite fijo (200/10 min) por ahora; si molesta en usos legítimos se hará configurable.
- Las credenciales no tienen todavía permisos por tipo de operación más finos (por ejemplo «solo subir»).
- Pendiente de validación real: sincronización de Windows con miles de archivos reales para ajustar el límite.
