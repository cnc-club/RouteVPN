**English** · [Русский](README.md) · [简体中文](README.zh-Hans.md) · [Español](README.es.md) · [Português](README.pt.md)

# RouteVPN

RouteVPN is a split tunneling client for macOS, Windows, Linux and Android. Send traffic through your VPN and choose which websites, IP addresses and subnets connect directly. An Xcode project is available for iPhone.

Bring a VLESS link or a WireGuard configuration from your server or provider. RouteVPN works with Red Shield VPN and other providers and is independent of them.

**Interface languages** · The current source follows your system language and supports English, Russian, Simplified Chinese, Spanish and Portuguese.

Use **Refresh routes** to look up the listed domains again without reconnecting. The tunnel refreshes them automatically every 24 hours. Existing connections stay open.

| Platform | Downloads |
| --- | --- |
| macOS 12.5+ · Intel / Apple Silicon | [Stable 1.5.3](https://github.com/cnc-club/RouteVPN/releases/tag/v1.5.3) · [DMG](https://github.com/cnc-club/RouteVPN/releases/download/v1.5.3/RouteVPN-1.5.3-macOS-12.5-universal.dmg) · [PKG](https://github.com/cnc-club/RouteVPN/releases/download/v1.5.3/RouteVPN-1.5.3-macOS-12.5-universal.pkg) |
| Windows 10/11 x64 | [EXE](https://github.com/cnc-club/RouteVPN/releases/download/v1.5.3/RouteVPN-1.5.3-Windows-x64-Setup.exe) · [ZIP](https://github.com/cnc-club/RouteVPN/releases/download/v1.5.3/RouteVPN-1.5.3-Windows-x64.zip) |
| Linux x86-64 | [tar.gz](https://github.com/cnc-club/RouteVPN/releases/download/v1.5.3/RouteVPN-Linux-x86_64.tar.gz) · [Linux guide in Russian](docs/linux.md) |
| Android 9+ ARM64 | [APK 1.5.3](https://github.com/cnc-club/RouteVPN/releases/download/v1.5.3/RouteVPN-1.5.3-Android-arm64.apk) |
| iPhone · iOS 16+ | [Xcode](https://github.com/cnc-club/RouteVPN/releases/download/v1.5.3/RouteVPN-iPhone-Xcode.zip) |

[All releases](https://github.com/cnc-club/RouteVPN/releases) · [SHA-256](https://github.com/cnc-club/RouteVPN/releases/download/v1.5.3/SHA256SUMS.txt)

| Desktop | Android · Bypass VPN | Android · Profiles |
| :---: | :---: | :---: |
| <img src="docs/screenshots/desktop.png" width="370" alt="Desktop"> | <img src="docs/screenshots/android-connected.png" width="225" alt="Android · Bypass VPN"> | <img src="docs/screenshots/android-profiles.png" width="225" alt="Android · Profiles"> |

The screenshots show sample data in the Russian interface.

## First connection

1. Install RouteVPN and disconnect any other VPN. The Mac build is signed locally. On iPhone, build and sign the project in Xcode. The mobile clients still need testing on physical devices.
2. Add a profile, give it a name and enter a VLESS link or WireGuard configuration. On a phone you can scan a profile QR code. The camera processes it locally.
3. Select the first profile, enable the alternatives and connect. RouteVPN requests `https://example.org/` through the tunnel to check connectivity. If it fails, RouteVPN tries the next enabled profile for up to two rounds in total.
4. Add domains, IP addresses or CIDR ranges under **Bypass VPN**. For example, enter `wiki.example.org` on its own line. Changes apply to new connections. On desktop, use the route check to inspect a destination.

## Language and documentation

On desktop, set `ROUTEVPN_LANG` to `en`, `ru`, `zh`, `es` or `pt` before launch to override the system language. Profile names and routing rules stay as entered.

[Installation, routing and troubleshooting in Russian](README.md) · [Mobile builds in Russian](mobile/README.md) · [Translation catalog](internal/locale/catalog.json) · [GPL-3.0-or-later](LICENSE)
