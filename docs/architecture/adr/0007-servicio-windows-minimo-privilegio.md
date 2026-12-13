# ADR-0007 — Servicio Windows con privilegios mínimos

**Estado:** aceptado (pendiente de validación en Windows real) · **Fecha:** 2026-12-13

- Cuenta `NT AUTHORITY\LocalService` + SID de servicio sin restricción
  (`NT SERVICE\KBCloudServer`), de modo que los permisos se otorgan al servicio
  concreto y no a todo LocalService.
- Inicio automático diferido; acciones de recuperación: reinicio a los 10 s,
  30 s y 2 min (contador reiniciado cada 24 h), también ante salidas con error.
- Directorio de datos: herencia cortada; SYSTEM y Administradores control total;
  el servicio, modificación. ACLs por SID (`*S-1-5-18`, `*S-1-5-32-544`) para
  funcionar en Windows localizados.
- Áreas de almacenamiento: se agrega permiso de modificación al SID del servicio
  sin alterar los demás permisos.
- Firewall: sólo con `firewall add --yes`; regla de entrada TCP al puerto
  configurado, perfil Privado, `remoteip=localsubnet`, limitada al ejecutable.
  Nunca se desactiva el firewall ni se usa UPnP.
