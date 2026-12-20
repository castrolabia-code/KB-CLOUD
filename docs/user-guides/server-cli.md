# Manual preliminar — `kbcloud-server`

| Comando | Descripción |
|---|---|
| `version` | Versión, commit, plataforma y versión de API |
| `diagnose [--json] [--port N]` | Diagnóstico de compatibilidad; código de salida 1 si hay fallos |
| `init --name --port --lang es\|en\|pt --profile eco\|balanced\|performance [--listen IP]` | Inicializa un directorio de datos nuevo (nunca sobrescribe uno existente) |
| `run` | Ejecuta en primer plano (Ctrl+C para detener limpiamente) |
| `service install\|uninstall\|start\|stop\|status` | Servicio de Windows |
| `firewall add\|remove --yes` | Regla de firewall restringida (requiere confirmación) |
| `identity show` | ID del servidor y huella para verificar vinculaciones |
| `storage list\|check` | Áreas y su estado (`check` vuelve a sondear) |
| `storage add --name --path --kind` | Autoriza una carpeta existente |
| `storage relocate --id --path` | Nueva ruta tras cambio de letra (verifica el marcador) |
| `storage remove --id` | Quita el área del registro; **no borra archivos** |
| `db check` / `db backup [--out FILE]` | Integridad y copia consistente verificada |
| `restore --from COPIA [--map ÁREA=CARPETA]… [--copy-files] [--keep-sessions] [--no-identity] [--password-stdin] [--json]` | Restaura el servidor completo desde una copia en un directorio de datos vacío (ver `copias-y-migracion.md`) |
| `backup verify --snapshot COPIA` | Relee una copia y comprueba cada archivo y la base |
| `init … --admin-user NOMBRE [--password-stdin]` | Crea además el administrador inicial |
| `user list` | Cuentas, rol, estado, 2FA y fallos consecutivos |
| `release keygen --out ARCHIVO` | Crea la clave para firmar versiones (se niega a escribir dentro de un repositorio Git; ver `actualizaciones.md`) |
| `release sign --key ARCHIVO --version V [--notes ARCHIVO] [--min-client V] [--base-url URL] --out kbcloud-update.json PAQUETE…` | Firma el manifiesto de una versión |
| `release verify --trust kbup1:… kbcloud-update.json` | Comprueba la firma y los paquetes que están al lado |
| `user add --username U --role admin\|standard\|guest [--display-name N] [--password-stdin]` | Crea una cuenta |
| `user passwd --username U` | Nueva contraseña (cierra todas sus sesiones) |
| `user disable\|enable --username U` | Deshabilita (cierra sesiones) o reactiva |
| `user remove --username U` | Elimina la cuenta (no borra archivos) |
| `user totp-reset --username U` | Quita la verificación en dos pasos (dispositivo perdido) |

Las contraseñas se piden sin eco (dos veces) o se leen de la entrada estándar con
`--password-stdin`. Nunca se aceptan como argumento: quedarían en el historial.
Requisitos: 10+ caracteres, no ser una contraseña común, no construirse con el nombre de usuario.

Todas aceptan `--data-dir DIR` (por defecto `%ProgramData%\KB-CLOUD` o `KBCLOUD_DATA_DIR`).

## Estados de un área
- **Disponible** — accesible y es el disco correcto.
- **Desconectado** — la ruta no existe (p. ej., USB desenchufado). Operaciones pausadas; reconectar el disco.
- **Disco distinto detectado** — en esa ruta hay otra carpeta/disco. Usar `storage relocate` cuando el disco original aparezca con otra letra.
