#!/usr/bin/env bash
# Waits for the CI run of <branch> at <commit> and reports it (decision 0074). Every job must pass except
# e2e-macos: it counts only if GitHub gives it a Mac before the rest finish. With RIFT_CI_FULL=1 (the gate
# into main) e2e-macos is required too; if GitHub cannot get a Mac (queued past RIFT_E2E_QUEUE_MINUTES,
# default 15, or dropped unstarted) it runs on the LAN test Mac's queue instead.
set -euo pipefail

branch="$1"
commit="$(git rev-parse "${2:-origin/$branch}^{commit}")"
full="${RIFT_CI_FULL:-0}"
limit=$((${RIFT_E2E_QUEUE_MINUTES:-15} * 60))
mac=e2e-macos

# Commits that change only docs and designs start no CI (paths-ignore in ci.yml, decision 0113; keep the two
# lists the same). Such a commit has the code of its nearest ancestor that changed code, so that run answers.
docs_only() {
  [ "$(git rev-list --parents -n 1 "$1" | wc -w)" -eq 2 ] &&
    git diff --quiet "$1^" "$1" -- . ':(exclude)docs' ':(exclude).artideck' ':(exclude,glob)**/*.md'
}

code_commit() {
  # e2e-ci makes sure its snapshot gets a run of its own.
  [ "${RIFT_CI_EXACT:-0}" = 1 ] && return
  local c="$commit"
  while docs_only "$c"; do c="$(git rev-parse "$c^")"; done
  if [ "$c" != "$commit" ]; then
    echo "${commit:0:7} 只改了文档和设计稿，不跑 CI；代码和 ${c:0:7} 相同，沿用它的 CI 结果"
    commit="$c"
  fi
}

find_run() {
  code_commit
  run=""
  for _ in $(seq 1 60); do
    run="$(gh run list --workflow ci --branch "$branch" --commit "$commit" --limit 1 --json databaseId -q '.[0].databaseId' 2>/dev/null || true)"
    # The code commit's run may be on another branch (dev, or the branch a snapshot of e2e-ci was cut from).
    [ -n "$run" ] || run="$(gh run list --workflow ci --commit "$commit" --limit 1 --json databaseId -q '.[0].databaseId' 2>/dev/null || true)"
    [ -n "$run" ] && break
    sleep 5
  done
  [ -n "$run" ] || { echo "5 分钟内没有等到 $branch（$commit）的 CI 运行" >&2; exit 1; }
  echo "CI：https://github.com/$(gh repo view --json nameWithOwner -q .nameWithOwner)/actions/runs/$run"
}

# A newer push to the branch cancels this run (concurrency in ci.yml); if it builds on our commit, its run
# answers for ours too.
superseded() {
  git fetch -q origin "$branch" 2>/dev/null || return 1
  local head
  head="$(git rev-parse "origin/$branch")"
  [ "$head" != "$commit" ] && git merge-base --is-ancestor "$commit" "$head" || return 1
  echo "$branch 上有更新的提交 ${head:0:7}，旧的这轮已被取消，改等它的 CI"
  commit="$head"
}

find_run

start=$(date +%s)
lan_log="$(mktemp)"
lan_pid=""
lan_status=""
mac_skipped=""
jobs=""
while :; do
  # name status conclusion steps; gh errors (network) are retried on the next round.
  if [ -z "$lan_pid" ] && [ -z "$lan_status" ] &&
    [ "$(gh run view "$run" --json conclusion -q .conclusion 2>/dev/null || true)" = cancelled ] && superseded; then
    find_run
    start=$(date +%s)
    continue
  fi
  if ! jobs="$(gh run view "$run" --json jobs -q '.jobs[] | "\(.name) \(.status) \(if (.conclusion // "") == "" then "-" else .conclusion end) \(.steps | length)"' 2>/dev/null)"; then
    sleep 30
    continue
  fi
  read -r _ mac_status mac_conclusion mac_steps <<<"$(echo "$jobs" | awk -v m="$mac" '$1 == m')" || true
  never_ran=""
  [ "$mac_status" = completed ] && [ "$mac_steps" = 0 ] && never_ran=1
  if [ "$full" = 1 ] && [ -z "$lan_pid" ] && [ -z "$lan_status" ]; then
    waited=$(($(date +%s) - start))
    if { [ "$mac_status" = queued ] && [ "$waited" -ge "$limit" ]; } || [ -n "$never_ran" ]; then
      echo "GitHub 没分到 macOS 机器（$mac：$mac_status/$mac_conclusion，已等 $((waited / 60)) 分钟），改在局域网测试 Mac 上跑 e2e…"
      "$(dirname "$0")/e2e-lan.sh" "$commit" >"$lan_log" 2>&1 &
      lan_pid=$!
    fi
  fi
  if [ -n "$lan_pid" ] && ! kill -0 "$lan_pid" 2>/dev/null; then
    lan_status=0
    wait "$lan_pid" || lan_status=$?
    lan_pid=""
    echo "测试 Mac 上的 e2e 结束，退出码 $lan_status"
  fi
  pending=$(echo "$jobs" | awk -v m="$mac" '$1 != m && $2 != "completed"' | wc -l | tr -d ' ')
  if [ "$pending" = 0 ]; then
    if [ "$full" = 1 ]; then
      [ "$mac_status" = completed ] && [ -z "$never_ran" ] && break
      # GitHub may keep the job queued for hours; the LAN result is enough.
      if [ -n "$lan_status" ]; then
        [ "$mac_status" != completed ] && gh run cancel "$run" >/dev/null 2>&1 || true
        break
      fi
    else
      [ "$mac_status" = completed ] && { [ -n "$never_ran" ] && mac_skipped=1; break; }
      # A Mac that has started is worth waiting for; one still queued does not hold the branch up.
      [ "$mac_status" = queued ] && { mac_skipped=1; break; }
    fi
  fi
  sleep 30
done

echo "$jobs" | awk '{ printf "  %-10s %s\n", $1, ($3 == "-" ? $2 : $3) }'
failed=0
for name in $(echo "$jobs" | awk -v m="$mac" '$1 != m && $3 != "success" { print $1 }'); do
  echo "失败：$name"
  failed=1
done
if [ -n "$lan_status" ]; then
  tail -40 "$lan_log"
  echo "  macOS e2e 由局域网测试 Mac 代跑：$([ "$lan_status" = 0 ] && echo 通过 || echo 失败)"
  [ "$lan_status" = 0 ] || failed=1
elif [ -n "$mac_skipped" ]; then
  echo "  macOS e2e 没分到机器，未跑（不阻塞；进 main 前用 make ci-watch BRANCH=dev FULL=1 补跑）"
elif [ "$mac_conclusion" != success ]; then
  echo "失败：$mac（$mac_conclusion）"
  failed=1
fi
rm -f "$lan_log"
if [ "$failed" -ne 0 ]; then
  gh run view "$run" --log-failed 2>/dev/null | tail -200 || true
fi
exit "$failed"
