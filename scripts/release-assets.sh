#!/bin/sh
# Collects bin/<os>-<arch>/ into the flat file set uploaded to a GitHub Release (decision 0020).
set -eu
version="$1"
# The release install.sh downloads from; dev test builds pass their pre-release tag (decision 0075).
tag="${2:-v$version}"
out=bin/release
rm -rf "$out"
mkdir -p "$out"
for d in bin/*-*/; do
	platform="$(basename "$d")"
	[ "$platform" = release ] && continue
	for b in riftd rift-server; do
		# A cgo build links glibc and the runner's C code, which crashes on older CPUs and distros (decision 0008).
		go version -m "$d$b" | grep -q 'CGO_ENABLED=0' || { echo "$d$b 是开了 cgo 编译的，发布的二进制必须 CGO_ENABLED=0" >&2; exit 1; }
		cp "$d$b" "$out/$b-$platform"
	done
done
sed -e "s/^RIFT_VERSION=latest$/RIFT_VERSION=$tag/" -e "s/^RIFT_VARIANT=$/RIFT_VARIANT=${RIFT_APP_VARIANT:-}/" deploy/install.sh >"$out/install.sh"
grep -q "^RIFT_VARIANT=${RIFT_APP_VARIANT:-}$" "$out/install.sh" || { echo "install.sh 里没找到 RIFT_VARIANT=" >&2; exit 1; }
grep -q "^RIFT_VERSION=$tag$" "$out/install.sh" || { echo "install.sh 里没找到 RIFT_VERSION=latest" >&2; exit 1; }
cd "$out"
if command -v sha256sum >/dev/null 2>&1; then
	sha256sum riftd-* rift-server-* install.sh >SHA256SUMS
else
	shasum -a 256 riftd-* rift-server-* install.sh >SHA256SUMS
fi
ls -1
