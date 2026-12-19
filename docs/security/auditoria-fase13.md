# Auditoría integral — Fase 13 (2026-12-19)

Revisión de seguridad, dependencias y rendimiento de todo el ecosistema antes de
la preparación de distribución (Fase 14). Hecha sobre el código de la rama
`claude/kind-faraday-u62zmd` (commits hasta la unidad virtual de Windows).
**No reemplaza** las pruebas en los equipos reales: ver `docs/development/pruebas-reales.md`.

## 1. Herramientas y resultados

| Área | Herramienta | Resultado |
|---|---|---|
| Dependencias Go | `govulncheck` (job de CI «Dependency vulnerabilities, secrets and SBOM») | Sin hallazgos. Localmente no se puede correr (el entorno bloquea `vuln.go.dev`). |
| Secretos en Git | `gitleaks` (CI) | Sin secretos. |
| SBOM | CI | Generado en cada ejecución. |
| Panel web (npm) | `npm audit --omit=dev` | 0 vulnerabilidades en dependencias de producción. |
| .NET (NuGet) | `dotnet list package --vulnerable --include-transitive` | Ningún paquete vulnerable en los 7 proyectos. |
| Código Go | `gosec` (análisis estático) | 136 avisos; **ninguno confirmado como vulnerabilidad** (detalle abajo). |
| .NET | analizadores `latest-recommended` + `TreatWarningsAsErrors` | Compila sin advertencias. |

### Avisos de gosec revisados
- **G104 (83) — error no comprobado:** casi todos son `Close()` de lectura o `os.Remove` de temporales en caminos de error; las escrituras usan temp + `fsync` + `rename` y sí comprueban el error. Sin impacto en la integridad.
- **G304 (23) — ruta variable en `os.Open`:** las rutas de archivos del usuario pasan por `storage.Resolve` + `os.Root`; el resto son rutas internas (caché de miniaturas, copias de seguridad, configuración) que no provienen del cliente.
- **G115 (16) — conversión entera:** revisadas una por una. La extracción de ZIP compara en `uint64` antes de convertir; tamaños de disco de cuotas e índices de la caja fuerte están acotados.
- **Severidad alta — todos falsos positivos:**
  - SQL armado con listas de columnas **constantes** (`versions.go`, `auth/service.go`, `integrations.go`); los valores siempre van como parámetros.
  - `webui`: `ServeFileFS` sobre el panel **embebido** con `path.Clean`.
  - TOTP con SHA-1: lo exige RFC 6238 y las apps autenticadoras.
  - Certificado **público** escrito con permisos 0644 (la clave privada usa 0600 / ACL).
  - CLI de Tailscale ejecutada desde rutas fijas, sin entrada del usuario.
  - G101 («credencial embebida») sobre nombres de constantes, no sobre secretos.

## 2. Endurecimiento verificado en el código
- Límite global de cuerpo (`MaxBytesReader`) y JSON estricto en la API.
- Cabeceras: CSP, `X-Frame-Options: DENY`, `nosniff`, `Referrer-Policy: no-referrer`, HSTS; CSP con `sandbox` al ver archivos del usuario en el navegador.
- Servidor HTTP: `ReadHeaderTimeout` 10 s, `IdleTimeout` 120 s, `MaxHeaderBytes` 64 KB.
- Registros con redacción de claves sensibles; nunca se registran query strings.
- Contraseñas con Argon2id, limitación de intentos, sesiones rotativas, TOTP; credenciales de integración `kbi_` limitadas y guardadas solo como hash.
- Protección preventiva: pausa por cliente tras más de 200 cambios destructivos en 10 minutos (ADR-0036).
- Sin puertos abiertos a Internet, sin UPnP, firewall intacto; acceso remoto por VPN privada.

## 3. Unidad virtual de Windows (ADR-0037)
- Usa la API Cloud Files de Windows; **sin controladores propios**.
- Rutas validadas en el cliente (`DriveMap`: sin `.`/`..`, nombres reservados ni caracteres inválidos) y otra vez en el servidor (`storage.Resolve` + `os.Root`).
- Borrar en el Explorador **manda a la papelera** del servidor; no se borra nada definitivo.
- Las carpetas de primer nivel (las áreas) no se pueden borrar ni renombrar desde la unidad; las áreas de solo lectura rechazan cambios.
- Conflictos: si el archivo cambió en los dos lados se guardan **ambos** (copia «(… PC fecha)»).
- Descarga por rangos con `If-Range`: si el archivo cambió en el servidor durante la descarga, se corta en vez de mezclar versiones.
- Corregido en esta auditoría: liberar espacio y reemplazar un marcador ahora usan `VERIFY_IN_SYNC` (Windows se niega si el archivo se editó después de revisarlo), y una carpeta borrada en el servidor se vacía solo de marcadores sincronizados; si quedó algo nuevo adentro, la carpeta se conserva y se sube.
- Todo cambio de la unidad pasa por la protección preventiva del servidor.

## 4. Rendimiento (contenedor Linux, no es el hardware de referencia)
- Binario del motor: 22,3 MB.
- RAM en reposo: ≈ 39 MB (objetivo de la spec: < 300 MB).
- Carpeta de 10 000 archivos: ≈ 25 ms por página de 1000 entradas; pico ≈ 62 MB.
- **Pendiente de validación real:** las mismas medidas en KB-SERVER (Celeron N4020, 4 GB) con `/api/v1/admin/system/metrics`.

## 5. Riesgos aceptados y pendientes
| Ítem | Estado |
|---|---|
| Caja fuerte: cifrado en el servidor, no de extremo a extremo | Aceptado y comunicado (ADR-0033). |
| Instaladores con firma casera, no de una autoridad reconocida | Aceptado; Windows mostrará advertencias (`docs/user-guides/firma-casera.md`). |
| Actualizaciones con manifiesto firmado | Fase 14. |
| ACL de la clave privada y servicio en Windows real | Pendiente de validación real. |
| Pruebas en equipos reales | Ver `docs/development/pruebas-reales.md`. |
