# ADR-0033 — Caja fuerte cifrada (Fase 11)

**Estado:** aceptado · 2026-12-19 · se apoya en ADR-0014 (archivos), ADR-0015 (cuotas), ADR-0016 (subidas reanudables)

## Contexto
La especificación (§8.4) pide una caja fuerte por usuario con cifrado autenticado, un modelo de amenazas, gestión
de claves, recuperación y consecuencias de perder la contraseña definidos; apertura con autorización adicional;
contenido fuera de miniaturas, índices, registros y cachés; y prohíbe anunciar «extremo a extremo» si el servidor
puede ver el contenido descifrado.

## Decisión
1. **Cifrado en el servidor, no de extremo a extremo.** El motor cifra al recibir y descifra al entregar. Se dice así
   en la interfaz, en el contrato OpenAPI (etiqueta `vault`) y en esta guía. Un cifrado en el cliente exigiría
   reimplementarlo en web, Windows y Android; queda como evolución posible (ver «Futuro»).
2. **Claves.** Cada usuario tiene una clave maestra aleatoria de 256 bits. Se guarda envuelta (AES-256-GCM) dos veces:
   - con una clave derivada de la **contraseña de la caja** por Argon2id (m = 64 MiB, t = 3, p = 1, sal de 16 bytes);
   - con una clave derivada de la **clave de recuperación** (256 bits aleatorios, mostrada una sola vez en base32 en
     grupos de 4) por HMAC-SHA256.
   Cada archivo tiene su propia clave aleatoria, envuelta con la maestra. El nombre y la fecha también van cifrados.
   Los datos asociados (AAD) atan cada sobre a su usuario o archivo, así no se pueden intercambiar filas.
3. **Formato del contenido**: AES-256-GCM en segmentos de 64 KiB (esquema STREAM: nonce = índice del segmento +
   marca de último). Detecta cualquier modificación, reordenamiento, truncado o datos agregados; una descarga dañada
   se corta en vez de entregar bytes no autenticados.
4. **Contraseña aparte**, distinta de la de inicio de sesión (se rechaza si coincide), con la misma política de
   fortaleza. Abrir la caja vale **solo para esa sesión de inicio**: se cierra al cerrar sesión, tras 15 minutos sin
   uso o a las 2 horas como máximo. La clave abierta vive solo en memoria y se reinicia con el servicio.
5. **Fuerza bruta**: 5 intentos fallidos pausan la caja 15 minutos (HTTP 429 con `Retry-After`); Argon2 se ejecuta de
   a uno para no agotar la RAM del N4020.
6. **Recuperación**: con la clave de recuperación se fija una contraseña nueva y se emite **otra** clave de
   recuperación; la anterior deja de servir. Cambiar la contraseña no cambia la clave maestra (no hay que
   recifrar los archivos).
7. **Pérdida**: si se pierden la contraseña **y** la clave de recuperación, el contenido es irrecuperable. No hay
   puerta trasera, ni siquiera para el administrador. Crear la caja exige aceptar ese aviso de forma explícita
   (`vault.not_confirmed` si no).
8. **Almacenamiento**: los bloques cifrados van en `.kbcloud-vault/<usuario>/` dentro de un área escribible elegida
   por el usuario (carpetas 0700, sin enlaces, `os.Root`). Esa carpeta es reservada: no aparece en el explorador,
   búsquedas, duplicados, galería, miniaturas, ZIP, versiones ni papelera. Cuenta para la cuota del usuario. Las
   subidas sin terminar se descartan a los 7 días.
9. **Registros**: la auditoría anota acciones (crear, abrir, fallos, recuperar, borrar) con el identificador del
   archivo, nunca su nombre. Las descargas salen como adjunto con `Cache-Control: no-store`.
10. **El administrador no puede abrir la caja de otro usuario**: la API solo actúa sobre la caja propia.

## Modelo de amenazas
**Protege contra:** robo o copia del disco o de una copia de seguridad; otra cuenta de Windows o de KB-CLOUD que
lea la carpeta; un administrador del panel; manipulación de los datos cifrados (se detecta).
**No protege contra:** quien controle el servidor mientras la caja está abierta (malware, administrador de Windows
que lea la memoria del servicio); un equipo cliente comprometido; contraseñas débiles reutilizadas; lo que el
usuario descargue, que queda sin cifrar en su dispositivo (la interfaz lo advierte).

## Consecuencias
- Descargar e incluir un archivo de la caja cuesta CPU (AES-GCM; el N4020 tiene AES-NI). Sin miniaturas ni vista
  previa dentro de la caja, a propósito.
- Las apps Windows y Android todavía no muestran la caja; se usa desde el panel web (que funciona en el teléfono).

## Futuro
Cifrado del lado del cliente (verdadero extremo a extremo) reutilizando el mismo formato STREAM.
