# ADR-0004 — Confianza TLS por fijación de huella SPKI

**Estado:** aceptado · **Fecha:** 2026-12-13

## Contexto
Un servidor doméstico no tiene nombre DNS público ni certificado de una CA
pública; su IP puede cambiar. Desactivar la validación TLS está prohibido.

## Decisión
- El servidor genera un par ECDSA P-256 de larga duración y un certificado
  autofirmado (397 días) que se renueva con **la misma clave** 30 días antes de vencer.
- La identidad del servidor es `SHA-256(SubjectPublicKeyInfo)` (`spkiSha256`).
- En la vinculación (QR/PIN de un solo uso, Fase 08) el cliente recibe y guarda
  esa huella; en cada conexión valida que el certificado presentado tenga
  exactamente esa clave pública (`VerifyConnection`). No se usan CAs del sistema.
- La validación por nombre/IP no aplica (la IP cambia); la clave fijada sí.
- Rotar la clave invalida vinculaciones: requiere revinculación explícita.
- Navegadores: mostrarán advertencia; el usuario verifica la huella mostrada en
  el panel/QR. Alternativa futura: CA local instalable o certificado de Tailscale.

## Consecuencias
Un test (`identity_test.go`) demuestra que un cliente con huella correcta
conecta, uno con huella incorrecta o con raíces del sistema es rechazado.
