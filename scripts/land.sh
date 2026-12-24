#!/usr/bin/env bash
# Pushes this branch to dev after make e2e-ci passed on its change, rebasing onto a dev that has moved as often as it
# takes (decisions 0091, 0164). A rebase without conflicts needs no new CI run: the one dev gets for the push covers
# it. On anything that needs a person it stops, with the branch as it was.
# RIFT_LAND_FIX=1 pushes although the last CI on dev failed, for the change that fixes it.
set -euo pipefail

here="$(dirname "$0")"

stop() {
  printf '%s\n' "$@" >&2
  exit 1
}

passed_ci() {
  local change passed
  change="$("$here/ci-change.sh" HEAD)" || exit 1
  [ -n "$change" ] || return 0
  passed="$(git rev-parse --git-common-dir)/rift-ci-passed"
  [ -f "$passed" ] && grep -qxF "$change" "$passed"
}

# e2e-macos counts only if it got a machine (decision 0074).
check_dev() {
  local run jobs failed
  run="$(gh run list --workflow ci --branch dev --limit 1 --json databaseId -q '.[0].databaseId')"
  [ -n "$run" ] || return 0
  jobs="$(gh run view "$run" --json jobs -q '.jobs[] | "\(.name) \(.status) \(if (.conclusion // "") == "" then "-" else .conclusion end) \(.steps | length)"')"
  failed="$(echo "$jobs" | awk '$2 == "completed" && $3 != "success" && $3 != "skipped" && !($1 == "e2e-macos" && $4 == 0) { printf "%s%s", sep, $1; sep = "、" }')"
  [ -z "$failed" ] || stop "dev 上最近一轮 CI 没通过（失败：$failed），修好前先不往 dev 推。详情：gh run view $run" \
    "这次推送就是修它的话用 make land FIX=1"
}

git diff --quiet HEAD || stop "有没提交的改动，先提交再推"
git fetch -q origin +refs/heads/dev:refs/remotes/origin/dev
if ! passed_ci; then
  stop "这份改动还没有通过 CI（没跑过，或者跑完以后又改了），先跑 make e2e-ci"
fi

while :; do
  [ "${RIFT_LAND_FIX:-0}" = 1 ] || check_dev
  if ! git merge-base --is-ancestor origin/dev HEAD; then
    echo "dev 上有 $(git rev-list --count HEAD..origin/dev) 个新提交，变基到 origin/dev…"
    if ! git rebase -q origin/dev; then
      conflicts="$(git diff --name-only --diff-filter=U | sed 's/^/  /')"
      git rebase --abort
      stop "变基有冲突，已退回变基前的状态：" "$conflicts" \
        "用 git rebase origin/dev 解完冲突再 make land；代码因此变了的话它会让你先重跑 make e2e-ci"
    fi
  fi
  tip="$(git rev-parse origin/dev)"
  [ "$(git rev-parse HEAD)" != "$tip" ] || stop "没有要推的提交：当前提交已经在 dev 上"
  git push -q origin HEAD:refs/heads/dev && break
  # Refused because dev moved again: go round once more. Any other failure would only repeat itself.
  git fetch -q origin +refs/heads/dev:refs/remotes/origin/dev
  [ "$(git rev-parse origin/dev)" != "$tip" ] || stop "推送失败，dev 没有变化，原因见上面 git 的输出"
done
echo "已推到 dev：$(git log --oneline -1)"
echo "接着等 dev 上的 CI：make ci-watch BRANCH=dev"
