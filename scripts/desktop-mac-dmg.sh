#!/bin/sh
# Puts the app make desktop-mac-zip has just built into bin/rift-<version>-macos-arm64.dmg, for people to download; installed
# apps update from the zip (decision 0197). Only on macOS: hdiutil exists nowhere else.
set -eu
[ "$(uname)" = Darwin ] || { echo "dmg 只能在 Mac 上打" >&2; exit 1; }
root=$(cd "$(dirname "$0")/.." && pwd)
app="$root/desktop/out/Rift-darwin-arm64/Rift.app"
dmg="$root/bin/rift-$(cat "$root/VERSION")-macos-arm64.dmg"
tmp=$(mktemp -d)
mounted=
trap '[ -z "$mounted" ] || hdiutil detach "$tmp/mnt" -force -quiet || true; rm -rf "$tmp"' EXIT
mkdir -p "$tmp/disk" "$tmp/mnt"
ditto "$app" "$tmp/disk/Rift.app"
ln -s /Applications "$tmp/disk/Applications"
rm -f "$dmg"
# hdiutil now and then fails with "Resource busy" while the system still scans the files just copied.
n=1
until hdiutil create -volname Rift -srcfolder "$tmp/disk" -fs HFS+ -format UDZO -ov "$dmg"; do
  [ "$n" -lt 3 ] || { echo "没能打出 dmg" >&2; exit 1; }
  n=$((n + 1))
  sleep 5
done
hdiutil attach "$dmg" -readonly -nobrowse -noautoopen -mountpoint "$tmp/mnt" -quiet
mounted=1
codesign --verify --deep --strict "$tmp/mnt/Rift.app"
[ "$(readlink "$tmp/mnt/Applications")" = /Applications ]
ls -l "$dmg"
