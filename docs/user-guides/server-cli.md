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

Todas aceptan `--data-dir DIR` (por defecto `%ProgramData%\KB-CLOUD` o `KBCLOUD_DATA_DIR`).

## Estados de un área
- **Disponible** — accesible y es el disco correcto.
- **Desconectado** — la ruta no existe (p. ej., USB desenchufado). Operaciones pausadas; reconectar el disco.
- **Disco distinto detectado** — en esa ruta hay otra carpeta/disco. Usar `storage relocate` cuando el disco original aparezca con otra letra.
