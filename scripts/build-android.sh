#!/bin/bash
# Apache-licensed command-line build tools, JDK 17 and the Android 15 API jar.
set -eu
cd "$(dirname "$0")/.."
root="$PWD"
tools="${MOBILE_TOOLS:-$root/.build/mobile-tools}"
keys="${ROUTEVPN_SIGNING_DIR:-$root/.build/android-signing}"
mkdir -p "$tools" "$root/dist"
stage=$(mktemp -d "$tools/build.XXXXXX")
fetch() {
  local file="$tools/${3:-${1##*/}}"
  if [ ! -e "$file" ]; then
    curl -q -fLsS --retry 2 "$1" -o "$file.part"
    echo "$2  $file.part" | shasum -a 256 -c -
    mv "$file.part" "$file"
  fi
  echo "$2  $file" | shasum -a 256 -c -
}
maven=https://dl.google.com/dl/android/maven2/com/android/tools
aapt=aapt2-8.9.2-12782657-osx.jar
fetch "$maven/build/aapt2/8.9.2-12782657/$aapt" 5d0aec6851fffbc9f6c8a8b50390c0bc976aa0ddf57a8a3a39061ed54b609ad1
fetch "$maven/r8/8.9.35/r8-8.9.35.jar" 204b2fc2b0f4e888dc0ef748b58090def1bf4185068d36abbb94841dbc7107a8
fetch "$maven/build/apksig/8.9.2/apksig-8.9.2.jar" c070ed1394629d74641aa0906f60b2ffa1ee77e6366a1f93437f59717b1aeb89
platform=android-all-15-robolectric-12650502.jar
qr=core-3.5.4.jar
fetch "https://repo.maven.apache.org/maven2/com/google/zxing/core/3.5.4/$qr" 71de5d89341b5fcf5dd89da7f44e84d825d0e084cdf3ec77c9abe26b0f0ceb13
fetch https://raw.githubusercontent.com/zxing/zxing/zxing-3.5.4/LICENSE 3f62881f0566227a24b12e5a754cc79f39aaa94883038e95c94812e1f50af42f zxing-LICENSE
fetch "https://repo.maven.apache.org/maven2/org/robolectric/android-all/15-robolectric-12650502/$platform" 6c0670454f6fcee9f1b17aa393e81d71bf26e7e6ae7c5777ed3924b062191d5b
unzip -qo "$tools/$aapt" aapt2 -d "$stage"
src="$root/mobile/android/src/main"
mkdir -p "$stage"/{classes,lib/arm64-v8a,signer,assets}
cp "$root/LICENSE" "$stage/assets/LICENSE.txt"
(
 cd mobile/engine
 export GOOS=android GOARCH=arm64 CGO_ENABLED=0
 tags=with_gvisor,with_quic,with_utls,with_wireguard
 go build -trimpath -mod=readonly -tags "$tags" \
  -ldflags="-s -w -R 65536" -o "$stage/lib/arm64-v8a/libroutevpn.so" ./cmd/android
 go list -mod=readonly -tags "$tags" -deps -f '{{with .Module}}{{.Path}}|{{.Version}}|{{.Dir}}{{end}}' ./cmd/android > "$stage/modules.txt"
 {
   echo 'RouteVPN https://github.com/cnc-club/RouteVPN'
   echo 'ZXing core 3.5.4, Copyright ZXing authors, Apache License 2.0 https://github.com/zxing/zxing'
   cat "$tools/zxing-LICENSE"
   cat "$(go env GOROOT)/LICENSE"
   sort -u "$stage/modules.txt" | while IFS='|' read -r name version dir; do
     [ -n "$dir" ] || continue
     printf '\n%s %s\n' "$name" "$version"
     for license in "$dir"/{LICENSE,LICENCE,COPYING,NOTICE}*; do
       if [ -f "$license" ]; then cat "$license"; fi
     done
   done
 } > "$stage/assets/NOTICES.txt"
)
cd "$stage"
./aapt2 compile --dir "$src/res" -o resources.zip
./aapt2 link -o app.apk -I "$tools/$platform" --manifest "$src/AndroidManifest.xml" resources.zip
javac -encoding UTF-8 -source 8 -target 8 -Xlint:-options -classpath "$tools/$platform:$tools/$qr" -d classes "$src"/java/club/cnc/routevpn/*.java
java -cp "$tools/r8-8.9.35.jar" com.android.tools.r8.D8 --release --min-api 28 --lib "$tools/$platform" --output . classes/club/cnc/routevpn/*.class "$tools/$qr"
zip -q -X app.apk classes.dex lib/arm64-v8a/libroutevpn.so assets/LICENSE.txt assets/NOTICES.txt
javac -cp "$tools/apksig-8.9.2.jar" -d signer "$root/mobile/android/Sign.java"
if [ ! -d "$keys" ]; then
  (
    umask 077
    mkdir -m 700 "$keys"
    openssl rand -hex 32 > "$keys/password"
    keytool -genkeypair -alias routevpn -keystore "$keys/signing.p12" -storetype PKCS12 \
      -storepass:file "$keys/password" -keyalg RSA -keysize 3072 -validity 10000 -dname 'CN=RouteVPN Android Preview'
  )
fi
java -cp "signer:$tools/apksig-8.9.2.jar" Sign "$keys" app.apk signed.apk
./aapt2 dump badging signed.apk | grep -E '^(package:|minSdkVersion:|targetSdkVersion:|launchable-activity:|native-code:)'
unzip -tq signed.apk
out="${1:-$root/dist/RouteVPN-Android-arm64.apk}"
cp signed.apk "$out"
shasum -a 256 "$out"
