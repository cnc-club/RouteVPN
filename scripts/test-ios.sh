#!/bin/bash
# Mac-hosted Swift and Go checks. No signing, camera or real credentials required.
set -eu
cd "$(dirname "$0")/.."
root="$PWD"
out="$root/.build/ios-tests"
mkdir -p "$out/modules"
export CLANG_MODULE_CACHE_PATH="$out/modules"
export MACOSX_DEPLOYMENT_TARGET=14.0
(
  cd mobile/engine
  CGO_ENABLED=1 go build -mod=readonly -buildmode=c-archive \
    -tags with_gvisor,with_quic,with_utls,with_wireguard \
    -ldflags="-s -w" -o "$out/libRouteVPN.a" ./cmd/apple
)
cd mobile/ios
plutil -lint App/Info.plist Tunnel/Info.plist RouteVPN.xcodeproj/project.pbxproj
flags=(-swift-version 5 -module-cache-path "$out/modules" -import-objc-header Shared/Bridge.h)
swiftc -frontend -parse -target arm64-apple-ios16.0 App/*.swift Shared/Profile.swift Tunnel/PacketTunnelProvider.swift
swiftc "${flags[@]}" -typecheck Shared/Profile.swift App/*.swift
swiftc "${flags[@]}" -typecheck Shared/Profile.swift Tunnel/PacketTunnelProvider.swift
swiftc "${flags[@]}" Shared/Profile.swift Tests/main.swift "$out/libRouteVPN.a" \
  -framework Security -framework CoreFoundation -framework SystemConfiguration -framework Network -lresolv -o "$out/check"
"$out/check"
