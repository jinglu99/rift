#!/bin/sh
# Builds the Android APK (arm64 only).
# - Release (default): requires RIFT_ANDROID_SIGNING pointing to a properties file outside the repo (decisions 0026, 0117).
# - Test (RIFT_APP_VARIANT=test): signs with RIFT_ANDROID_SIGNING when provided (required in CI, decision 0117);
#   locally without RIFT_ANDROID_SIGNING, falls back to the debug key for local testing.
# Gradle reads the properties file directly, so passwords never appear on a command line or in logs.
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
root_real=$(cd "$root" && pwd -P)
version=$(cat "$root/VERSION")
fail() { echo "$1" >&2; exit 1; }

variant="${RIFT_APP_VARIANT:-}"
case "$variant" in
  ""|test) ;;
  *) fail "未知的 RIFT_APP_VARIANT：$variant" ;;
esac

is_ci=0
if [ "${CI:-}" = true ] || [ "${GITHUB_ACTIONS:-}" = true ] || [ "${RIFT_REQUIRE_SIGNING:-}" = 1 ]; then
  is_ci=1
fi

check_outside_repo() {
  target="$1"
  label="$2"
  case "$target" in
    /*) ;;
    *) fail "$label 要写绝对路径" ;;
  esac
  case "$target" in
    "$root"/*|"$root_real"/*) fail "$label 不能放在仓库里" ;;
  esac
  [ -f "$target" ] || fail "找不到 $label 指定的文件"
  dir_real=$(cd "$(dirname "$target")" && pwd -P)
  case "$dir_real/" in
    "$root_real/"*) fail "$label 不能放在仓库里" ;;
  esac
}

validate_signing_file() {
  cfg="$1"
  check_outside_repo "$cfg" "RIFT_ANDROID_SIGNING"

  has_store_file=0
  has_store_pass=0
  has_key_alias=0
  has_key_pass=0
  store_file=""

  while IFS= read -r line || [ -n "$line" ]; do
    line=$(printf '%s' "$line" | tr -d '\r')
    trimmed="$line"
    while :; do
      case "$trimmed" in
        ' '*|'	'*) trimmed=${trimmed#?} ;;
        *) break ;;
      esac
    done
    case "$trimmed" in
      ""|\#*|\!*) continue ;;
    esac
    case "$trimmed" in
      *=*) ;;
      *) continue ;;
    esac
    key=${trimmed%%=*}
    val=${trimmed#*=}
    while :; do
      case "$key" in
        *' '|*'	') key=${key%?} ;;
        *) break ;;
      esac
    done
    while :; do
      case "$val" in
        ' '*|'	'*) val=${val#?} ;;
        *) break ;;
      esac
    done
    [ -n "$val" ] || continue
    case "$key" in
      storeFile) has_store_file=1; store_file="$val" ;;
      storePassword) has_store_pass=1 ;;
      keyAlias) has_key_alias=1 ;;
      keyPassword) has_key_pass=1 ;;
    esac
  done < "$cfg"

  [ "$has_store_file" = 1 ] || fail "RIFT_ANDROID_SIGNING 文件里缺少 storeFile"
  [ "$has_store_pass" = 1 ] || fail "RIFT_ANDROID_SIGNING 文件里缺少 storePassword"
  [ "$has_key_alias" = 1 ] || fail "RIFT_ANDROID_SIGNING 文件里缺少 keyAlias"
  [ "$has_key_pass" = 1 ] || fail "RIFT_ANDROID_SIGNING 文件里缺少 keyPassword"

  check_outside_repo "$store_file" "storeFile"
}

sign="${RIFT_ANDROID_SIGNING:-}"
if [ -n "$sign" ]; then
  validate_signing_file "$sign"
elif [ "$variant" = test ] && [ "$is_ci" = 0 ]; then
  :
elif [ "$variant" = test ]; then
  fail "CI 构建安卓测试包必须设置 RIFT_ANDROID_SIGNING（使用专用测试签名密钥，不能退回调试密钥；见 docs/decisions/0117-ci-android-signing.md）"
else
  fail "没有设置 RIFT_ANDROID_SIGNING。它指向仓库外的签名配置文件，内容见 docs/decisions/0026-android-signing.md。"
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
certs=$("$apksigner" verify --print-certs "$apk") || fail "安装包没有有效签名：$certs"
if [ -n "$sign" ]; then
  case "$certs" in
    *"CN=Android Debug"*) fail "安装包是用调试密钥签的，签名配置没有生效" ;;
  esac
fi
[ "$variant" = test ] || "$root/scripts/apk-cert-check.sh" "$apk"
if [ "$variant" = test ]; then
  out="$root/bin/rift-$version-test-android-arm64.apk"
else
  out="$root/bin/rift-$version-android-arm64.apk"
fi
mkdir -p "$root/bin"
cp "$apk" "$out"
echo "$certs" | grep -m1 'certificate SHA-256 digest'
if command -v sha256sum >/dev/null 2>&1; then
  sha256sum "$out"
else
  shasum -a 256 "$out"
fi
