#!/bin/sh
# Builds the release APK (arm64 only) signed with the owner's key (decision 0026). RIFT_ANDROID_SIGNING
# is the absolute path of a properties file outside the repo with storeFile, storePassword, keyAlias
# and keyPassword; Gradle reads it directly, so this script never sees the passwords.
# RIFT_APP_VARIANT=test builds CI's test package instead: its own app id, signed with the debug key (decision 0075).
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
version=$(cat "$root/VERSION")
fail() { echo "$1" >&2; exit 1; }

variant="${RIFT_APP_VARIANT:-}"
sign="${RIFT_ANDROID_SIGNING:-}"
if [ "$variant" = test ]; then
  [ -z "$sign" ] || fail "测试包用调试密钥签名，不要设置 RIFT_ANDROID_SIGNING"
else
  [ -n "$sign" ] || fail "没有设置 RIFT_ANDROID_SIGNING。它指向仓库外的签名配置文件，内容见 docs/decisions/0026-android-signing.md。"
  case "$sign" in
    /*) ;;
    *) fail "RIFT_ANDROID_SIGNING 要写绝对路径" ;;
  esac
  case "$sign" in
    "$root"/*) fail "签名配置不能放在仓库里" ;;
  esac
  [ -f "$sign" ] || fail "找不到签名配置文件 RIFT_ANDROID_SIGNING"
fi

export ANDROID_HOME="${ANDROID_HOME:-$HOME/Library/Android/sdk}"
export JAVA_HOME="${JAVA_HOME:-/opt/homebrew/opt/openjdk@17}"
export PATH="$JAVA_HOME/bin:$PATH"
[ -f "$root/mobile/modules/rift-node/android/libs/repo/rift/riftbind/0.0.0/riftbind-0.0.0.aar" ] ||
  fail "缺少手机节点库，先运行 make mobile-native"

cd "$root/mobile"
npx expo prebuild --platform android --clean --no-install
cd android
./gradlew assembleRelease -PreactNativeArchitectures=arm64-v8a -q

apk=app/build/outputs/apk/release/app-release.apk
apksigner="$(ls -d "$ANDROID_HOME"/build-tools/* | sort -V | tail -1)/apksigner"
certs=$("$apksigner" verify --print-certs "$apk")
if [ "$variant" = test ]; then
  out="$root/bin/rift-$version-test-android-arm64.apk"
else
  case "$certs" in
    *"CN=Android Debug"*) fail "安装包是用调试密钥签的，签名配置没有生效" ;;
  esac
  out="$root/bin/rift-$version-android-arm64.apk"
fi
mkdir -p "$root/bin"
cp "$apk" "$out"
echo "$certs" | grep -m1 'certificate SHA-256 digest'
shasum -a 256 "$out"
