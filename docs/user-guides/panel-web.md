# Panel web de administración

Disponible desde la versión 0.3.0-dev, incluido en `kbcloud-server`.

## Abrirlo
- En el propio servidor: `https://127.0.0.1:8443/` (o el puerto elegido).
- Desde otro equipo de la red local: la dirección exacta aparece en el **Panel**, en la tarjeta "Acceso desde otras PCs de la casa" (p. ej. `https://192.168.1.110:8443/`).

Si desde otra PC no abre:
1. La red de la PC del servidor tiene que estar como **Red privada** (Configuración → Red e Internet → tu red → Tipo de perfil de red). Si está como pública, el Panel lo avisa.
2. Tiene que existir la regla del firewall: botón **Permitir acceso desde otras PCs** en la app de Windows, o en una terminal de administrador `kbcloud-server firewall add --yes`. La regla sólo permite la red local, sólo en redes privadas; no abre nada hacia Internet ni toca el router.
3. Algunos routers aíslan a los equipos conectados al Wi-Fi (redes de invitados): probá con la red principal o por cable.

La primera vez el navegador avisa que el certificado no es de confianza: es **autofirmado** por tu servidor.
Antes de continuar, compará la huella: en el servidor ejecutá `kbcloud-server identity show` y verificá que
coincida con la que muestra el navegador (detalles del certificado → SHA-256 de la clave pública) o, una vez dentro,
con la del **Panel**. Si no coincide, no ingreses tu contraseña.

## Qué se puede hacer
| Sección | Funciones |
|---|---|
| Panel | Procesador, memoria, memoria del motor, disco de datos, tiempo activo, estado de almacenamientos. Se actualiza cada 5 s. |
| Archivos | Navegar las carpetas autorizadas, crear carpetas, renombrar, copiar y mover (también entre discos), papelera con restaurar, descargar. **Subir archivos o carpetas completas** (botón o arrastrando): progreso por archivo, reintento automático si se corta la red y, si se cierra la pestaña, se retoma eligiendo de nuevo el mismo archivo. Ante un nombre repetido pregunta antes de enviar: conservar ambos o reemplazar (el anterior va a la papelera). |
| Galería | Desde Archivos, botón **Galería**: fotos y videos de la carpeta abierta y de todas sus subcarpetas, del más nuevo al más viejo y agrupados por mes. Tocá una foto para verla grande (flechas ← → para pasar, Esc para cerrar), descargarla o ir a su carpeta. Las miniaturas las arma el servidor la primera vez y después salen al instante. Las fotos HEIC (iPhone) y los videos aparecen sin miniatura; los videos se descargan. |
| Ver y escuchar | En Archivos, tocar un **PDF, imagen o texto** lo abre en pantalla (con Descargar; el PDF también en otra pestaña). Tocar una **canción** reproduce toda la carpeta: barra abajo con anterior/siguiente, pausa, volumen y la carátula (`cover.jpg` o `folder.jpg` de la carpeta); sigue sonando aunque cambies de sección. Otros tipos (Word, HTML, etc.) se descargan. |
| Álbumes | Álbumes familiares: **Crear álbum**, después en Archivos → Galería → **Elegir para un álbum** (o desde una foto abierta, **Agregar al álbum**). En el álbum, escribí el **usuario** de cada familiar y elegí "Puede ver" o "Puede ver y agregar". Es privado hasta que agregás a alguien; **Quitar** le corta el acceso en el acto. Los miembros ven las fotos aunque no tengan acceso a tus carpetas. Quitar fotos o borrar el álbum **no borra ninguna foto**. |
| Más en Archivos | **Buscar** por nombre, tipo, tamaño y fecha; **Duplicados** (mismo contenido); **Comprimir** en ZIP y **Extraer**; **Versiones** de una carpeta con restaurar; **Papelera** con vaciar y restaurar varios; **Pedir archivos**: un enlace temporal para que alguien te suba archivos a esa carpeta sin ver nada más (con vencimiento, límites y botón para anularlo). |
| Descargas | Pegá una dirección (URL) y el servidor la descarga a la carpeta que elijas: cola, pausa/reanudar, prioridad, límite de velocidad, reintentos y comprobación SHA-256. Por seguridad no descarga desde direcciones de tu red interna, y nunca ejecuta lo descargado. |
| Caja fuerte | Archivos guardados cifrados que sólo se abren con una contraseña aparte. Al crearla se muestra **una sola vez** una clave de recuperación: guardala fuera de la nube. Sin la contraseña y sin esa clave **nadie** puede recuperar el contenido. El cifrado lo hace el servidor (no es «de extremo a extremo»). Se cierra sola tras 15 minutos sin uso. |
| Copias de seguridad (admin) | Copias programadas del servidor a otro disco, con verificación y aviso si quedan en el mismo disco; restaurar archivos o carpetas de cualquier fecha a una carpeta nueva. Ver `copias-y-migracion.md`. |
| Almacenamiento | Ver estado (disponible / desconectado / disco distinto), autorizar carpetas existentes, cambiar ubicación si el disco cambió de letra, quitar (no borra archivos), comprobar ahora. |
| Usuarios | Crear, cambiar rol, habilitar/deshabilitar, restablecer contraseña, quitar verificación en dos pasos, eliminar (no borra archivos). |
| Dispositivos | Todas las sesiones abiertas y desconexión remota. |
| Actividad | Registro de inicios de sesión y acciones administrativas (sin contraseñas). |
| Mi cuenta | Cambiar contraseña, activar verificación en dos pasos (con 10 códigos de recuperación), mis dispositivos. |

Temperatura y salud SMART: **no disponibles** en esta versión; no se muestran valores inventados.

## Seguridad
La sesión del navegador usa cookies `HttpOnly` que JavaScript no puede leer y protección contra solicitudes de otros
sitios (ADR-0011). Cerrar sesión revoca la sesión en el servidor.

## Subidas: lo que conviene saber
- El espacio se reserva al empezar; si no entra en la cuota o en el disco, no se envía nada.
- Los datos a medio subir quedan en la carpeta oculta `.kbcloud-uploads` del almacenamiento y se borran solos a los 7 días sin actividad. Nunca se publica un archivo incompleto.
- Nada se sobrescribe sin preguntar. "Reemplazar" mueve el archivo anterior a la papelera.

## App de Windows (KbCloudAdmin)
La pestaña **Archivos** de la app ofrece lo mismo que el panel y además:
- Descarga de varios archivos a una carpeta de tu PC. Si ya existe un archivo con ese nombre en tu PC, el nuevo se guarda como "nombre (2)": nunca se reemplaza nada local.
- Las descargas se escriben primero en `nombre.kbpart` y se renombran sólo al terminar; si se cortan, se retoman.
- Antes de subir se calcula el SHA-256 del archivo y el servidor lo verifica: un archivo dañado en el camino no se guarda.
- **Límite de velocidad** de subida y de descarga (abajo, en Transferencias), para no saturar la red de la casa.
