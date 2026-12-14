#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
ROOT="$PWD"
DL="$ROOT/.build/downloads"
export PATH="$DL/go/bin:$ROOT/.build/gopath/bin:$PATH"
export GOPATH="$ROOT/.build/gopath" GOCACHE="$ROOT/.build/cache"
export MACOSX_DEPLOYMENT_TARGET=26.0
V=1.14.9
OUT="${ROUTEVPN_STAGE:-$ROOT}"
APP="${ROUTEVPN_DIST:-$OUT/dist}/RouteVPN.app"
BUNDLE="$APP/Contents"
BIN="$BUNDLE/MacOS"
RES="$BUNDLE/Resources"
WIN="${ROUTEVPN_STAGE:-$ROOT/.build}/RouteVPN"
mkdir -p "$BIN" "$RES" "$DL" "$WIN" "$ROOT/.build/icon.iconset"
cd "$DL"
download(){
 if [ ! -f "$2" ]; then curl -fLsS --retry 2 "https://github.com/SagerNet/sing-box/releases/download/v$V/sing-box-$V-$1" -o "$2"; fi
 echo "$3  $2" | shasum -a 256 -c -
}
download darwin-arm64.tar.gz mac.tar.gz eabde74438348b7e4566515eb76a7b575578fd38578189ecbd98586e50c462b5
download windows-amd64.zip win.zip 51fe912f6b357aca1863a747e9e521603c922fdc1557eecbef5f1271186c76f1
tar -xzf mac.tar.gz
unzip -oq win.zip
cp "sing-box-$V-darwin-arm64/sing-box" "$BIN/sing-box"
cp "sing-box-$V-windows-amd64/"{sing-box.exe,libcronet.dll} "$WIN/"
cd "$ROOT"
go mod download
go mod verify
cp scripts/Info.plist "$BUNDLE/"
if [ ! -f .build/route.icns ] || [ scripts/icon.svg -nt .build/route.icns ]; then
for side in 16 32 128 256 512; do
 rsvg-convert -w "$side" scripts/icon.svg -o ".build/icon.iconset/icon_${side}x${side}.png"
 rsvg-convert -w "$((side*2))" scripts/icon.svg -o ".build/icon.iconset/icon_${side}x${side}@2x.png"
done
iconutil -c icns .build/icon.iconset -o .build/route.icns
fi
cp .build/route.icns "$RES/RouteVPN.icns"
magick .build/icon.iconset/icon_512x512.png -define icon:auto-resize=256,128,64,48,32,16 .build/icon.ico
if ! command -v rsrc >/dev/null; then go install github.com/akavel/rsrc@v0.10.2; fi
rsrc -arch amd64 -ico .build/icon.ico -o cmd/desktop/icon_windows_amd64.syso
{
 echo "sing-box $V https://github.com/SagerNet/sing-box/tree/v$V"
 echo "Unmodified binaries from https://github.com/SagerNet/sing-box/releases/tag/v$V"
 echo "GNU GPL version 3 or later https://www.gnu.org/licenses/gpl-3.0.txt"
 cat "$DL/sing-box-$V-darwin-arm64/LICENSE"
 echo; echo 'Go'; cat "$(go env GOROOT)/LICENSE"
 for pkg in golang.org/x/net golang.org/x/text golang.org/x/sys github.com/Microsoft/go-winio github.com/jchv/go-webview2 github.com/jchv/go-winloader; do
  dir=$(go list -m -f '{{.Dir}}' "$pkg")
  echo;echo "$pkg"
  cat "$dir"/LICENSE*
 done
 cat "$(go list -m -f '{{.Dir}}' github.com/jchv/go-webview2)"/webviewloader/sdk/LICENSE.txt
} > "$RES/NOTICES.txt"
cp "$RES/NOTICES.txt" "$WIN/"
printf '\nlibcronet.dll from the sing-box %s Windows release (https://github.com/SagerNet/cronet-go)\n' "$V" >> "$WIN/NOTICES.txt"
cp LICENSE "$RES/LICENSE"
cp LICENSE "$WIN/LICENSE"
go build -trimpath -ldflags='-s -w' -o "$BIN/route-agent" ./cmd/agent
codesign --force --sign - --options runtime --identifier local.routevpn.worker "$BIN/route-agent"
digest(){ shasum -a 256 "$1" | cut -d' ' -f1; }
go build -trimpath -ldflags="-s -w -X routevpn/internal/control.AgentSHA=$(digest "$BIN/route-agent")" -o "$BIN/RouteVPN" ./cmd/desktop
codesign --force --sign - --options runtime --timestamp=none "$APP"
codesign --verify --deep --strict "$APP"
export GOOS=windows GOARCH=amd64 CGO_ENABLED=0
go build -trimpath -ldflags='-s -w' -o "$WIN/route-agent.exe" ./cmd/agent
go build -trimpath -ldflags="-s -w -H windowsgui -X routevpn/internal/control.AgentSHA=$(digest "$WIN/route-agent.exe")" -o "$WIN/RouteVPN.exe" ./cmd/desktop
cp README.md "$WIN/README.txt"
(cd "$WIN/.." && zip -q -X -FS "$OUT/RouteVPN-Windows-x64.zip" RouteVPN/{RouteVPN.exe,route-agent.exe,sing-box.exe,libcronet.dll,LICENSE,NOTICES.txt,README.txt})
ditto -c -k --norsrc --noextattr --keepParent "$APP" "$OUT/RouteVPN-macOS-arm64.zip"
echo 'RouteVPN ready'
