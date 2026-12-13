# ADR-0012 — Clientes .NET: biblioteca compartida, pinning y pruebas contra el servidor real

**Estado:** aceptado · **Fecha:** 2026-12-13

## Decisión
- **.NET 10 LTS** para la administración de escritorio (WPF) y, en la Fase 06, el cliente Windows.
  `global.json` fija la banda del SDK y activa Microsoft.Testing.Platform (xUnit v3).
- **`packages/dotnet/KbCloud.Client`** (net10.0, multiplataforma) concentra la API: modelos con
  System.Text.Json por generación de código, errores `ApiException` con el código estable (ADR-0006),
  renovación de tokens con un único refresh concurrente y el catálogo i18n compartido embebido.
  Sin dependencias NuGet en ejecución.
- **Confianza (ADR-0004):** `ProbeAsync` hace una única petición pública (`GET /server/info`) aceptando
  cualquier certificado sólo para **observar** la clave, sin enviar credenciales; verifica que la clave
  presentada coincida con la que el servidor declara y la muestra al usuario para compararla. Desde ahí,
  `KbCloudClient` usa un `SocketsHttpHandler` que acepta **sólo** la clave fijada (comparación en tiempo
  constante). Nunca se desactiva la validación TLS de forma general. Un cambio de clave de un servidor ya
  conocido se muestra como alerta y requiere una nueva confirmación.
- **Tokens:** refresh token protegido con DPAPI (usuario actual) en Windows; nada sensible en `settings.json`.
- **Pruebas:** unitarias + integración que arranca el binario Go real (`KBCLOUD_SERVER_BIN`); sin él,
  los tests se marcan como omitidos, nunca como aprobados. La UI WPF se verifica en el CI de Windows con
  `--self-test` (construye todas las ventanas en es/en/pt).

## Consecuencias
- La lógica crítica se prueba también desde Linux; la UI requiere validación manual en Windows.
- El cliente Windows (Fase 06) reutiliza la biblioteca y amplía sus endpoints.
