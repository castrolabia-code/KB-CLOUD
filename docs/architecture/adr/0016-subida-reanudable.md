# ADR-0016 — Subida por bloques reanudable

- Estado: aceptado
- Fecha: 2026-12-13
- Fase: 05

## Contexto
Hay que subir archivos de cualquier tamaño (prueba > 4 GB) desde la web y, más adelante, desde las
apps de Windows y Android, por Wi-Fi doméstico que se corta. Una subida interrumpida no puede dejar
archivos a medias a la vista ni perder lo ya enviado. Tampoco puede reemplazar un archivo existente
sin poder recuperarlo, ni saltearse las cuotas (ADR-0015).

## Decisión
**Sesión de subida.** `POST /files/uploads` con carpeta de destino, nombre, tamaño total, política de
conflicto y, opcionalmente, el SHA-256 esperado y la fecha de modificación. El servidor comprueba el
permiso de escritura y **reserva el tamaño total** (disco libre, cuota de área y de usuario). Después
crea la sesión en SQLite (`uploads`) y el archivo parcial `.kbcloud-uploads/<id>.part` dentro del
mismo almacenamiento, para que publicar sea un `rename` atómico en el mismo volumen. La carpeta
`.kbcloud-uploads` es un nombre reservado: no se lista ni se puede abrir por la API.

**Bloques secuenciales e idempotentes.** `PUT /files/uploads/{id}?offset=N`, cuerpo
`application/octet-stream`, hasta 16 MiB por bloque.
- Si `N` es igual a lo recibido, se escribe y se hace `fsync`. Recién entonces se guardan en la base
  el nuevo total y el estado del SHA-256 (serializado con `encoding.BinaryMarshaler`). Así, lo que la
  base declara recibido siempre está en disco.
- Si el bloque ya estaba completo (`N + largo ≤ recibido`), se responde éxito sin escribir:
  reintentar es seguro.
- Cualquier otro desplazamiento responde `409 upload.offset_mismatch` con el valor correcto en la
  cabecera `Upload-Offset`.
- Un bloque cortado a mitad de camino se descarta (se trunca a lo recibido y se vuelve al estado de
  hash guardado).
- Un único bloque a la vez por sesión (`upload.busy`). Las escrituras concurrentes del servidor se
  limitan a `limits.maxConcurrentTransfers` del perfil de rendimiento.

**Publicar.** `POST /files/uploads/{id}/complete` exige recibido = tamaño. Si el cliente dio un
SHA-256, se compara y, si difiere, responde `upload.hash_mismatch` y el parcial se descarta.
Conflicto de nombre:
- `fail` (por defecto) y `rename`, como en ADR-0014.
- `replace`, sólo para subidas: el archivo existente va a la **papelera** (recuperable) y el nuevo
  toma su lugar con `rename`. Nunca hay un instante sin ninguno de los dos.

Se aplican la fecha de modificación pedida y la atribución de cuota.

**Contabilidad (ADR-0015).** Cada bloque escrito suma al delta del área y reduce la reserva en la
misma cantidad. Lo recibido de sesiones abiertas cuenta para la cuota del usuario. Al publicar, el
archivo pasa a `file_usage` sin volver a sumar. Abortar o vencer resta lo recibido.

**Recuperación.**
- Al arrancar, cada sesión abierta se revisa contra su parcial: un sobrante no confirmado se trunca, y
  un faltante (no debería pasar con `fsync`) reinicia la sesión a 0.
- La reserva del resto se restablece sin volver a comprobar los límites, porque ya se concedió.
- Las sesiones sin actividad durante 7 días vencen y su parcial se borra. Es un temporal del servidor,
  no un dato del usuario.
- Un cliente reanuda con `GET /files/uploads/{id}` (o `GET /files/uploads` para listar las suyas) y
  sigue desde `received`.

## Alternativas descartadas
- **tus.io**: protocolo maduro, pero su servidor de referencia agrega dependencias y extensiones que
  no usaríamos. El diseño propio replica sus garantías clave (offset, idempotencia, `Upload-Offset`)
  con unas 400 líneas auditables.
- **Bloques en paralelo / desordenados**: mejor rendimiento en enlaces de alta latencia, pero en una
  LAN doméstica el disco del N4020 es el cuello de botella; el orden secuencial permite el hash
  incremental sin releer.
- **Parciales en la carpeta de datos del servidor**: publicar sería una copia entre volúmenes y no un
  `rename` atómico.

## Consecuencias
- La web no calcula el SHA-256 de archivos grandes (exigiría leerlos enteros en memoria); el
  servidor igual lo calcula y lo devuelve. Las apps nativas sí lo enviarán.
- Pendiente para la Fase 05: límite de ancho de banda por usuario y colas con prioridades del lado de
  los clientes (Windows/Android), y la prueba real > 4 GB en el equipo del usuario.
