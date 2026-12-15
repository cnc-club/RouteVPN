#!/bin/bash
set -eu
cd "$(dirname "$0")/../mobile/engine"
export PATH="/opt/homebrew/bin:/usr/local/bin:$PATH"
if ! command -v go >/dev/null && [ -x ../../.build/downloads/go/bin/go ]; then
    export PATH="$PWD/../../.build/downloads/go/bin:$PATH"
fi
export GOOS=ios GOARCH=arm64 CGO_ENABLED=1
sdk=$(xcrun --sdk iphoneos --show-sdk-path)
export CC=$(xcrun --sdk iphoneos --find clang)
export CGO_CFLAGS="-isysroot $sdk -arch arm64 -miphoneos-version-min=16.0 -fapplication-extension"
export CGO_LDFLAGS="-isysroot $sdk -arch arm64 -miphoneos-version-min=16.0"
mkdir -p "$1"
go build -trimpath -mod=readonly -buildmode=c-archive -tags with_gvisor,with_quic,with_utls,with_wireguard \
  -ldflags="-s -w" -o "$1/libRouteVPN.a" ./cmd/apple
