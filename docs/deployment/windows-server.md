# Despliegue del servidor en Windows (preliminar, Fase 01)

> El instalador gráfico llega en la Fase 03/14. Mientras tanto, la instalación es por consola.
> **Estado:** pasos compilados pero **pendientes de validación en Windows real**.

1. Copiar `kbcloud-server.exe` a `C:\Program Files\KB-CLOUD\` (consola como Administrador).
2. `kbcloud-server.exe diagnose` — revisar advertencias (soporte de Windows, firewall, espacio, puerto).
   Si FileBrowser Quantum u otro programa usa el puerto, elegir otro: no se modifica la instalación existente.
3. `kbcloud-server.exe init --name "Juana Manso" --port 8443 --lang es --profile eco --admin-user castro`
   (pide la contraseña del administrador dos veces, sin mostrarla).
4. `kbcloud-server.exe service install` (crea la cuenta de servicio `NT SERVICE\KBCloudServer`).
5. `kbcloud-server.exe storage add --name "Nube Castro" --path "D:\Nube Castro" --kind external_hdd`
   (la carpeta debe existir; se escribe `.kbcloud-area.json` y se da permiso al servicio, por eso va
   **después** de instalar el servicio). Luego `kbcloud-server.exe service start`.
6. Opcional, para acceso desde la LAN: `kbcloud-server.exe firewall add --yes`
   (sólo perfil Privado y subred local).
7. Recomendado: reservar la IP del servidor en el DHCP del router (manualmente).

Desinstalar: `service stop`, `service uninstall`, `firewall remove --yes`. Los datos no se borran.
