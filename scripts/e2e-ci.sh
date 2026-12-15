#!/usr/bin/env bash
# Runs CI (check + e2e) on GitHub Actions for the working tree as it is now, uncommitted changes included
# (decision 0068). The snapshot commit is built with a throwaway index, so the branch, index and stash stay
# untouched; it goes to a temporary branch that is deleted when the run ends.
set -euo pipefail

command -v gh >/dev/null || { echo "需要 GitHub CLI（gh）并已登录" >&2; exit 1; }

base="$(git rev-parse HEAD)"
name="$(git rev-parse --abbrev-ref HEAD | tr '/' '-')"
ref="ci-e2e/${name}-$(date +%Y%m%d%H%M%S)"

# The repo is public: show which untracked files the snapshot will publish.
untracked="$(git ls-files --others --exclude-standard)"
if [ -n "$untracked" ]; then
  echo "快照会包含以下未跟踪文件（仓库公开）："
  echo "$untracked" | sed 's/^/  /'
fi

index="$(mktemp)"
trap 'rm -f "$index"' EXIT
GIT_INDEX_FILE="$index" git read-tree HEAD
GIT_INDEX_FILE="$index" git add -A
tree="$(GIT_INDEX_FILE="$index" git write-tree)"
commit="$(git commit-tree "$tree" -p "$base" -m "ci: snapshot of $name for e2e")"

git push -q origin "$commit:refs/heads/$ref"
trap 'rm -f "$index"; git push -q origin --delete "$ref" || true' EXIT
echo "已推送 $ref（$commit），等待 CI 开始…"

"$(dirname "$0")/ci-watch.sh" "$ref" "$commit"
