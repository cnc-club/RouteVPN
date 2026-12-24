[English](README.en.md) · [Русский](README.md) · **简体中文** · [Español](README.es.md) · [Português](README.pt.md)

# RouteVPN

RouteVPN 是一款支持分流的 VPN 客户端，适用于 macOS、Windows、Linux 和 Android。你可以让指定的网站、IP 地址和子网直接联网，其余流量通过 VPN 传输。iPhone 版提供 Xcode 项目。

请从自己的服务器或服务商获取 VLESS 链接或 WireGuard 配置。RouteVPN 支持 Red Shield VPN 等服务商，与这些服务商没有隶属关系。

**界面语言** · 当前源码支持简体中文、俄语、英语、西班牙语和葡萄牙语，默认跟随系统语言。下列安装包发布于此次翻译之前。

| 平台 | 下载 |
| --- | --- |
| macOS 12.5+ · Intel / Apple Silicon | [稳定版 1.5.1](https://github.com/cnc-club/RouteVPN/releases/tag/v1.5.1) · [DMG](https://github.com/cnc-club/RouteVPN/releases/download/v1.5.1/RouteVPN-1.5.1-macOS-12.5-universal.dmg) · [PKG](https://github.com/cnc-club/RouteVPN/releases/download/v1.5.1/RouteVPN-1.5.1-macOS-12.5-universal.pkg) |
| Windows 10/11 x64 | 预览版 · [EXE](https://github.com/cnc-club/RouteVPN/releases/download/v1.5.0-preview.1/RouteVPN-1.5.0-Windows-x64-Setup.exe) · [ZIP](https://github.com/cnc-club/RouteVPN/releases/download/v1.5.0-preview.1/RouteVPN-1.5.0-Windows-x64.zip) |
| Linux x86-64 | 预览版 · [tar.gz](https://github.com/cnc-club/RouteVPN/releases/download/v1.5.0-preview.1/RouteVPN-Linux-x86_64.tar.gz) · [俄语版 Linux 指南](docs/linux.md) |
| Android 9+ ARM64 | [APK 1.0 alpha 4](https://github.com/cnc-club/RouteVPN/releases/download/v1.5.0-preview.1/RouteVPN-Android-1.0-alpha4-arm64.apk) |
| iPhone · iOS 16+ | [Xcode](mobile/ios) |

[所有版本](https://github.com/cnc-club/RouteVPN/releases) · [SHA-256 · macOS](https://github.com/cnc-club/RouteVPN/releases/tag/v1.5.1) · [SHA-256 · 预览版](https://github.com/cnc-club/RouteVPN/releases/tag/v1.5.0-preview.1)

| 桌面版 | Android · 直连列表 | Android · 配置 |
| :---: | :---: | :---: |
| <img src="docs/screenshots/desktop.png" width="370" alt="桌面版"> | <img src="docs/screenshots/android-connected.png" width="225" alt="Android · 直连列表"> | <img src="docs/screenshots/android-profiles.png" width="225" alt="Android · 配置"> |

截图使用俄语界面和示例数据。

## 首次连接

1. 安装 RouteVPN，断开其他 VPN。Mac 版使用本地签名。iPhone 版需要在 Xcode 中编译和签名。移动版仍需在真机上测试。
2. 添加配置并命名，粘贴 VLESS 链接或导入 WireGuard 配置。在手机上也可以扫描配置二维码，图像仅在设备上处理。
3. 选择首选配置，启用备用配置，然后连接。RouteVPN 通过隧道访问 `https://example.org/` 来检查连接。如果检测失败，应用会依次尝试已启用的配置，最多两轮。
4. 在直连列表中添加域名、IP 地址或 CIDR 网段，每行一条，例如 `wiki.example.org`。更改只影响新连接。在桌面版中可以检查目标地址的路由。

## 语言与文档

在桌面版启动前，可设置环境变量 `ROUTEVPN_LANG` 来手动选择语言，可选值为 `zh`、`en`、`ru`、`es` 和 `pt`。配置名称和路由规则保持原样。

[安装、分流与故障排查（俄语）](README.md) · [移动版编译指南（俄语）](mobile/README.md) · [翻译文件](internal/locale/catalog.json) · [GPL-3.0-or-later 许可证](LICENSE)
