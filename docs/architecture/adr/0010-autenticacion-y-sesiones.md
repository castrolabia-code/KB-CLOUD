# ADR-0010 — Autenticación, sesiones por dispositivo y segundo factor

**Estado:** aceptado · **Fecha:** 2026-12-13 · Reemplaza ADR-0008

## Decisión
- **Contraseñas:** Argon2id en formato PHC (`m=19 MiB, t=2, p=1`, mínimo de OWASP), sal de 16 bytes, comparación en tiempo constante, re-hash transparente si cambian los parámetros. Máximo 2 hashes simultáneos (semáforo) para acotar la RAM en el equipo de 4 GB. Política: 10–256 caracteres, sin lista de contraseñas comunes, sin construirse con el nombre de usuario.
- **Sin cuentas predeterminadas.** El primer administrador se crea en `init --admin-user` o con `user add`; la contraseña se pide sin eco o por `--password-stdin`, nunca como argumento.
- **Tokens opacos** de 256 bits (no JWT): se guarda sólo su SHA-256. Acceso `kba_…` 15 min; refresh `kbr_…` 30 días, **rotativo**: presentar uno ya rotado revoca la sesión (indicio de robo). La revocación es inmediata porque cada petición consulta la base.
- **Una sesión por dispositivo** (nombre y tipo): el usuario ve y cierra las suyas; el administrador, todas. Cambiar la contraseña cierra las demás; deshabilitar o degradar a un usuario cierra todas.
- **Fuerza bruta:** limitación en memoria por nombre de usuario *enviado* (5 fallos libres, luego espera exponencial 1 min → 1 h) y por IP (30 fallos / 15 min). Usuarios inexistentes se tratan igual y se compara contra un hash ficticio para igualar tiempos: los bloqueos no revelan qué cuentas existen. Respuesta 429 con `Retry-After`.
- **TOTP** (RFC 6238, SHA-1, 6 dígitos, 30 s, ±1 paso) opcional, verificado con los vectores oficiales del RFC; anti-reutilización por compare-and-set del último paso aceptado. Secreto cifrado con AES-256-GCM (clave `identity/secrets.key`, ligado al id del usuario). 10 códigos de recuperación de un solo uso, guardados como HMAC-SHA256 con esa clave.
- **Roles:** admin / estándar / invitado. `/admin/*` exige rol admin; el último administrador activo no puede borrarse, deshabilitarse ni degradarse. Los permisos por carpeta y por dispositivo se agregan con el explorador (Fase 04).
- **Pendiente:** vinculación por QR/PIN de un solo uso (Fase 08); almacenamiento de refresh tokens en DPAPI / Android Keystore (Fases 06–07); ~~estrategia de cookies HttpOnly para el cliente web~~ → resuelto en ADR-0011.
