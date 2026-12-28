#!/bin/sh
# apk-cert-check.sh <apk> [<apk of the previous release>]: fails unless each is validly signed with the one
# certificate in mobile/release-cert.sha256. Phones refuse an update signed with any other (decision 0224).
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
fail() { echo "$1" >&2; exit 1; }
[ "$#" = 1 ] || [ "$#" = 2 ] || fail "用法：apk-cert-check.sh <安装包> [<上一个正式版的安装包>]，每个只能有一份"

want=$(cat "$root/mobile/release-cert.sha256")
printf '%s\n' "$want" | grep -Eqx '[0-9a-f]{64}' || fail "mobile/release-cert.sha256 里要正好是一个 SHA-256 指纹"
android_home="${ANDROID_HOME:-$HOME/Library/Android/sdk}"
apksigner="$(ls -d "$android_home"/build-tools/* | sort -V | tail -1)/apksigner"

check() {
  [ -f "$2" ] || fail "找不到$1：$2"
  out=$("$apksigner" verify --print-certs "$2" 2>&1) || fail "$1没有有效签名：$2
$out"
  # Several signers give several lines, which match no single certificate.
  got=$(printf '%s\n' "$out" | sed -n 's/.*certificate SHA-256 digest: *//p' | sort -u)
  [ "$got" = "$want" ] || fail "$1的签名证书和登记的正式版证书不一致，用户没法覆盖安装：$2
登记的：$want
实际的：${got:-没有}"
}
check 安装包 "$1"
[ "$#" = 1 ] || check 上一个正式版的安装包 "$2"
echo "签名证书和正式版一致：$want"
