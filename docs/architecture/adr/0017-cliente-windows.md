# ADR-0017 — Cliente Windows (KbCloud.exe) y biblioteca WPF compartida

**Estado:** aceptado · **Fecha:** 2026-12-13 · **Fase:** 06

## Contexto
La app de administración (ADR-0012) ya tenía conexión con huella, explorador y cola de transferencias
reanudables. La Fase 06 pide un cliente de escritorio para todos los usuarios de la familia, no sólo
administradores, con varios servidores y transferencias que no dependan de tener la ventana abierta.

## Decisión
- Las piezas comunes pasan a `packages/dotnet/KbCloud.Wpf` (tema, `Loc`, conversores, `DpapiTokenStore`,
  `Settings`, `PromptWindow`, `ConnectWindow`, `ExplorerView`, `Transfers`, `Snapshots`). Cada app configura
  `KbHost` al iniciar: carpeta de ajustes, etiqueta del dispositivo, si exige rol administrador, acción
  "instalar servidor" y qué hacer tras iniciar sesión.
- Nueva app `apps/windows/KbCloud.Windows` → `KbCloud.exe`, siempre como usuario normal (`asInvoker`).
  - Ajustes y sesión separados de la administración: `%LOCALAPPDATA%\KB-CLOUD\Client`; refresh token
    cifrado con DPAPI (usuario actual).
  - Lista de servidores recordados; el elegido pasa al primer lugar y se reanuda su sesión si sigue vigente.
    Una huella distinta para el mismo `serverId` bloquea la conexión (ADR-0004).
  - Ícono en el área de notificación (`NotifyIcon` de Windows Forms; WPF no tiene uno). Cerrar la ventana con
    transferencias en curso la oculta y las transferencias siguen; avisa al terminar. "Salir" pide confirmar si
    hay transferencias y las pausa (las subidas quedan reanudables en el servidor, las descargas en `.kbpart`).
  - Instancia única por sesión de Windows (`Mutex` + evento con nombre en `Local\`): una segunda ejecución trae
    la ventana existente al frente.
  - Contraseña, verificación en dos pasos y dispositivos se gestionan en el panel web ("Mi cuenta"), que el
    navegador valida por su cuenta; no se duplica esa interfaz.
- El ícono se genera desde el logo oficial (`scripts/make-icon.py`, Pillow sólo como herramienta de desarrollo).

## Consecuencias
- Un solo código de explorador y transferencias para ambas apps; los arreglos llegan a las dos.
- El CI en Windows real publica `KbCloud.exe` y ejecuta `--self-test` (ventanas en es/en/pt como PNG).
- Pendiente: inicio con Windows (opcional, con consentimiento), sincronización (Fase 09), unidad virtual
  (Fase 13), validación interactiva en la PC del usuario.
