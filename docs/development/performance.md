# Rendimiento

Objetivo (spec §23): motor < 300 MB RAM en reposo en Celeron N4020 / 4 GB.

## Mediciones
| Fecha | Entorno | Escenario | Resultado |
|---|---|---|---|
| 2026-12-13 | Contenedor Linux x64 (no es hardware de referencia) | Motor en reposo 10 s tras inicio, 1 área, sin clientes | RSS ≈ 16 MB, heap Go ≈ 1,2 MB, 11 goroutines |
| 2026-12-13 | ídem | 1 login (Argon2id m=19 MiB, t=2) | ≈ 75 ms extremo a extremo |
| 2026-12-13 | ídem | 8 logins simultáneos (semáforo = 2) | 422 ms total; pico RSS ≈ 95 MB |

**Pendiente:** medir *working set* en la Juana Manso SF20GM7 con Windows 10 X-Lite
(`/api/v1/admin/system/metrics` → `process.residentBytes`) en reposo 1 h y bajo carga.

## Perfiles (valores iniciales, a calibrar)
| Perfil | Transferencias | Workers fondo | Caché | Cuerpo JSON máx |
|---|---|---|---|---|
| Eco | 2 | 1 | 32 MB | 16 MB |
| Equilibrado | 4 | 2 | 64 MB | 32 MB |
| Rendimiento | 8 | 4 | 256 MB | 64 MB |

Medidas de diseño: pool SQLite de 4 conexiones, muestreo de CPU en segundo plano,
streaming obligatorio para archivos (Fase 05), sin miniaturas masivas.
