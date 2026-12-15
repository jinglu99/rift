#!/bin/sh
# Builds bin/rift-<version>-macos-arm64.zip: the desktop app with an arm64 riftd inside, ad-hoc signed after
# packaging (the packager's own signature no longer matches Info.plist), since Apple silicon refuses unsigned
# code. codesign does it on macOS, rcodesign elsewhere (decision 0075).
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
version=$(cat "$root/VERSION")
cd "$root"
GOOS=darwin GOARCH=arm64 make desktop-riftd
cd desktop
npx electron-forge package --platform darwin --arch arm64
out="$root/desktop/out/Rift-darwin-arm64"
zip="$root/bin/rift-$version-macos-arm64.zip"
rm -f "$zip"
if [ "$(uname)" = Darwin ]; then
  codesign --force --deep --sign - "$out/Rift.app"
  ditto -c -k --keepParent "$out/Rift.app" "$zip"
else
  command -v rcodesign >/dev/null || { echo "缺少 rcodesign（https://github.com/indygreg/apple-platform-rs）" >&2; exit 1; }
  rcodesign sign "$out/Rift.app"
  # -y keeps the framework symlinks; replacing them with copies breaks the signature.
  (cd "$out" && zip -qry "$zip" Rift.app)
fi
ls -l "$zip"
