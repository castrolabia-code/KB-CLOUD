# Modelo de amenazas — KB-CLOUD VALHALLA (v0.2, Fase 02)

## Activos
Archivos del usuario · credenciales y sesiones (Fase 02) · clave privada del
servidor · base de metadatos · registros · contenido de la caja fuerte (Fase 11).

## Actores y supuestos
| Actor | Capacidad | Supuesto |
|---|---|---|
| Usuario/admin legítimo | Acceso autenticado | — |
| Dispositivo en la misma LAN/Wi-Fi | Alcanza el puerto HTTPS | **No confiable**: Wi-Fi doméstica compartida |
| Página web maliciosa en un navegador de la LAN o del servidor | Envía peticiones cross-site | Mitigado por chequeo CSRF + JSON obligatorio |
| Atacante en Internet | Sin acceso, o sólo a la conexión directa que el usuario decida abrir | Por defecto todo pedido desde una IP de Internet se rechaza. Con la conexión directa (ADR-0039, decisión explícita del usuario: él abre el puerto del router) se exige verificación en dos pasos para iniciar sesión, la administración queda sólo para la red de casa, la regla del firewall vale sólo en red privada, y siguen el bloqueo por intentos, Argon2id y TLS con huella |
| Malware local con privilegios de administrador | Total | **Fuera de alcance** (puede leer todo el disco) |
| Robo físico del equipo/disco externo | Lee el disco | Sólo la caja fuerte (Fase 11) protege contenido en reposo; BitLocker recomendado |

## Amenazas y mitigaciones
| Amenaza | Mitigación | Estado |
|---|---|---|
| Interceptación en la LAN (MITM) | HTTPS obligatorio, TLS ≥ 1.2, huella SPKI fijada en vinculación | ✅ servidor / ⚪ clientes |
| Path traversal, ADS, nombres reservados | `CleanRelative` | ✅ |
| Escape por symlink/junction | `Resolve` + `FILE_ATTRIBUTE_REPARSE_POINT` + `os.Root` | ✅ validación / ⚪ operaciones |
| Disco ausente tratado como vacío → borrado propagado | Marcador UUID, estados, nunca crear raíz | ✅ |
| CSRF contra API local | JSON obligatorio, `Sec-Fetch-Site`, `Origin` | ✅ |
| Acceso a admin sin autorización | Token + rol admin en cada petición | ✅ |
| Fuerza bruta de contraseñas | Argon2id + limitación por cuenta e IP con espera exponencial, sin enumeración | ✅ |
| Robo de token | Tokens cortos, refresh rotativo con detección de reutilización, revocación por dispositivo, sólo hash en BD | ✅ servidor / ⚪ almacenamiento seguro en clientes |
| Robo de la base o de un backup sólo de BD | Hashes Argon2id; secretos TOTP cifrados y códigos de recuperación con HMAC usando `secrets.key` (fuera de la BD) | ✅ |
| Acceso horizontal entre usuarios (sesiones) | Consultas filtradas por propietario | ✅ (archivos: Fase 04) |
| Secretos en logs | Redacción por nombre de clave; nunca loguear query strings | ✅ |
| DoS por cuerpos grandes / cabeceras lentas / hashing | `MaxBytesReader`, `ReadHeaderTimeout`, `MaxHeaderBytes`, semáforo de Argon2id | ✅ |
| Corrupción por apagado abrupto | WAL + `synchronous=FULL`, escrituras atómicas, `quick_check` al iniciar | ✅ |
| Dos instancias sobre los mismos datos | Bloqueo de archivo del SO | ✅ |
| Lectura de la clave privada por otros usuarios | Permisos 0600 / ACL por SID de servicio | ✅ Linux / ⏳ Windows |
| SSRF (centro de descargas) | Bloqueo de loopback/link-local/privadas y rangos reservados en cada conexión y redirección; sólo http/https (ADR-0032) | ✅ |
| ZIP Slip / bombas de descompresión | `CleanRelative` por entrada + límites de tamaño/ratio (ADR-0029) | ✅ |
| SO sin parches (Windows 10/X-Lite) | Diagnóstico advierte; recomendación de no exponer | ✅ |
| Actualizaciones maliciosas | Manifiesto firmado con Ed25519 por claves de confianza explícitas (sin claves no se acepta nada), re-verificado en cada lectura; paquetes aceptados sólo con tamaño y SHA-256 firmados, descargados por https con guarda SSRF; nunca se instala solo; clave privada fuera de Git (ADR-0038) | ✅ Fase 14 |
| Ransomware o sincronización rota que borra/renombra en masa desde un dispositivo | Pausa automática por cliente tras >200 cambios destructivos en 10 min, papelera, copias del servidor (ADR-0034, ADR-0036) | ✅ |
| Programa integrado comprometido | Credencial `kbi_` limitada a una carpeta y a una lista cerrada de operaciones, nunca administradora, revocable, solo hash guardado (ADR-0036) | ✅ |
| Unidad virtual de Windows: borrado o renombrado masivo desde el Explorador, edición perdida al liberar espacio | Borrar = papelera del servidor, áreas no borrables, protección preventiva, `VERIFY_IN_SYNC` al deshidratar, conflictos guardan ambas copias (ADR-0037) | ✅ ⏳ prueba real |
| Pérdida del servidor o del disco de datos | Copias programadas a otro disco, identidad cifrada, restauración probada (ADR-0034) | ✅ ⏳ prueba real |

## Caja fuerte (Fase 11, ADR-0033)
El servidor descifra con la contraseña de la bóveda en memoria durante la
sesión de apertura: **no es cifrado de extremo a extremo** y así se comunicará.
Perder la contraseña ⇒ pérdida irrecuperable del contenido (salvo clave de recuperación exportada).
AES-256-GCM por segmentos, clave maestra envuelta con Argon2id (contraseña) y con la clave de recuperación;
se cierra al cerrar sesión, a los 15 min sin uso o a las 2 h; 5 fallos la pausan 15 min. Modelo de amenazas completo en ADR-0033.
