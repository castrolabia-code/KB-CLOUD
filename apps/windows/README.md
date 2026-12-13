# KB CLOUD WINDOWS (WPF) — Fase 06

Cliente de escritorio para todos los usuarios del servidor familiar (no sólo administradores).

- `KbCloud.Windows/` → `KbCloud.exe`. Usa `packages/dotnet/KbCloud.Client` (API, huella SPKI) y
  `packages/dotnet/KbCloud.Wpf` (tema, textos, explorador, cola de transferencias, conexión segura),
  compartidos con la app de administración.
- Varios servidores guardados; se cambia desde la cabecera. La sesión se guarda cifrada con DPAPI
  en `%LOCALAPPDATA%\KB-CLOUD\Client` (separada de la app de administración).
- Ícono en el área de notificación: al cerrar la ventana con transferencias en curso, siguen en
  segundo plano y avisa al terminar. Una sola instancia por sesión de Windows.
- `KbCloud.exe --self-test [carpeta]`: arma las ventanas en es/en/pt y las guarda como PNG (CI en Windows real).

Pendiente en esta fase: sincronización de carpetas (Fase 09), inicio con Windows (opcional, con consentimiento),
validación de uso real en la PC del usuario.
