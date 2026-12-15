#!/bin/bash
# No Android SDK, signing key, real VPN or user configuration is used.
set -eu
cd "$(dirname "$0")/.."
tools="$PWD/.build/android-tests"
platform="15-robolectric-14663667-2"
jar="$tools/sdk/android-all-$platform.jar"
mkdir -p "$tools/lib" "$tools/sdk"
maven_dependency() {
  local goal=$1
  shift
  mvn -B -ntp -f mobile/android/test/pom.xml -Dmaven.repo.local="$tools/m2" \
    "org.apache.maven.plugins:maven-dependency-plugin:3.8.1:$goal" "$@"
}
maven_dependency copy-dependencies -DoutputDirectory="$tools/lib"
maven_dependency copy -Dartifact="org.robolectric:android-all:$platform" -DoutputDirectory="$tools/sdk"
for file in "$tools"/lib/*.aar; do
  unzip -p "$file" classes.jar > "${file%.aar}.jar"
done
(
  cd mobile/engine
  go build -mod=readonly -tags with_gvisor,with_quic,with_utls,with_wireguard \
    -o "$tools/libroutevpn.so" ./cmd/android
)
classes=$(mktemp -d "$tools/classes.XXXXXX")
javac -encoding UTF-8 -cp "$tools/lib/*:$jar" -d "$classes" \
  mobile/android/src/main/java/club/cnc/routevpn/*.java mobile/android/test/*Test.java
java -Xmx1500m --add-opens=java.base/java.io=ALL-UNNAMED \
  -Drobolectric.offline=true -Drobolectric.usePreinstrumentedJars=false \
  -Drobolectric.dependency.dir="$tools/sdk" -Droutevpn.tools="$tools" \
  -Droutevpn.screenshots="${SCREENSHOT_DIR:-}" -cp "$classes:$tools/lib/*:$jar" \
  org.junit.runner.JUnitCore club.cnc.routevpn.RouteVPNTest
