# ADR-0015 — Cuotas y reservas de espacio

- Estado: aceptado
- Fecha: 2026-12-13
- Fase: 04

## Contexto
Antes de habilitar la subida (Fase 05) hace falta impedir que una escritura llene el disco o supere
la cuota de un usuario o de un área, también cuando varias escrituras ocurren a la vez. El disco es la
fuente de verdad (ADR-0014): los archivos pueden cambiar por fuera de KB-CLOUD (Explorador de Windows,
FileBrowser), y los archivos existentes no tienen "dueño".

## Decisión
Toda escritura que agrega bytes (copia ahora, subida después) pide antes una **reserva** por el tamaño
total. La reserva se concede sólo si se cumplen, bajo un mismo candado, las tres condiciones; si no, la
operación falla sin escribir nada:

1. **Disco libre (siempre):** espacio libre del volumen − todas las reservas en curso − tamaño ≥ piso
   de seguridad (1 % del volumen, mínimo 256 MiB, máximo 4 GiB). Error `quota.disk_full`.
2. **Cuota del área** (`storage_areas.quota_bytes`, opcional): uso del área + reservas del área +
   tamaño ≤ cuota. Error `quota.area_exceeded`.
3. **Cuota del usuario** (`users.quota_bytes`, opcional, también para administradores si se fija):
   bytes atribuidos al usuario + sus reservas + tamaño ≤ cuota. Error `quota.user_exceeded`.

Los tres responden HTTP 507. La reserva se libera al terminar (con éxito o no); con éxito, los bytes
escritos se registran.

**Uso del área = medición + delta.** Un recorrido en segundo plano (`os.Root`, sin seguir enlaces,
incluye la papelera, con pausas para no cargar el N4020) mide el tamaño real al arrancar y cada 6 h, o
a pedido del administrador. Entre mediciones, lo que escribe o purga KB-CLOUD se suma o resta a un
delta. Lo que cambie por fuera se refleja en la siguiente medición. Sin medición todavía, la cuota del
área no se puede comprobar y la escritura se rechaza sólo si hay cuota fijada (`quota.area_exceeded`
con mensaje "uso aún no medido"): no se adivina.

**Atribución por usuario = registro de lo escrito por KB-CLOUD.** La tabla `file_usage` guarda, por
archivo escrito a través de KB-CLOUD, quién lo escribió y su tamaño. Renombrar y mover reescriben el
prefijo de ruta; la papelera mueve las filas bajo `.kbcloud-trash/<id>/item` (lo que está en la
papelera sigue ocupando y contando); restaurar las devuelve; purgar las borra. La medición periódica
también reconcilia: quita filas de archivos que ya no existen y corrige tamaños cambiados por fuera.
Los archivos que existían antes de KB-CLOUD no cuentan para ningún usuario (sí para el área).

En sistemas de archivos que no distinguen mayúsculas (Windows), la clave de ruta se guarda en
minúsculas para que `Fotos/a.jpg` y `fotos/A.JPG` sean la misma fila.

## Alternativas descartadas
- **Recorrer el disco en cada escritura:** exacto pero impracticable en discos de 1–2 TB en un N4020.
- **Carpeta personal por usuario y medir su tamaño:** obliga a una estructura de carpetas que el
  usuario no eligió y no encaja con las carpetas compartidas existentes ("Nube Castro").
- **Cuotas por carpeta:** se posponen; los permisos por carpeta ya limitan dónde se escribe.

## Consecuencias
- Una escritura concurrente nunca puede usar el mismo espacio que otra: las reservas se suman.
- El uso por usuario es exacto para lo que pasó por KB-CLOUD y converge con la medición para los
  cambios externos; el panel muestra cuándo fue la última medición.
- Reservas en memoria: un reinicio las pierde junto con las operaciones en curso, que también se
  pierden (los temporales `.kbtmp-` se ignoran y no cuentan para nadie).
