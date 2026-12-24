#!/bin/sh
# mobile-native.sh [ios]: builds the phone's embedded Rift node (mobile/native/riftbind) into an AAR in the native module's
# local maven repo, or with ios into an xcframework in its pod, which needs a Mac with Xcode.
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
export ANDROID_HOME="${ANDROID_HOME:-$HOME/Library/Android/sdk}"
export ANDROID_NDK_HOME="${ANDROID_NDK_HOME:-$(ls -d "$ANDROID_HOME"/ndk/* 2>/dev/null | sort -V | tail -1)}"
export JAVA_HOME="${JAVA_HOME:-/opt/homebrew/opt/openjdk@17}"
export PATH="$JAVA_HOME/bin:$(go env GOPATH)/bin:$PATH"
command -v gomobile >/dev/null || { echo "缺少 gomobile：go install golang.org/x/mobile/cmd/gomobile@latest && gomobile init" >&2; exit 1; }

cd "$root"
# UPDATE_URL comes from the release workflow alone; UPDATE_KEY only stands in for the release key when trying updates out.
bind=rift/mobile/native/riftbind
ldflags="-X $bind.version=$(cat VERSION) -X $bind.updateURL=${UPDATE_URL:-} -X $bind.updateKey=${UPDATE_KEY:-}"
# gomobile needs x/mobile in go.mod; keep it out of the project's dependencies (decision 0027).
bak=$(mktemp -d)
cp go.mod go.sum "$bak/"
trap 'cp "$bak/go.mod" "$bak/go.sum" "$root/"; rm -rf "$bak"' EXIT
go get golang.org/x/mobile/bind >/dev/null
if [ "${1:-android}" = ios ]; then
  out="$root/mobile/modules/rift-node/ios/Frameworks"
  mkdir -p "$out"
  gomobile bind -target=ios,iossimulator -iosversion 16.4 -o "$out/Riftbind.xcframework" ./mobile/native/riftbind
  ls "$out/Riftbind.xcframework"
  exit
fi
repo="$root/mobile/modules/rift-node/android/libs/repo/rift/riftbind/0.0.0"
mkdir -p "$repo"
gomobile bind -target=android/arm64 -androidapi 24 -ldflags "$ldflags" -o "$repo/riftbind-0.0.0.aar" ./mobile/native/riftbind
cat > "$repo/riftbind-0.0.0.pom" <<POM
<?xml version="1.0" encoding="UTF-8"?>
<project xmlns="http://maven.apache.org/POM/4.0.0">
  <modelVersion>4.0.0</modelVersion>
  <groupId>rift</groupId>
  <artifactId>riftbind</artifactId>
  <version>0.0.0</version>
  <packaging>aar</packaging>
</project>
POM
ls -la "$repo"
