# ADR-0025 — Visor de documentos y reproductor de música en el panel web (Fase 10)

**Estado:** aceptado · 2026-12-19 · se apoya en ADR-0014 (archivos y permisos)

## Contexto
La especificación (§15) pide ver PDF, imágenes y texto sin descargarlos y un reproductor de música básico (cola,
volumen, progreso, carátula), sin suite ofimática, sin ecualizadores, DSP ni transcodificación. Mostrar archivos del
usuario dentro del panel es delicado: un HTML o SVG subido por alguien no puede ejecutar código con la sesión de otro.

## Decisión
1. **`GET /api/v1/files/view`**: entrega el archivo "inline" con los mismos controles que la descarga
   (`Files.Open`: permiso de lectura, enlaces bloqueados, 404 sin acceso) pero **sólo para una lista cerrada de
   tipos**, decidida por la extensión y nunca adivinada (`X-Content-Type-Options: nosniff`):
   PDF, JPEG/PNG/GIF/WebP, texto (`txt md csv log json xml ini yaml`) **siempre como `text/plain`**, y audio
   (MP3, M4A, AAC, Ogg/Opus, FLAC, WAV). Cualquier otro tipo —HTML, SVG, ejecutables, Office— responde 415
   `file.no_preview` y se descarga.
2. **Aislamiento**: `Content-Security-Policy: default-src 'none'; frame-ancestors 'self'; sandbox` (nada se ejecuta;
   sólo el panel puede enmarcarlo). El PDF va sin `sandbox` porque el visor del navegador no funciona dentro de un
   documento aislado; conserva `default-src 'none'` y lo dibuja el visor propio del navegador (PDFium/pdf.js), que no
   comparte la página del panel. Admite `Range` para adelantar canciones.
3. **Visor** (panel web): al tocar un archivo se abre a pantalla completa —PDF en un marco, imagen, texto en `<pre>`
   (hasta 2 MB; más grande, se ofrece descargar)— con **Descargar** y, para PDF, **Abrir en otra pestaña**. Los demás
   archivos se descargan como antes; cada fila tiene además un botón **Descargar**.
4. **Música**: tocar un tema reproduce la carpeta como cola, con el reproductor del navegador (`<audio>`: progreso,
   volumen —recordado—, pausa) más anterior/siguiente, avance automático y carátula tomada de `cover.jpg`,
   `folder.jpg`, `front.jpg` o `albumart.jpg` de la carpeta (miniatura del servidor, ADR-0024). La barra queda fija
   abajo y **sigue sonando al cambiar de sección**; usa Media Session para los controles del sistema o del teclado.
   Sin transcodificación: un formato que el navegador no decodifica (p. ej. FLAC en algunos) muestra un aviso.
   Si la sesión vence mientras suena, se renueva una vez y se retoma en el mismo punto.

## Consecuencias
- Sin dependencias nuevas. Las carátulas incrustadas en los MP3 (ID3) no se leen todavía.
- Android: por ahora abre estos archivos con las apps del teléfono (descarga + "Abrir"); un reproductor propio queda
  para más adelante.
- Pendiente de validación real: visor de PDF en Chrome, Edge y Firefox (el navegador sin pantalla de las pruebas
  automáticas no trae visor de PDF), y reproducción de FLAC/Opus en cada navegador.
