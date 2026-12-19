# ADR-0023 — Backup de fotos y videos en Android (Fase 10)

**Estado:** aceptado · 2026-12-19 · se apoya en ADR-0016 (subida reanudable) y ADR-0018 (app Android)

## Contexto
La especificación (§14.3–14.4) pide respaldar fotos y videos del teléfono: manual y automático, por álbum, originales,
sólo Wi-Fi o también datos móviles, sólo cargando, reintentos, detección de lo ya respaldado, verificación de
integridad y estado, **sin borrar nunca fotos del teléfono** y advirtiendo el consumo de datos. Android limita el
trabajo en segundo plano: no se puede prometer ejecución continua.

## Decisión
1. **Permisos mínimos** (scoped storage): `READ_MEDIA_IMAGES` y `READ_MEDIA_VIDEO` (Android 13+),
   `READ_EXTERNAL_STORAGE` sólo hasta Android 12, `READ_MEDIA_VISUAL_USER_SELECTED` para el acceso parcial de
   Android 14 (se respaldan sólo las fotos elegidas y se avisa) y `ACCESS_MEDIA_LOCATION` con
   `MediaStore.setRequireOriginal` para subir el **original con su ubicación**. Nunca "todos los archivos".
2. **Destino**: la carpeta de la nube abierta en el explorador (con permiso de escritura); dentro, `año/mes` según
   la fecha en que se tomó la foto (o la del archivo si el teléfono no la sabe). El servidor guarda esa fecha.
3. **Qué se sube**: los álbumes (buckets de MediaStore) elegidos; la primera vez se preselecciona "Camera". Videos
   opcionales (por defecto sí). Lo más nuevo primero.
4. **Ya respaldado**: un registro local en SQLite (`backup.db`) por versión (`id + tamaño + fecha`): una foto editada
   se respalda de nuevo. Si el registro se perdió (reinstalación), un archivo con el mismo nombre y tamaño en la carpeta
   del mes se reconoce y no se vuelve a subir. Uno con el mismo nombre y otro contenido **no se pisa**: se guarda con
   otro nombre (`IMG_0001 (2).jpg`). Cambiar el destino empieza el registro de nuevo (no borra nada).
5. **Integridad**: cada archivo se sube con la subida reanudable (SHA-256 calculado en el teléfono y verificado por el
   servidor antes de publicar) y recién entonces se anota como respaldado. Una pasada cortada sigue donde quedó.
6. **Cuándo** (WorkManager): cada 6 horas, ~30 s después de que aparezcan fotos o videos nuevos (disparador de
   contenido de MediaStore, se rearma en cada pasada) y con "Respaldar ahora". Siempre con las condiciones elegidas:
   red sin costo (Wi-Fi) salvo que se permitan datos móviles (con advertencia), opcionalmente sólo cargando, y nunca con
   batería baja. Una pasada por vez; notificación de progreso en primer plano cuando Android lo permite.
7. **Errores**: problemas pasajeros (sin red, servidor apagado) se reintentan; los definitivos (cuota llena, carpeta
   sin permiso, sesión vencida) detienen la pasada, quedan en la pantalla y se avisan con una notificación. Una foto
   borrada del teléfono mientras se leía se saltea y se reintenta.

## Consecuencias y límites
- **Compresión opcional**: no implementada todavía (se suben siempre originales). Cuando se haga, será una copia aparte
  y nunca reemplazará el original del teléfono.
- No hay "liberar espacio" (borrar del teléfono lo ya respaldado): fuera de alcance por la regla de no borrar.
- Android puede postergar las pasadas por ahorro de batería; el backup no es instantáneo ni continuo.
- La detección tras reinstalar compara nombre y tamaño, no contenido.
- **Pendiente de validación real**: teléfono físico (permisos, acceso parcial de Android 14, ubicación en las fotos,
  disparador de fotos nuevas, Wi-Fi ↔ datos, carga, miles de fotos).
