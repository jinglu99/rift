#!/bin/sh
# Validates Android signing secrets from GitHub Actions and writes temporary keystore + properties outside the repo (decision 0117).
# Usage:
#   scripts/ci-android-signing.sh --check
#   scripts/ci-android-signing.sh <abs-output-dir-outside-repo>
set -eu
umask 077

root=$(cd "$(dirname "$0")/.." && pwd)
root_real=$(cd "$root" && pwd -P)
prefix="${SIGNING_PREFIX:-ANDROID_RELEASE}"
fail() { echo "$1" >&2; exit 1; }

validate_secrets() {
  missing=""
  [ -n "${SIGNING_KEYSTORE_BASE64:-}" ] || missing="$missing ${prefix}_KEYSTORE_BASE64"
  [ -n "${SIGNING_STORE_PASSWORD:-}" ] || missing="$missing ${prefix}_STORE_PASSWORD"
  [ -n "${SIGNING_KEY_ALIAS:-}" ] || missing="$missing ${prefix}_KEY_ALIAS"
  [ -n "${SIGNING_KEY_PASSWORD:-}" ] || missing="$missing ${prefix}_KEY_PASSWORD"
  if [ -n "$missing" ]; then
    fail "缺少签名 Secret：${missing# }"
  fi

  nl='
'
  cr=$(printf '\r')
  case "$SIGNING_STORE_PASSWORD" in *"$nl"*|*"$cr"*) fail "${prefix}_STORE_PASSWORD 不能包含换行符" ;; esac
  case "$SIGNING_KEY_ALIAS" in *"$nl"*|*"$cr"*) fail "${prefix}_KEY_ALIAS 不能包含换行符" ;; esac
  case "$SIGNING_KEY_PASSWORD" in *"$nl"*|*"$cr"*) fail "${prefix}_KEY_PASSWORD 不能包含换行符" ;; esac
}

decode_keystore() {
  target="$1"
  cleaned=$(printf '%s' "$SIGNING_KEYSTORE_BASE64" | tr -d ' \t\r\n')
  [ -n "$cleaned" ] || fail "缺少签名 Secret：${prefix}_KEYSTORE_BASE64"
  if ! printf '%s' "$cleaned" | base64 -d > "$target" 2>/dev/null; then
    fail "${prefix}_KEYSTORE_BASE64 不是有效的 base64 编码"
  fi
  [ -s "$target" ] || fail "${prefix}_KEYSTORE_BASE64 解码结果为空"
}

escape_prop() {
  # Pass via env rather than argv so passwords never appear in process listings.
  PROP_VAL="$1" awk 'BEGIN {
    s = ENVIRON["PROP_VAL"]
    out = ""
    n = length(s)
    for (i = 1; i <= n; i++) {
      c = substr(s, i, 1)
      if (c == "\\") out = out "\\\\"
      else if (i == 1 && (c == " " || c == "\t")) out = out "\\" c
      else out = out c
    }
    printf "%s", out
  }'
}

if [ "$#" -ne 1 ]; then
  fail "用法：$0 --check | <仓库外的绝对目录>"
fi

if [ "$1" = "--check" ]; then
  validate_secrets
  tmp=$(mktemp "${TMPDIR:-/tmp}/rift-signing-check.XXXXXX")
  trap 'rm -f "$tmp"' EXIT
  decode_keystore "$tmp"
  exit 0
fi

out_dir="$1"
case "$out_dir" in
  /*) ;;
  *) fail "临时签名目录要写绝对路径" ;;
esac
case "$out_dir/" in
  "$root/"*|"$root_real/"*) fail "临时签名目录不能放在仓库里" ;;
esac
parent_dir=$(dirname "$out_dir")
if [ -d "$parent_dir" ]; then
  parent_real=$(cd "$parent_dir" && pwd -P)
  case "$parent_real/" in
    "$root_real/"*) fail "临时签名目录不能放在仓库里" ;;
  esac
fi

validate_secrets

rm -rf "$out_dir"
cleanup() { rm -rf "$out_dir"; }
trap cleanup EXIT

mkdir -p "$out_dir"
chmod 700 "$out_dir"
out_real=$(cd "$out_dir" && pwd -P)
case "$out_real/" in
  "$root_real/"*) fail "临时签名目录不能放在仓库里" ;;
esac

keystore="$out_dir/keystore.jks"
props="$out_dir/android-signing.properties"
decode_keystore "$keystore"
chmod 600 "$keystore"

{
  printf 'storeFile=%s\n' "$(escape_prop "$keystore")"
  printf 'storePassword=%s\n' "$(escape_prop "$SIGNING_STORE_PASSWORD")"
  printf 'keyAlias=%s\n' "$(escape_prop "$SIGNING_KEY_ALIAS")"
  printf 'keyPassword=%s\n' "$(escape_prop "$SIGNING_KEY_PASSWORD")"
} > "$props"
chmod 600 "$props"

trap - EXIT
printf '%s\n' "$props"
