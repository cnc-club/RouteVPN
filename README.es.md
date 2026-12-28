[English](README.en.md) · [Русский](README.md) · [简体中文](README.zh-Hans.md) · **Español** · [Português](README.pt.md)

# RouteVPN

RouteVPN es un cliente VPN con túnel dividido para macOS, Windows, Linux y Android. Puedes elegir qué sitios, direcciones IP y subredes se conectan directamente. El resto del tráfico pasa por la VPN. Para iPhone hay un proyecto de Xcode.

Necesitas un enlace VLESS o una configuración de WireGuard de tu servidor o proveedor. RouteVPN es un proyecto independiente compatible con Red Shield VPN y otros proveedores.

**Idiomas** · El código actual usa el idioma del sistema y admite español, ruso, inglés, chino simplificado y portugués.

Pulsa **Actualizar rutas** para consultar de nuevo los dominios de la lista sin reconectar la VPN. La actualización automática se realiza cada 24 horas. Las conexiones abiertas se mantienen.

| Plataforma | Descargas |
| --- | --- |
| macOS 12.5+ · Intel / Apple Silicon | [Estable 1.5.3](https://github.com/cnc-club/RouteVPN/releases/tag/v1.5.3) · [DMG](https://github.com/cnc-club/RouteVPN/releases/download/v1.5.3/RouteVPN-1.5.3-macOS-12.5-universal.dmg) · [PKG](https://github.com/cnc-club/RouteVPN/releases/download/v1.5.3/RouteVPN-1.5.3-macOS-12.5-universal.pkg) |
| Windows 10/11 x64 | [EXE](https://github.com/cnc-club/RouteVPN/releases/download/v1.5.3/RouteVPN-1.5.3-Windows-x64-Setup.exe) · [ZIP](https://github.com/cnc-club/RouteVPN/releases/download/v1.5.3/RouteVPN-1.5.3-Windows-x64.zip) |
| Linux x86-64 | [tar.gz](https://github.com/cnc-club/RouteVPN/releases/download/v1.5.3/RouteVPN-Linux-x86_64.tar.gz) · [Guía de Linux en ruso](docs/linux.md) |
| Android 9+ ARM64 | [APK 1.5.3](https://github.com/cnc-club/RouteVPN/releases/download/v1.5.3/RouteVPN-1.5.3-Android-arm64.apk) |
| iPhone · iOS 16+ | [Xcode](https://github.com/cnc-club/RouteVPN/releases/download/v1.5.3/RouteVPN-iPhone-Xcode.zip) |

[Todas las versiones](https://github.com/cnc-club/RouteVPN/releases) · [SHA-256](https://github.com/cnc-club/RouteVPN/releases/download/v1.5.3/SHA256SUMS.txt)

| Escritorio | Android · Sin VPN | Android · Perfiles |
| :---: | :---: | :---: |
| <img src="docs/screenshots/desktop.png" width="370" alt="Escritorio"> | <img src="docs/screenshots/android-connected.png" width="225" alt="Android · Sin VPN"> | <img src="docs/screenshots/android-profiles.png" width="225" alt="Android · Perfiles"> |

Las capturas muestran la interfaz en ruso con datos de ejemplo.

## Primera conexión

1. Instala RouteVPN y desconecta cualquier otra VPN. La versión para Mac lleva una firma local. En iPhone debes compilar y firmar el proyecto con Xcode. Aún faltan pruebas de las versiones móviles en dispositivos físicos.
2. Añade un perfil, asígnale un nombre e introduce un enlace VLESS o una configuración de WireGuard. En el teléfono también puedes escanear un código QR. La imagen se procesa en el dispositivo.
3. Selecciona el primer perfil, activa los alternativos y pulsa **Conectar**. RouteVPN solicita `https://example.org/` a través del túnel para comprobar la conexión. Si falla, prueba los demás perfiles activos hasta completar un máximo de dos rondas.
4. Añade dominios, direcciones IP o subredes CIDR a la lista de exclusiones. Escribe una entrada por línea, por ejemplo `wiki.example.org`. Los cambios se aplican a las conexiones nuevas. En el ordenador también puedes comprobar la ruta de un sitio.

## Idioma y documentación

En el ordenador puedes definir la variable `ROUTEVPN_LANG` antes de abrir la aplicación. Admite `es`, `ru`, `en`, `zh` y `pt`. Los nombres de los perfiles y las reglas conservan el texto original.

[Instalación, rutas y resolución de problemas en ruso](README.md) · [Compilación para móviles en ruso](mobile/README.md) · [Catálogo de traducciones](internal/locale/catalog.json) · [Licencia GPL-3.0-or-later](LICENSE)
