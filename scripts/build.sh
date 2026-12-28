#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
ROOT="$PWD"
DL="$ROOT/.build/downloads"
export PATH="$DL/go/bin:$ROOT/.build/gopath/bin:$PATH"
export GOPATH="$ROOT/.build/gopath" GOCACHE="$ROOT/.build/cache"
case "${1:-}" in
  "") mac_only=0 ;;
  --mac-only) mac_only=1 ;;
  *) echo "Usage: bash scripts/build.sh [--mac-only]" >&2; exit 2 ;;
esac
export GOTOOLCHAIN=local
case "$(go env GOVERSION)" in
  go1.26.*) ;;
  *) echo 'Use Go 1.26.x for macOS Monterey support' >&2; exit 1 ;;
esac
export MACOSX_DEPLOYMENT_TARGET=12.5
# Include the deployment target in cgo's cache key, even on a newer build host.
export CGO_CFLAGS="-O2 -g -mmacosx-version-min=$MACOSX_DEPLOYMENT_TARGET"
export CGO_CXXFLAGS="$CGO_CFLAGS" CGO_LDFLAGS="$CGO_CFLAGS"
V=1.14.9
source scripts/desktop-version.sh
OUT="${ROUTEVPN_STAGE:-$ROOT}"
APP="${ROUTEVPN_DIST:-$OUT/dist}/RouteVPN.app"
BUNDLE="$APP/Contents"
BIN="$BUNDLE/MacOS"
RES="$BUNDLE/Resources"
WIN="${ROUTEVPN_STAGE:-$ROOT/.build}/RouteVPN"
mkdir -p "$BIN" "$RES" "$DL" "$ROOT/.build/icon.iconset"
stage=$(mktemp -d "$ROOT/.build/universal.XXXXXXXX")
trap 'rm -rf "$stage"' EXIT
export GOOS=darwin CGO_ENABLED=1
unset GOARCH
go mod download
go mod verify
go mod download -json "github.com/sagernet/sing-box@v$V" > "$stage/core.json"
test "$(plutil -extract Sum raw "$stage/core.json")" = 'h1:q/CkUtdghc6I6zhb4NGQJXKgh/xxFS4iYZkCjvinzsI='
core=$(plutil -extract Dir raw "$stage/core.json")
cp scripts/Info.plist "$BUNDLE/"
plutil -insert RouteVPNBuildDate -string "$build_date" "$BUNDLE/Info.plist"
if [ ! -f .build/route.icns ] || [ scripts/icon.svg -nt .build/route.icns ]; then
for side in 16 32 128 256 512; do
 rsvg-convert -w "$side" scripts/icon.svg -o ".build/icon.iconset/icon_${side}x${side}.png"
 rsvg-convert -w "$((side*2))" scripts/icon.svg -o ".build/icon.iconset/icon_${side}x${side}@2x.png"
done
iconutil -c icns .build/icon.iconset -o .build/route.icns
fi
cp .build/route.icns "$RES/RouteVPN.icns"
{
 echo "sing-box $V https://github.com/SagerNet/sing-box/tree/v$V"
 echo "GNU GPL version 3 or later https://www.gnu.org/licenses/gpl-3.0.txt"
 cat "$core/LICENSE"
 echo; echo 'Go'; cat "$(go env GOROOT)/LICENSE"
 for pkg in golang.org/x/net golang.org/x/text golang.org/x/sys; do
  dir=$(go list -m -f '{{.Dir}}' "$pkg")
  echo;echo "$pkg"
  cat "$dir"/LICENSE*
 done
} > "$RES/NOTICES.txt"
cp LICENSE "$RES/LICENSE"

# Sign each universal binary before embedding its digest in the next one.
digest(){ shasum -a 256 "$1" | cut -d' ' -f1; }
universal(){
 local name="$1" pkg="$2" flags="$3" arch
 shift 3
 for arch in arm64 amd64; do
  GOARCH=$arch go build -mod=readonly -trimpath -ldflags="-s -w $flags" "$@" -o "$stage/$name-$arch" "$pkg"
 done
 lipo -create "$stage/$name-arm64" "$stage/$name-amd64" -output "$BIN/$name"
 for arch in arm64 x86_64; do
  test "$(otool -arch "$arch" -l "$BIN/$name" | awk '$1=="minos"{print $2}')" = "$MACOSX_DEPLOYMENT_TARGET"
 done
}
(
 cd "$core"
 universal sing-box ./cmd/sing-box "-buildid= -X github.com/sagernet/sing-box/constant.Version=$V" \
   -buildvcs=false -tags with_gvisor,with_quic,with_wireguard,with_utls,with_clash_api
)
codesign --force --sign - --timestamp=none --options runtime --identifier local.routevpn.core "$BIN/sing-box"
core_hash="-X routevpn/internal/control.CoreSHA=$(digest "$BIN/sing-box")"
universal route-agent ./cmd/agent "$core_hash"
codesign --force --sign - --timestamp=none --options runtime --identifier local.routevpn.worker "$BIN/route-agent"
universal RouteVPN ./cmd/desktop "$desktop_flags $core_hash -X routevpn/internal/control.AgentSHA=$(digest "$BIN/route-agent")"
codesign --force --sign - --options runtime --timestamp=none "$APP"
codesign --verify --all-architectures --deep --strict "$APP"
ditto -c -k --norsrc --noextattr --keepParent "$APP" "$OUT/RouteVPN-macOS-universal.zip"
if [ "$mac_only" = 1 ]; then exit 0; fi

mkdir -p "$WIN"
(
 cd "$DL"
 if [ ! -f win.zip ]; then
  curl -fLsS --retry 2 "https://github.com/SagerNet/sing-box/releases/download/v$V/sing-box-$V-windows-amd64.zip" -o win.zip
 fi
 echo '51fe912f6b357aca1863a747e9e521603c922fdc1557eecbef5f1271186c76f1  win.zip' | shasum -a 256 -c -
 unzip -oq win.zip
 cp "sing-box-$V-windows-amd64/"{sing-box.exe,libcronet.dll} "$WIN/"
)
magick .build/icon.iconset/icon_512x512.png -define icon:auto-resize=256,128,64,48,32,16 .build/icon.ico
if ! command -v rsrc >/dev/null; then go install github.com/akavel/rsrc@v0.10.2; fi
rsrc -arch amd64 -ico .build/icon.ico -o cmd/desktop/icon_windows_amd64.syso
cp LICENSE "$WIN/LICENSE"
{
 cat "$RES/NOTICES.txt"
 for pkg in github.com/Microsoft/go-winio github.com/jchv/go-webview2 github.com/jchv/go-winloader; do
  dir=$(go list -m -f '{{.Dir}}' "$pkg")
  echo;echo "$pkg"
  cat "$dir"/LICENSE*
 done
 cat "$(go list -m -f '{{.Dir}}' github.com/jchv/go-webview2)"/webviewloader/sdk/LICENSE.txt
 printf '\nlibcronet.dll from the sing-box %s Windows release (https://github.com/SagerNet/cronet-go)\n' "$V"
} > "$WIN/NOTICES.txt"
export GOOS=windows GOARCH=amd64 CGO_ENABLED=0
go build -trimpath -ldflags='-s -w' -o "$WIN/route-agent.exe" ./cmd/agent
go build -trimpath -ldflags="-s -w -H windowsgui $desktop_flags -X routevpn/internal/control.AgentSHA=$(digest "$WIN/route-agent.exe")" -o "$WIN/RouteVPN.exe" ./cmd/desktop
cp README.md "$WIN/README.txt"
(cd "$WIN/.." && zip -q -X -FS "$OUT/RouteVPN-Windows-x64.zip" RouteVPN/{RouteVPN.exe,route-agent.exe,sing-box.exe,libcronet.dll,LICENSE,NOTICES.txt,README.txt})
echo 'RouteVPN ready'
