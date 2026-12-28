[English](README.en.md) · [Русский](README.md) · [简体中文](README.zh-Hans.md) · [Español](README.es.md) · **Português**

# RouteVPN

O RouteVPN é um cliente de VPN com tunelamento dividido para macOS, Windows, Linux e Android. Você escolhe quais sites, endereços IP e sub-redes usam a conexão direta. O restante do tráfego passa pela VPN. Para iPhone, há um projeto do Xcode.

Você precisa de um link VLESS ou de uma configuração do WireGuard do seu servidor ou provedor. O RouteVPN é um projeto independente compatível com o Red Shield VPN e outros provedores.

**Idiomas** · O código atual usa o idioma do sistema e oferece português, russo, inglês, chinês simplificado e espanhol.

Use **Atualizar rotas** para consultar os domínios da lista sem reconectar a VPN. A atualização automática ocorre a cada 24 horas. As conexões abertas continuam ativas.

| Plataforma | Downloads |
| --- | --- |
| macOS 12.5+ · Intel / Apple Silicon | [Estável 1.5.3](https://github.com/cnc-club/RouteVPN/releases/tag/v1.5.3) · [DMG](https://github.com/cnc-club/RouteVPN/releases/download/v1.5.3/RouteVPN-1.5.3-macOS-12.5-universal.dmg) · [PKG](https://github.com/cnc-club/RouteVPN/releases/download/v1.5.3/RouteVPN-1.5.3-macOS-12.5-universal.pkg) |
| Windows 10/11 x64 | [EXE](https://github.com/cnc-club/RouteVPN/releases/download/v1.5.3/RouteVPN-1.5.3-Windows-x64-Setup.exe) · [ZIP](https://github.com/cnc-club/RouteVPN/releases/download/v1.5.3/RouteVPN-1.5.3-Windows-x64.zip) |
| Linux x86-64 | [tar.gz](https://github.com/cnc-club/RouteVPN/releases/download/v1.5.3/RouteVPN-Linux-x86_64.tar.gz) · [Guia do Linux em russo](docs/linux.md) |
| Android 9+ ARM64 | [APK 1.5.3](https://github.com/cnc-club/RouteVPN/releases/download/v1.5.3/RouteVPN-1.5.3-Android-arm64.apk) |
| iPhone · iOS 16+ | [Xcode](https://github.com/cnc-club/RouteVPN/releases/download/v1.5.3/RouteVPN-iPhone-Xcode.zip) |

[Todas as versões](https://github.com/cnc-club/RouteVPN/releases) · [SHA-256](https://github.com/cnc-club/RouteVPN/releases/download/v1.5.3/SHA256SUMS.txt)

| Computador | Android · Sem VPN | Android · Perfis |
| :---: | :---: | :---: |
| <img src="docs/screenshots/desktop.png" width="370" alt="Computador"> | <img src="docs/screenshots/android-connected.png" width="225" alt="Android · Sem VPN"> | <img src="docs/screenshots/android-profiles.png" width="225" alt="Android · Perfis"> |

As capturas mostram a interface em russo com dados de exemplo.

## Primeira conexão

1. Instale o RouteVPN e desconecte outras VPNs. A versão para Mac tem assinatura local. No iPhone, compile e assine o projeto no Xcode. As versões móveis ainda precisam de testes em aparelhos físicos.
2. Adicione um perfil, escolha um nome e insira o link VLESS ou a configuração do WireGuard. No celular, você também pode ler o código QR do perfil. A imagem é processada no próprio aparelho.
3. Selecione o primeiro perfil, ative as alternativas e toque em **Conectar**. O RouteVPN acessa `https://example.org/` pelo túnel para verificar a conexão. Se a verificação falhar, o aplicativo tenta os outros perfis ativos por até duas rodadas no total.
4. Adicione domínios, endereços IP ou sub-redes CIDR à lista de exceções. Use uma linha para cada item, por exemplo `wiki.example.org`. As alterações se aplicam às novas conexões. No computador, você também pode consultar a rota de um site.

## Idioma e documentação

No computador, defina a variável `ROUTEVPN_LANG` antes de abrir o aplicativo para escolher o idioma. Os valores aceitos são `pt`, `ru`, `en`, `zh` e `es`. Os nomes dos perfis e as regras permanecem como foram inseridos.

[Instalação, rotas e solução de problemas em russo](README.md) · [Compilação para celulares em russo](mobile/README.md) · [Catálogo de traduções](internal/locale/catalog.json) · [Licença GPL-3.0-or-later](LICENSE)
