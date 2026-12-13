# ADR-0003 — Metadatos en SQLite, contenido en el sistema de archivos

**Estado:** aceptado · **Fecha:** 2026-12-13

SQLite (WAL, `synchronous=FULL`, `foreign_keys=1`, tablas `STRICT`) guarda
usuarios, permisos, sesiones, índices, estados de transferencia y registro.
Los archivos se guardan como archivos normales dentro de las áreas
autorizadas: recuperables incluso sin KB-CLOUD, sin límites de tamaño de BLOB.

Backups de la base: `VACUUM INTO` (incluye contenido del WAL confirmado) +
`quick_check` de la copia antes de publicarla. Nunca copiar el archivo `.db`
activo ignorando el WAL.

Migraciones: archivos `NNNN_descripcion.sql` embebidos, cada uno en su
transacción; el motor se niega a arrancar si la base es de una versión más nueva.
