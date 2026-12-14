#!/bin/sh
# Builds the prototype C debug APK (m1-prototypes.md 3.7): gomobile AAR -> Expo prebuild -> Gradle.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
export JAVA_HOME="${JAVA_HOME:-/opt/homebrew/opt/openjdk@17}"
export ANDROID_HOME="${ANDROID_HOME:-$HOME/Library/Android/sdk}"
export ANDROID_NDK_HOME="${ANDROID_NDK_HOME:-$(ls -d "$ANDROID_HOME"/ndk/* | sort -V | tail -1)}"
export PATH="$JAVA_HOME/bin:$(go env GOPATH)/bin:$PATH"

repo="$here/modules/mobilenet/android/libs/repo/rift/mobilenet/0.0.0"
mkdir -p "$repo"
if [ -z "${SKIP_GO:-}" ]; then
# gomobile needs x/mobile in go.mod; keep that out of the project's dependencies.
cd "$root"
cp go.mod "$here/.go.mod.bak"; cp go.sum "$here/.go.sum.bak"
trap 'cp "$here/.go.mod.bak" "$root/go.mod"; cp "$here/.go.sum.bak" "$root/go.sum"; rm -f "$here"/.go.*.bak' EXIT
go get golang.org/x/mobile/bind >/dev/null
gomobile bind -target=android/arm64 -androidapi 24 -o "$repo/mobilenet-0.0.0.aar" ./prototypes/mobilenet
cat > "$repo/mobilenet-0.0.0.pom" <<POM
<?xml version="1.0" encoding="UTF-8"?>
<project xmlns="http://maven.apache.org/POM/4.0.0">
  <modelVersion>4.0.0</modelVersion>
  <groupId>rift</groupId>
  <artifactId>mobilenet</artifactId>
  <version>0.0.0</version>
  <packaging>aar</packaging>
</project>
POM
fi

cd "$here"
npm install --registry https://registry.npmjs.org
npx expo prebuild --platform android --clean --no-install
cd android && ./gradlew assembleRelease -PreactNativeArchitectures=arm64-v8a
ls -la "$here/android/app/build/outputs/apk/release/"
