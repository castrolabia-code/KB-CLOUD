# ADR-0038 — Avisos de actualización con manifiesto firmado (Fase 14)

**Estado:** aceptado · 2026-12-20 · se apoya en ADR-0002 (Go y SQLite), ADR-0019 (instalador), ADR-0032 (centro de descargas, guarda SSRF), ADR-0034 (copias del servidor)

## Contexto
La especificación (§21) pide avisar de versiones nuevas dejando que **el usuario decida cuándo actualizar**, mostrar la
versión instalada, la disponible y las notas, **verificar criptográficamente** paquetes o manifiestos, validar la
integridad, hacer una copia previa cuando hay migraciones, documentar la recuperación y cuidar la compatibilidad entre
clientes y servidor. También prohíbe ejecutar actualizaciones de origen desconocido, publicar versiones sin
autorización y afirmar firmas digitales que no existen.

## Decisión
1. **Manifiesto firmado con Ed25519** (biblioteca estándar de Go, sin dependencias nuevas). El archivo
   `kbcloud-update.json` es un sobre `{"payload": base64(manifiesto), "signatures": [{"key", "sig"}]}`; la firma cubre
   `"KBCLOUD-UPDATE-V1\n" + payload`. El manifiesto lleva producto, versión, fecha, notas, esquema de base,
   `minClientVersion` y los paquetes (`server-installer`, `client-installer`, `android-apk`) con nombre, URL, tamaño y
   SHA-256. Campos desconocidos, nombres con rutas, tamaños fuera de rango o hashes mal formados se rechazan.
2. **Claves de confianza**: las incorporadas en la compilación (`KBCLOUD_UPDATE_KEYS` → `buildinfo.UpdateKeys`) más
   las que agregue el administrador (máximo 8). **Sin ninguna clave, no se acepta ninguna actualización.** El manifiesto
   guardado se vuelve a verificar en cada lectura: quitar una clave retira la confianza al instante.
3. **La clave privada nunca entra al repositorio**: `kbcloud-server release keygen` se niega a escribir dentro de un
   árbol Git y no sobrescribe; el mantenedor firma en su PC (`release sign`) y puede comprobar el resultado
   (`release verify`). Publicar es decisión del mantenedor: el origen (URL https) es opcional y el manifiesto también
   se puede cargar a mano desde el panel.
4. **El servidor sólo avisa y guarda**: comprueba el origen a los 2 minutos de arrancar y cada 24 h (si está activado),
   y descarga paquetes **sólo cuando el administrador lo pide**, por https, con el cliente protegido contra SSRF, y los
   acepta sólo si coinciden tamaño y SHA-256 firmados. **Nunca instala nada solo.**
5. **Clientes**: `GET /updates` informa versión mínima de app, última versión firmada y paquetes disponibles (los
   usuarios no administradores no ven el instalador del servidor). Windows y Android descargan el paquete **del propio
   servidor**, vuelven a comprobar tamaño y SHA-256 y piden confirmación antes de abrir el instalador.
6. **Compatibilidad**: `minClientVersion` (en `/server/info` y `/updates`) indica la app más vieja que funciona. Las tres
   implementaciones comparan versiones semánticas igual (una pre-versión va antes de su versión final).
7. **Copia previa a migraciones**: si la base tiene un esquema más viejo que el del programa, antes de migrar se copia a
   `backups/pre-update/kbcloud-schemaNNNN-<fecha>.db` (se conservan las 3 últimas). Si la copia falla, el servidor no
   arranca y no toca la base.
8. **Google Play**: Play actualiza las apps por su cuenta y restringe el permiso `REQUEST_INSTALL_PACKAGES`. La
   compilación `-Pkbcloud.play=true` lo quita del manifiesto; esa app sólo avisa que hay versión nueva y no descarga APK.

## Recuperación
- **Volver a la versión anterior**: ejecutar el instalador anterior (los datos no se tocan).
- **Si el servidor anterior no arranca** porque la base ya fue migrada («database schema is newer»): detener el servicio,
  reemplazar `C:\ProgramData\KB-CLOUD\kbcloud.db` por la copia de `backups\pre-update` del esquema correspondiente
  (borrar antes `kbcloud.db-wal` y `kbcloud.db-shm` de esa versión nueva o guardarlos aparte) e iniciar el servicio.
  Los cambios hechos con la versión nueva después de la migración se pierden; por eso conviene, además, la copia
  completa de ADR-0034 antes de actualizar.

## Consecuencias
- No hay firma digital de los instaladores por esto: el manifiesto prueba que el paquete es el que publicó el
  mantenedor, pero Windows sigue mostrando el editor según la firma casera o comercial (ver `firma-casera.md`).
- Si la clave privada se pierde, hay que generar otra y distribuir la clave pública nueva (panel → Actualizaciones).
  Si se filtra, quitarla de inmediato de todos los servidores.
- La entrega automática por Internet depende de que el mantenedor publique en un servidor https propio; mientras
  tanto el flujo manual (cargar manifiesto + paquetes) funciona sin conexión.
