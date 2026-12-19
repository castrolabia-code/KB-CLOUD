# ADR-0031 — Buzón de archivos: enlaces para recibir archivos (Fase 11)

**Estado:** aceptado · 2026-12-19 · se apoya en ADR-0014 (archivos), ADR-0015 (cuotas), ADR-0016 (subidas reanudables)

## Contexto
La especificación (§16) pide un enlace temporal para que otra persona suba archivos a una carpeta, con vencimiento,
límite de tamaño y de cantidad, revocación, sin que quien sube vea otros archivos; tokens de alta entropía, cuotas y
límites de frecuencia, y **sin abrir el servidor a Internet** para que funcione.

## Decisión
1. **Enlaces** (`file_requests`, migración 0008) creados por un usuario estándar o administrador sobre una carpeta
   existente en la que puede escribir (`/api/v1/files/requests`). Vencimiento de 1 h a 30 días, hasta 100 GiB y
   10 000 archivos. El dueño ve y revoca los suyos; el administrador, todos.
2. **Token**: 32 bytes de `crypto/rand` (base64url, 43 caracteres), mostrado **una sola vez**; la base guarda sólo su
   SHA-256. La página pública es `https://<servidor>/#/drop/<token>`: el token va en el fragmento (el navegador no lo
   envía al servidor ni en `Referer`) y a la API sólo en la cabecera `X-KB-Drop-Token`, nunca en una URL, así que no
   aparece en los registros.
3. **Rutas públicas sin cuenta** (`/api/v1/drop/…`): ver lo que queda, iniciar, enviar partes, consultar, completar y
   cancelar una subida. Usan el **motor de subidas reanudables** actuando como el dueño del enlace (su acceso y su
   cuota valen), siempre con política «renombrar»: un nombre ocupado queda como «nombre (2)» y **nunca se reemplaza
   nada**. La respuesta no incluye área, carpeta ni nombre final.
4. **Límites**: las subidas pendientes (`drop_uploads`) cuentan contra el tamaño y la cantidad del enlace; las
   comprobaciones de inicio y fin se serializan. Enlace desconocido, vencido, revocado, de un dueño desactivado o
   invitado, o cuya carpeta ya no es accesible: todos responden igual (`drop.not_found`). **20 búsquedas fallidas en
   10 minutos desde una dirección** → 429 `drop.throttled`.
5. **Auditoría**: `drop.created`, `drop.revoked`, `drop.received` (con nombre final y tamaño).

## Modelo de amenazas
- Quien tiene el enlace puede **subir** hasta los límites y nada más: no lista, no descarga, no reemplaza, no conoce
  rutas. Adivinar un token (256 bits) no es factible y además está limitado por dirección.
- Un enlace filtrado permite llenar la cuota del dueño hasta el límite elegido: por eso hay vencimiento, límites y
  revocación inmediata, y se ve cuánto recibió cada enlace.
- Los archivos recibidos **no se ejecutan ni se abren** automáticamente; son archivos comunes en la carpeta.

## Alcance de red
El enlace funciona sólo donde el servidor **ya** es accesible: la red local, Tailscale o el dominio que el
administrador configuró (ADR-0020, ADR-0021). Esta función no abre puertos, no usa UPnP ni toca el router; la
interfaz lo aclara al crear el enlace.

## Consecuencias
- Sin aplicaciones: el buzón vive en el panel web (creación) y en una página pública liviana (envío), que funciona en
  el navegador del teléfono. Las apps de Windows y Android todavía no crean enlaces.
- El límite por dirección se guarda en memoria (se reinicia con el servicio).
- Pendiente de validación real en KB-SERVER y desde un teléfono por Tailscale o dominio.
