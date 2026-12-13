# Entorno de desarrollo

| Herramienta | Versión | Uso |
|---|---|---|
| Go | 1.26.x (auto vía `toolchain`) | motor |
| Node.js | 22 LTS | verificadores, web (Fase 03) |
| .NET SDK | 8/10 LTS (a definir en Fase 03) | WPF admin y cliente |
| JDK + Android SDK | JDK 17/21, AGP actual | Android (Fase 07) |
| Inno Setup | 6.x | instaladores (Fase 14, Windows) |

```bash
cd apps/server
go test -race ./...
GOOS=windows GOARCH=amd64 go vet ./...    # verifica el código específico de Windows
go run ./cmd/kbcloud-server run --data-dir ./devdata
```

Variables: `KBCLOUD_DATA_DIR` sustituye el directorio de datos por defecto.

Convenciones: `gofmt`; errores envueltos con `%w`; sin `panic` fuera de
`init`/imposibles; comentarios de paquete en inglés; documentación de usuario en español.
Commits: `tipo(ámbito): descripción` (p. ej. `feat(server): …`, `docs: …`).
