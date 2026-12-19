# ADR-0032 — Centro de descargas (Fase 11)

**Estado:** aceptado · 2026-12-19 · se apoya en ADR-0014 (archivos), ADR-0015 (cuotas), ADR-0016 (subidas reanudables)

## Contexto
La especificación (§17) pide descargar URLs HTTP/HTTPS al servidor con destino elegido, cola persistente,
pausa/reanudación, prioridades, límite de velocidad, reintentos, verificación de hash y registro de resultados; sin
evadir DRM ni autenticación; prevenir SSRF validando URLs y redirecciones y bloqueando por defecto destinos internos,
loopback, link-local y protocolos no autorizados; y no ejecutar nunca lo descargado.

## Decisión
1. **Cola persistente** (`downloads`, migración 0009) por usuario (estándar o administrador; el invitado no). El
   servidor la procesa en segundo plano: **2 descargas a la vez** (el N4020 tiene 2 núcleos), por prioridad
   (alta/normal/baja) y orden de llegada. Sobrevive a reinicios: lo que estaba corriendo vuelve a la cola.
2. **Los datos pasan por el motor de subidas reanudables** actuando como el usuario: valen su acceso a la carpeta,
   su cuota, `os.Root`, el SHA-256 opcional (si no coincide, el archivo **no se publica**) y la política «renombrar»:
   un nombre ocupado queda como «nombre (2)», **nunca se reemplaza nada**. Cada bloque de 4 MiB queda en disco
   (fsync) antes del siguiente. Esas sesiones se marcan `kind='download'` (las del buzón, `kind='drop'`) y no se
   ofrecen a las apps para reanudar.
3. **Reanudación** con `Range` + `If-Range` (ETag fuerte o Last-Modified): si el sitio no la admite o el archivo
   cambió, empieza de cero. Una respuesta sin tamaño se guarda primero en `cache/downloads` del directorio de datos
   (hasta 4 GiB) y luego se importa igual.
4. **Pausa, reanudación, cancelación** (borra lo parcial; la entrada queda como cancelada), cambio de prioridad y de
   **límite de velocidad** (por descarga, también en curso). **Reintentos** automáticos ante errores de red, 5xx, 408
   y 429: hasta 5 intentos con espera creciente (15 s, 30 s, 60 s…); un sitio que deja de mandar datos 90 s cuenta
   como error de red. 4xx, destino bloqueado, hash distinto o falta de espacio fallan sin reintentar.
5. **Registro**: la lista conserva el resultado de cada descarga (nombre final, tamaño, error estable + detalle)
   hasta que el usuario lo limpia; la auditoría guarda `download.created/finished/failed/cancelled` con la URL
   **sin la parte de consulta** (puede llevar firmas).

## SSRF
- Sólo `http`/`https`, sin usuario ni contraseña en la URL (terminarían en la base y los registros), máx. 2048
  caracteres. `localhost` y direcciones literales prohibidas se rechazan al crear (`download.blocked`).
- La comprobación definitiva se hace **al conectar, sobre la IP efectivamente marcada** (`net.Dialer.Control`): un
  nombre que resuelve —o re-resuelve— a una dirección interna se rechaza, y lo mismo vale para cada redirección
  (máx. 10, nunca de https a http).
- **Siempre bloqueadas**: loopback, no especificada, link-local (incluye 169.254.169.254 de metadatos), multicast,
  rangos reservados y de documentación, NAT64 y 6to4 (que encapsulan IPv4). **Bloqueadas por defecto**: redes
  privadas (10/8, 172.16/12, 192.168/16, fc00::/7) y 100.64/10 (CGNAT, Tailscale). El administrador puede permitir
  estas últimas con `"downloads": {"allowPrivateNetworks": true}` en `config.json`.
- No se usa el proxy del entorno (ocultaría el destino real). TLS se verifica siempre. Sin descompresión automática:
  se guardan los bytes exactos.
- No se evade nada: sin cookies, sin credenciales, un `User-Agent` genérico. Lo que exige iniciar sesión, falla.

## Ejecución
Los archivos descargados son archivos comunes en la carpeta: el servidor nunca los abre, ejecuta ni descomprime.

## Consecuencias
- Sólo en el panel web; las apps de Windows y Android no tienen todavía la pantalla de descargas.
- La velocidad máxima es por descarga, no global.
- Pendiente de validación real en KB-SERVER con descargas grandes desde Internet (aquí se probó con un servidor
  local: corte a los 6 MB y reanudación con `Range`, hash correcto e incorrecto, sin tamaño, redirecciones, 404,
  pausa, límite de velocidad y cancelación).
