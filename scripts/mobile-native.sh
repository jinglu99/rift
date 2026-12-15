#!/bin/sh
# Builds the phone's embedded Rift node (mobile/native/riftbind) into an AAR in the native module's local maven repo.
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
export ANDROID_HOME="${ANDROID_HOME:-$HOME/Library/Android/sdk}"
export ANDROID_NDK_HOME="${ANDROID_NDK_HOME:-$(ls -d "$ANDROID_HOME"/ndk/* | sort -V | tail -1)}"
export JAVA_HOME="${JAVA_HOME:-/opt/homebrew/opt/openjdk@17}"
export PATH="$JAVA_HOME/bin:$(go env GOPATH)/bin:$PATH"
command -v gomobile >/dev/null || { echo "缺少 gomobile：go install golang.org/x/mobile/cmd/gomobile@latest && gomobile init" >&2; exit 1; }

repo="$root/mobile/modules/rift-node/android/libs/repo/rift/riftbind/0.0.0"
mkdir -p "$repo"
cd "$root"
# gomobile needs x/mobile in go.mod; keep it out of the project's dependencies (decision 0027).
bak=$(mktemp -d)
cp go.mod go.sum "$bak/"
trap 'cp "$bak/go.mod" "$bak/go.sum" "$root/"; rm -rf "$bak"' EXIT
go get golang.org/x/mobile/bind >/dev/null
gomobile bind -target=android/arm64 -androidapi 24 -o "$repo/riftbind-0.0.0.aar" ./mobile/native/riftbind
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
