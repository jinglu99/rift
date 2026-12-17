#!/usr/bin/env bash
# Runs CI (check + e2e) on GitHub Actions for the working tree as it is now, uncommitted changes included
# (decision 0068). The snapshot commit is built with a throwaway index, so the branch, index and stash stay
# untouched; it goes to a temporary branch that is deleted when the run ends.
set -euo pipefail

command -v gh >/dev/null || { echo "需要 GitHub CLI（gh）并已登录" >&2; exit 1; }

# A run on a base dev has moved past has to be redone after rebasing anyway (decision 0091). Only check, never
# rebase here: the snapshot carries uncommitted changes, and a rebase could lose them or stop on conflicts.
if [ "${RIFT_CI_STALE:-0}" != 1 ]; then
  git fetch -q origin +refs/heads/dev:refs/remotes/origin/dev
  behind="$(git rev-list --count HEAD..origin/dev)"
  if [ "$behind" -gt 0 ]; then
    {
      echo "dev 上有 $behind 个新提交，先变基到 origin/dev 再跑（git rebase origin/dev）："
      git log --oneline HEAD..origin/dev | sed 's/^/  /'
      echo "确实要在旧基线上跑（如排查旧提交）时用 make e2e-ci STALE=1"
    } >&2
    exit 1
  fi
fi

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

# A snapshot whose own change is docs only (or nothing) starts no push run (paths-ignore, decision 0113), yet
# the commits under it are what this run is for: start it by hand. Keep the list the same as ci.yml.
if git diff --quiet "$base" "$commit" -- . ':(exclude)docs' ':(exclude).artideck' ':(exclude,glob)**/*.md'; then
  gh workflow run ci.yml --ref "$ref" >/dev/null
  echo "快照本身只改了文档，已手动触发 CI"
fi

RIFT_CI_EXACT=1 "$(dirname "$0")/ci-watch.sh" "$ref" "$commit"
