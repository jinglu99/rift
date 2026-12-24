#!/usr/bin/env bash
# Waits for the CI run of <branch> at <commit> and reports it (decision 0074). Every job must pass except
# e2e-macos: only dev and main run it (decision 0164), and it counts only if GitHub gives it a Mac before the rest
# finish. With RIFT_CI_FULL=1 (the gate into main) e2e-macos is required too; if GitHub cannot get a Mac (queued past
# RIFT_E2E_QUEUE_MINUTES, default 15, or dropped unstarted) it runs on the LAN test Mac's queue instead.
# RIFT_CI_POLL is the seconds between two looks for the run (default 5; a run in progress is looked at every six)
# and RIFT_CI_WAIT how long to keep looking for it (default 300). The tests shorten both.
set -euo pipefail

branch="$1"
tip="$(git rev-parse "${2:-origin/$branch}^{commit}")"
full="${RIFT_CI_FULL:-0}"
limit=$((${RIFT_E2E_QUEUE_MINUTES:-15} * 60))
poll="${RIFT_CI_POLL:-5}"
wait_for="${RIFT_CI_WAIT:-300}"
mac=e2e-macos
# What gh run list is asked for: the first run, its conclusion, and the first run that was not cancelled.
tip_run='.[0].databaseId'
first_conclusion='.[0].conclusion'
kept_run='[.[] | select(.conclusion != "cancelled")][0].databaseId'

# Commits that change only docs and designs start no CI (paths-ignore in ci.yml, decision 0113; keep the two
# lists the same).
docs_only() {
  [ "$(git rev-list --parents -n 1 "$1" | wc -w)" -eq 2 ] &&
    git diff --quiet "$1^" "$1" -- . ':(exclude)docs' ':(exclude)design' ':(exclude,glob)**/*.md'
}

# same_code lists the commits that have the tip's code. GitHub judges a whole push: one that changes code
# anywhere gets a run on its last commit even when that changes only docs, and one that changes only docs gets
# none, so the run that answers may sit on the tip or on any commit under it that changed only docs, down to the
# nearest one that changed code (decision 0127). e2e-ci makes sure its snapshot gets a run of its own and waits
# for exactly that (RIFT_CI_EXACT).
same_code=()
with_the_tip_code() {
  same_code=("$tip")
  local c="$tip"
  [ "${RIFT_CI_EXACT:-0}" = 1 ] && return
  while docs_only "$c"; do
    c="$(git rev-parse -q --verify "$c^" 2>/dev/null)" || break
    same_code+=("$c")
  done
}

# pause waits n polls; the interval may be a fraction of a second, which shell arithmetic cannot multiply.
pause() { sleep "$(awk -v n="$1" -v p="$poll" 'BEGIN { print n * p }')"; }

# newest prints the id of the newest run gh run list finds with the jq expression "$1" and the filters after it.
newest() {
  local keep="$1"
  shift
  gh run list --workflow ci "$@" --limit 5 --json databaseId,conclusion -q "$keep" 2>/dev/null || true
}

# run_on prints the id of the run that answers for commit "$2": on branch "$1" when a name is given, else on any,
# as the same commit on another branch had the same code. A cancelled run has no result, so under the tip only
# one that ended another way counts. The tip's own cancelled run is kept: it means a newer push superseded it.
run_on() {
  local keep="$tip_run"
  [ "$2" = "$tip" ] || keep="$kept_run"
  if [ -n "$1" ]; then
    newest "$keep" --branch "$1" --commit "$2"
  else
    newest "$keep" --commit "$2"
  fi
}

find_run() {
  with_the_tip_code
  run=""
  local c code end
  end=$(($(date +%s) + wait_for))
  while :; do
    for c in "${same_code[@]}"; do
      code="$c"
      run="$(run_on "$branch" "$c")"
      [ -n "$run" ] || run="$(run_on "" "$c")"
      [ -n "$run" ] && break
    done
    [ -n "$run" ] && break
    [ "$(date +%s)" -lt "$end" ] || break
    pause 1
  done
  if [ -z "$run" ]; then
    {
      echo "等了 ${wait_for} 秒还没有等到 $branch（${tip:0:7}）的 CI 运行"
      if [ "$code" != "$tip" ]; then
        echo "它只改了文档和设计稿，不跑 CI；代码和 ${code:0:7} 相同的提交里也没有可以沿用的 CI 运行"
        for c in "${same_code[@]}"; do
          if [ "$c" != "$tip" ] && [ "$(newest "$first_conclusion" --commit "$c")" = cancelled ]; then
            echo "（${c:0:7} 的那一轮被取消过）"
            break
          fi
        done
      fi
      echo "要为它跑一轮：gh workflow run ci.yml --ref $branch"
    } >&2
    exit 1
  fi
  commit="$c"
  if [ "$commit" != "$tip" ]; then
    echo "${tip:0:7} 只改了文档和设计稿，不跑 CI；代码和 ${commit:0:7} 相同，沿用它的 CI 结果"
  fi
  echo "CI：https://github.com/$(gh repo view --json nameWithOwner -q .nameWithOwner)/actions/runs/$run"
}

# A newer push to the branch cancels this run (concurrency in ci.yml); if it builds on the tip, its run
# answers for ours too.
superseded() {
  git fetch -q origin "$branch" 2>/dev/null || return 1
  local head
  head="$(git rev-parse "origin/$branch")"
  [ "$head" != "$tip" ] && git merge-base --is-ancestor "$tip" "$head" || return 1
  echo "$branch 上有更新的提交 ${head:0:7}，旧的这轮已被取消，改等它的 CI"
  tip="$head"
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
  if ! jobs="$(gh run view "$run" --json jobs -q '.jobs[] | "\(.name) \(.status) \(if (.conclusion // "") == "" then "-" else .conclusion end) \(.steps | length)"' 2>/dev/null)"; then
    pause 6
    continue
  fi
  # GitHub ends the jobs of a cancelled run before the run itself says it was cancelled: judged from the same list
  # that says whether the run is done, a run cancelled by a newer push is never taken for one that failed.
  if [ -z "$lan_pid" ] && [ -z "$lan_status" ] &&
    echo "$jobs" | awk '$3 == "cancelled" { c = 1 } END { exit !c }' && superseded; then
    find_run
    start=$(date +%s)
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
  pause 6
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
elif [ "$mac_conclusion" = skipped ]; then
  echo "  开发分支不跑 macOS e2e（推到 dev 后跑）"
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
