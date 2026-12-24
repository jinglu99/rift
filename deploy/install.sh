#!/bin/sh
# Installs riftd: download, verify against SHA256SUMS, log in (with --login), run it as a background service.
# Usage: curl -fsSL <release>/install.sh | sh -s -- [--login '<server url>#<login code>'] [--name <device name>]
set -eu

# make release pins this to the release the script ships in.
RIFT_VERSION=latest
# "test" in the scripts of test packages: that edition is installed beside the release one (decision 0156).
RIFT_VARIANT=

login=""
name=""
while [ $# -gt 0 ]; do
	case "$1" in
	--login) login="${2:-}"; shift 2 ;;
	--name) name="${2:-}"; shift 2 ;;
	*) echo "不认识的参数：$1" >&2; exit 2 ;;
	esac
done

fail() { echo "安装失败：$*" >&2; exit 1; }

case "$RIFT_VARIANT" in
"") cmd=riftd data=.rift ;;
test) cmd=riftd-test data=.rift-test ;;
*) fail "未知的版本 $RIFT_VARIANT" ;;
esac

case "$(uname -s)" in
Linux) os=linux ;;
Darwin) os=darwin ;;
*) fail "暂不支持这个系统（$(uname -s)），目前支持 Linux 和 macOS" ;;
esac
case "$(uname -m)" in
x86_64 | amd64) arch=amd64 ;;
aarch64 | arm64) arch=arm64 ;;
*) fail "暂不支持这种处理器（$(uname -m)）" ;;
esac
asset="riftd-$os-$arch"
case "$asset" in
riftd-linux-amd64 | riftd-linux-arm64 | riftd-darwin-arm64) ;;
*) fail "暂不提供 $os/$arch 的 riftd" ;;
esac

if [ "$(id -u)" = 0 ]; then
	echo "提示：建议用普通用户安装，Agent 会以这个用户的权限运行。" >&2
fi
command -v curl >/dev/null 2>&1 || fail "需要 curl"

if [ -n "${RIFT_DOWNLOAD_URL:-}" ]; then
	base="$RIFT_DOWNLOAD_URL"
elif [ "$RIFT_VERSION" = latest ]; then
	base="https://github.com/jinglu99/rift/releases/latest/download"
else
	base="https://github.com/jinglu99/rift/releases/download/$RIFT_VERSION"
fi

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
echo "下载 $asset …"
curl -fsSL "$base/$asset" -o "$tmp/riftd" || fail "下载 $asset 失败"
curl -fsSL "$base/SHA256SUMS" -o "$tmp/SHA256SUMS" || fail "下载 SHA256SUMS 失败"

want="$(awk -v f="$asset" '$2 == f { print $1 }' "$tmp/SHA256SUMS")"
if command -v sha256sum >/dev/null 2>&1; then
	got="$(sha256sum "$tmp/riftd" | awk '{ print $1 }')"
else
	got="$(shasum -a 256 "$tmp/riftd" | awk '{ print $1 }')"
fi
[ -n "$want" ] && [ "$want" = "$got" ] || fail "$asset 校验不通过，可能下载不完整，请重试"

dir="${RIFT_INSTALL_DIR:-$HOME/.local/bin}"
mkdir -p "$dir"
chmod 755 "$tmp/riftd"
mv "$tmp/riftd" "$dir/$cmd"
echo "已安装 $dir/$cmd（$("$dir/$cmd" version)）"

if [ -n "$login" ]; then
	if [ -n "$name" ]; then
		"$dir/$cmd" login "$login" --name "$name"
	else
		"$dir/$cmd" login "$login"
	fi
elif [ ! -f "$HOME/$data/account.json" ]; then
	echo "这台设备还没有登录 Rift：在桌面端“我的设备”里点“添加服务器”拿到安装命令，再到这里运行；也可以运行 $cmd login <服务端地址> 登录。"
	exit 0
fi

if [ -z "${RIFT_NO_SERVICE:-}" ]; then
	if [ -n "$name" ]; then
		"$dir/$cmd" service install --name "$name"
	else
		"$dir/$cmd" service install
	fi
fi

case ":$PATH:" in
*":$dir:"*) ;;
*) echo "提示：$dir 不在 PATH 里，可以把它加进 shell 配置文件，之后就能直接运行 $cmd。" ;;
esac
