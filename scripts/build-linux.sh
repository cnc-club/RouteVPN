#!/usr/bin/env bash
# Cross-build a portable archive. No installer, systemd service or setuid files.
set -euo pipefail
cd "$(dirname "$0")/.."
root=$PWD
version=1.14.9
source scripts/desktop-version.sh
tags=with_gvisor,with_quic,with_wireguard,with_utls,with_clash_api
export GOOS=linux GOARCH=amd64 GOAMD64=v1 CGO_ENABLED=0
export COPYFILE_DISABLE=1
mkdir -p .build dist
stage=$(mktemp -d "$root/.build/linux-x64.XXXXXX")
dest="$stage/RouteVPN"
mkdir "$dest"
out="${1:-$root/dist/RouteVPN-Linux-x86_64.tar.gz}"
hash(){
    if command -v sha256sum >/dev/null; then sha256sum "$1" | cut -d' ' -f1
    else shasum -a 256 "$1" | cut -d' ' -f1; fi
}
build(){
    go build -mod=readonly -buildvcs=false -trimpath -ldflags="-s -w -buildid= $3" -tags "$tags" -o "$dest/$1" "$2"
}
licenses(){
    go list -mod=readonly -tags "$tags" -deps -f '{{with .Module}}{{.Path}}|{{.Version}}|{{.Dir}}{{end}}' "$@" >> "$stage/modules"
}
go mod download
go mod verify
go mod download -json "github.com/sagernet/sing-box@v$version" > "$stage/core.json"
grep -Fq '"Sum": "h1:q/CkUtdghc6I6zhb4NGQJXKgh/xxFS4iYZkCjvinzsI="' "$stage/core.json"
(
    cd "$(go env GOMODCACHE)/github.com/sagernet/sing-box@v$version"
    build sing-box ./cmd/sing-box "-X github.com/sagernet/sing-box/constant.Version=$version"
    licenses ./cmd/sing-box
)
pin="-X routevpn/internal/control.CoreSHA=$(hash "$dest/sing-box")"
build route-agent ./cmd/agent "$pin"
build RouteVPN ./cmd/desktop "$desktop_flags $pin -X routevpn/internal/control.AgentSHA=$(hash "$dest/route-agent")"
licenses ./cmd/desktop ./cmd/agent
cp LICENSE scripts/icon.svg "$dest/"
cp docs/linux.md "$dest/README.txt"
{
    printf 'RouteVPN https://github.com/cnc-club/RouteVPN\nsing-box %s https://github.com/SagerNet/sing-box\nGo\n' "$version"
    cat "$(go env GOROOT)/LICENSE"
    sort -u "$stage/modules" | while IFS='|' read -r name ver dir; do
        [ -n "$dir" ] || continue
        printf '\n%s %s\n' "$name" "$ver"
        for license in "$dir"/{LICENSE,LICENCE,COPYING,NOTICE}*; do
            if [ -f "$license" ]; then cat "$license"; fi
        done
    done
} > "$dest/NOTICES.txt"
chmod 755 "$dest" "$dest/RouteVPN" "$dest/route-agent" "$dest/sing-box"
tar -czf "$out" -C "$stage" RouteVPN
printf '%s  %s\n' "$(hash "$out")" "$out"
