# Política de seguridad — KB-CLOUD VALHALLA

## Versiones con soporte

Ninguna versión se considera apta para producción todavía (serie `0.x`, desarrollo).

## Reportar una vulnerabilidad

No abras un issue público. Escribí a los responsables de Castro Labs por un
canal privado (por ejemplo, *GitHub Security Advisories* → "Report a vulnerability"
en este repositorio) con: versión, pasos para reproducir e impacto estimado.

## Principios no negociables

1. Nunca contraseñas en texto plano: Argon2id con sal individual (Fase 02).
2. Nunca usuarios predeterminados con contraseñas conocidas.
3. Nunca desactivar la validación TLS de forma general: los clientes fijan la
   huella SPKI del servidor durante la vinculación (ADR-0004).
4. Nunca exponer servicios a Internet automáticamente: sin UPnP, sin cambios en
   el router, reglas de firewall sólo perfil *Privado* + subred local y con
   confirmación explícita.
5. Nunca desactivar el firewall ni otras protecciones del sistema.
6. Nunca acceder fuera de las carpetas autorizadas (validación de rutas +
   rechazo de enlaces/junctions + `os.Root`).
7. Nunca registrar secretos: los logs redactan claves sensibles.
8. Nunca secretos en Git (gitleaks en CI).
9. Nunca presentar como terminada una función con fallos críticos conocidos.

Detalles: [docs/security/threat-model.md](docs/security/threat-model.md).

## Advertencia sobre Windows sin soporte

Windows 10 dejó de recibir actualizaciones de seguridad regulares el
14/10/2025 y distribuciones modificadas como Windows 10 X-Lite pueden carecer
de servicios de seguridad. `kbcloud-server diagnose` lo advierte. En esos
sistemas, usá KB-CLOUD sólo en la red local o mediante una VPN privada; nunca
lo expongas directamente a Internet.
