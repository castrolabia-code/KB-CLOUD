# Plan de pruebas en equipos reales (Fase 13)

Todo lo que el CI y este entorno **no pueden** probar: requiere el hardware del
usuario. Ninguna fila está aprobada hasta que se haga en el equipo real y se anote
el resultado (fecha, versión, observaciones). Estado inicial: ⏳ pendiente en todas.

Equipos: **KB-SERVER** (Juana Manso SF20GM7, Celeron N4020, 4 GB, Windows 10 X-Lite,
192.168.1.110:8443) · **PC Windows** del usuario · **teléfono Android** · disco USB para copias.

Antes de empezar: instalar los tres entregables de la misma versión y anotar los SHA-256 de `SHA256SUMS.txt`.

## S — Servidor (KB-SERVER)
| # | Prueba | Cómo | Esperado |
|---|---|---|---|
| S1 | Instalación | Ejecutar el instalador del servidor (firma casera) | Instala .NET si falta; servicio «KB-CLOUD» iniciado; asistente abre |
| S2 | Servicio y reinicio | Reiniciar el equipo | El servicio arranca solo; panel responde en `https://192.168.1.110:8443` |
| S3 | Permisos de la clave | `icacls` sobre la carpeta de datos | Solo el SID del servicio y Administradores |
| S4 | Firewall | Ver reglas de entrada | Solo red privada/VPN; firewall sigue activo; nada abierto a Internet |
| S5 | Disco ausente | Desconectar el disco de un área y abrir el panel | Área «no disponible», nunca vacía; nada se borra |
| S6 | RAM y CPU | Métricas del panel tras 1 h en reposo y durante una subida grande | Reposo < 300 MB; anotar valores reales |
| S7 | Archivo > 4 GB | Subir y descargar un archivo de más de 4 GB | Mismo SHA-256 |
| S8 | Apagado brusco | Cortar la luz durante una subida | Al volver: base sana (`quick_check`), subida reanudable |
| S9 | Discos grandes | Escaneo de uso en un disco de 1–2 TB | Anotar tiempo y CPU |
| S10 | SMART / temperaturas | Ver salud de discos en el panel | Datos reales o «no disponible»; nunca inventados |

## C — Copias e importación
| # | Prueba | Cómo | Esperado |
|---|---|---|---|
| C1 | Copia a USB | Programar copia al disco USB y forzar una | Termina; registro OK |
| C2 | Restauración | Restaurar la copia en una carpeta nueva | Archivos y base idénticos |
| C3 | Importar FileBrowser | Importar «Nube Castro» desde `C:\FileBrowser` | Copia sin tocar los originales ni la instalación de FileBrowser |

## P — PC Windows (app KB-CLOUD)
| # | Prueba | Cómo | Esperado |
|---|---|---|---|
| P1 | Instalación y alta | Instalar la app; agregar el servidor por QR/enlace | Pide confirmar la huella; inicia sesión |
| P2 | Explorador y transferencias | Subir/descargar una carpeta; cortar el Wi-Fi a mitad | Reanuda sola |
| P3 | Carpetas sincronizadas | Sincronizar una carpeta; editar en ambos lados | Cambios en los dos sentidos; conflicto guarda ambas |
| P4 | Unidad: activar | «Unidad KB CLOUD» → Activar | Aparece en el panel izquierdo del Explorador con las áreas |
| P5 | Unidad: bajo demanda | Abrir una foto grande sin descargar todo | Se descarga solo ese archivo; icono de nube → tilde |
| P6 | Unidad: escribir | Copiar un archivo nuevo, editar un .docx, renombrar | Aparecen en el panel web |
| P7 | Unidad: borrar | Borrar un archivo desde el Explorador | Va a la papelera del servidor; se puede restaurar |
| P8 | Unidad: protección | Intentar borrar o renombrar un área | Windows lo rechaza |
| P9 | Unidad: liberar espacio | «Liberar espacio» o clic derecho → Liberar espacio | Los archivos vuelven a nube; abrirlos los baja de nuevo |
| P10 | Unidad: sin conexión | Apagar el servidor y abrir un archivo no descargado | Error claro de red; los descargados siguen abriendo |
| P11 | Unidad: Windows X-Lite | Repetir P4 en KB-SERVER u otra PC X-Lite | Funciona o muestra «no compatible»; la app y la sincronización siguen disponibles |
| P12 | Firma casera | Instalar el certificado según `firma-casera.md` | SmartScreen/UAC muestran el editor «Castro Labs» |

## A — Android
| # | Prueba | Cómo | Esperado |
|---|---|---|---|
| A1 | Instalación del APK | Instalar y abrir | Alta por QR; sesión guardada en Keystore |
| A2 | Transferencias en segundo plano | Subir un video largo y bloquear la pantalla | Notificación de progreso; termina |
| A3 | Backup de fotos | Activar backup y sacar fotos | Aparecen en el servidor sin duplicados |
| A4 | Compartir | Compartir un archivo desde otra app hacia KB-CLOUD | Se sube |

## R — Acceso remoto
Las pruebas **F1–F10** de `docs/architecture/conectividad-remota.md` (datos móviles,
otra red, ≥ 1 GB por Internet, reanudación, cambio de red, reinicio del servidor,
dispositivo no autorizado, integridad, QR, dominio opcional).

Conexión directa (ADR-0039), **prioritaria**:
| # | Prueba | Cómo | Esperado |
|---|---|---|---|
| D1 | IP del router | Panel → Conectividad remota → «Preguntarle la dirección a mi router» | Muestra la IP pública, o avisa CGNAT/doble NAT, o pide leerla del router |
| D2 | Reenvío y firewall | Reenviar TCP 8443 en el router; «Permitir conexión directa» en Admin; activar en el panel | Diagnóstico sin errores |
| D3 | Teléfono con datos móviles | Wi-Fi apagado; abrir, subir y bajar archivos | «Fuera de casa · por Internet»; todo funciona |
| D4 | Navegador del trabajo | Abrir `https://IP:8443/` | Aviso de certificado; huella igual a la de casa; entra con 2FA |
| D5 | Sin 2FA desde afuera | Iniciar sesión desde afuera con una cuenta sin 2FA | Rechazado con el mensaje de activar 2FA |
| D6 | Administración desde afuera | Abrir Usuarios desde datos móviles | «sólo desde la red de la casa» |
| D7 | Apagado | Destildar «Permitir entrar desde Internet» | Desde afuera, rechazado aunque el puerto siga abierto |

## Registro de resultados
| Fecha | Versión | Prueba | Resultado | Notas |
|---|---|---|---|---|
| | | | | |
