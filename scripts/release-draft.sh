#!/bin/sh
# release-draft.sh check <tag>: fails unless docs/releases/<tag>.md says what is new and what is fixed (decision 0195).
# release-draft.sh create|upload <tag> <file>...: puts files on the tag's draft GitHub Release, for release.yml.
# create starts over with a fresh draft, so running a failed job again leaves no half-uploaded or second one.
# Neither touches a release that is already public: people are downloading it, and installed apps trust its manifest.
set -eu
what="$1" tag="$2"
shift 2
notes="docs/releases/$tag.md"
check() {
	[ -f "$notes" ] || { echo "缺少发版说明 $notes" >&2; exit 1; }
	for h in 新增功能 修复的问题; do
		awk -v h="## $h" '/^## / { in_section = ($0 == h); next } in_section && NF { found = 1 } END { exit !found }' "$notes" ||
			{ echo "$notes 里要有“## $h”一节并写上内容，没有就写“无”" >&2; exit 1; }
	done
}
draft() { gh release view "$tag" --json isDraft --jq .isDraft 2>/dev/null; }
public() { echo "$tag 已经公开，不再改动它；要发新的内容请升版本号" >&2; exit 1; }
case "$what" in
check)
	check
	;;
create)
	check
	while state=$(draft); do
		[ "$state" = true ] || public
		gh release delete "$tag" --yes
		sleep "${RIFT_RELEASE_WAIT:-3}"
	done
	gh release create "$tag" "$@" --draft --title "$tag" --notes-file "$notes" --generate-notes
	;;
upload)
	state=$(draft) || { echo "找不到 $tag 的草稿" >&2; exit 1; }
	[ "$state" = true ] || public
	gh release upload "$tag" "$@" --clobber
	;;
*)
	echo "用法：release-draft.sh check <标签>，或 create|upload <标签> <文件>..." >&2
	exit 2
	;;
esac
