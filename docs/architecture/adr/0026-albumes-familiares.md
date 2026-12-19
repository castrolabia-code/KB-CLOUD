# ADR-0026 — Álbumes familiares (Fase 10)

**Estado:** aceptado · 2026-12-19 · se apoya en ADR-0014 (archivos y permisos) y ADR-0024 (miniaturas)

## Contexto
La especificación (§15) pide álbumes familiares **privados por defecto**, con miembros, permisos por miembro y
revocación. Los permisos de carpeta (ADR-0014) son por prefijo: para mostrarle a la abuela diez fotos de una carpeta
habría que darle toda la carpeta. Tampoco se quiere duplicar fotos ni moverlas.

## Decisión
1. **Un álbum es una lista de referencias** (área + ruta) a fotos y videos (por extensión, como la galería),
   guardada en SQLite (migración 0006: `albums`, `album_members`, `album_items`). Nunca se copia, mueve ni borra un
   archivo: quitar una foto, un miembro o el álbum entero sólo borra filas.
2. **Privado por defecto**: sólo el dueño lo ve hasta que agrega miembros. Los álbumes ajenos responden
   `album.not_found` (no se revela que existen). Los administradores **no** tienen acceso especial a álbumes ajenos.
3. **Roles**: dueño (todo), `contributor` (ver y agregar fotos que él mismo puede leer; quitar las suyas) y `viewer`
   (ver y descargar). Los invitados pueden ser miembros pero no crear álbumes. Los miembros se agregan **por nombre de
   usuario** (no se expone la lista de usuarios a quien no es administrador). Un miembro puede salir por su cuenta.
4. **Acceso delegado y revisado en cada pedido**: los miembros ven la foto (miniatura vía ADR-0024 o descarga del
   original) sin permiso sobre la carpeta, **con el acceso actual de quien la agregó**: si esa persona pierde el
   permiso, queda deshabilitada o la foto se movió o fue a la papelera, la foto deja de mostrarse
   (`album.item_not_found`). La ruta real sólo la ven el dueño y quien la agregó; los demás, el nombre.
   Revocar un miembro corta el acceso en el acto (no hay copias ni enlaces que sigan valiendo).
5. **Límites**: 10 000 elementos por álbum, 500 por pedido, nombre de hasta 100 caracteres.
6. **Auditoría**: creación, borrado, miembros agregados o quitados y fotos agregadas o quitadas quedan en Actividad.
7. **Panel web**: sección **Álbumes** (lista con portada, detalle con miembros y permisos, visor, quitar del álbum)
   y, en la Galería, **Elegir para un álbum** (varias fotos) o **Agregar al álbum** desde el visor.

## Consecuencias
- No hay enlaces públicos ni acceso sin usuario: compartir es siempre con cuentas del servidor (seguro por defecto).
- Borrar un usuario borra sus álbumes (las filas), nunca sus fotos.
- Android: por ahora los álbumes se ven desde el panel web en el navegador del teléfono; la pantalla propia en la app
  queda pendiente. Favoritos tampoco están todavía.
