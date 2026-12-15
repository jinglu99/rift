#!/bin/bash
# The e2e queue on the LAN test Mac (decision 0074). Installed to ~/rift-e2e/ci/bin by scripts/lan-ci/install.sh.
#   lan-ci.sh submit <commit> <label>   reads `git archive` of the commit on stdin, prints the job id
#   lan-ci.sh status <id>               queued <position> | running | passed | failed | unknown
#   lan-ci.sh log <id>                  the job's output so far
#   lan-ci.sh list                      running and queued jobs, oldest first
#   lan-ci.sh worker                    runs queued jobs one at a time; started by launchd
# Runs under the macOS /bin/bash 3.2.
set -euo pipefail

root="$HOME/rift-e2e/ci"
queue="$root/queue"
jobs="$root/jobs"
work="$root/work"
timeout_s="${RIFT_LAN_CI_TIMEOUT:-2400}"
keep_days=7
mkdir -p "$queue" "$jobs" "$work/desktop"

valid_id() { [[ "$1" =~ ^[0-9]{14}-[0-9a-f]{7,40}-[0-9]+$ ]] || { echo "bad job id: $1" >&2; exit 2; }; }

submit() {
  local commit="$1" label="${2:-}" id tmp
  [[ "$commit" =~ ^[0-9a-f]{7,40}$ ]] || { echo "bad commit: $commit" >&2; exit 2; }
  id="$(date +%Y%m%d%H%M%S)-${commit:0:12}-$$"
  mkdir "$jobs/$id"
  cat >"$jobs/$id/src.tar"
  printf 'commit=%s\nlabel=%s\nsubmitted=%s\n' "$commit" "$label" "$(date '+%F %T')" >"$jobs/$id/info"
  echo queued >"$jobs/$id/status"
  # Atomic: the worker only sees fully written jobs.
  tmp="$queue/.$id"
  : >"$tmp"
  mv "$tmp" "$queue/$id"
  echo "$id"
}

status() {
  local id="$1" s pos
  valid_id "$id"
  [ -f "$jobs/$id/status" ] || { echo unknown; return; }
  s="$(cat "$jobs/$id/status")"
  if [ "$s" = queued ]; then
    pos="$(ls "$queue" | sort | grep -n -x "$id" | cut -d: -f1 || true)"
    echo "queued ${pos:-?}"
  else
    echo "$s"
  fi
}

list() {
  local d
  for d in $(ls "$jobs" | sort); do
    case "$(cat "$jobs/$d/status" 2>/dev/null)" in
    running | queued) echo "$d $(cat "$jobs/$d/status") $(grep '^label=' "$jobs/$d/info" | cut -d= -f2-)" ;;
    esac
  done
}

run_job() {
  local id="$1" dir="$jobs/$1" sum pid deadline code
  echo running >"$dir/status"
  {
    echo "== $(cat "$dir/info" | tr '\n' ' ')"
    echo "== started $(date '+%F %T')"
  } >"$dir/log"
  # Keep desktop/node_modules between jobs; everything else is exactly this commit.
  find "$work" -mindepth 1 -maxdepth 1 ! -name desktop -exec rm -rf {} +
  find "$work/desktop" -mindepth 1 -maxdepth 1 ! -name node_modules -exec rm -rf {} +
  tar -x -C "$work" -f "$dir/src.tar"
  rm -f "$dir/src.tar"
  # Job control gives the run its own process group, so a timeout can stop all of it.
  set -m
  (
    set -e
    export PATH="$HOME/rift-e2e/tools/go/bin:$HOME/rift-e2e/tools/node/bin:/usr/bin:/bin:/usr/sbin:/sbin"
    cd "$work"
    sum="$(shasum desktop/package-lock.json | cut -d' ' -f1)"
    if [ ! -d desktop/node_modules/.bin ] || [ "$(cat desktop/node_modules/.lock-sum 2>/dev/null)" != "$sum" ]; then
      make setup-desktop
      echo "$sum" >desktop/node_modules/.lock-sum
    fi
    exec make e2e
  ) >>"$dir/log" 2>&1 &
  pid=$!
  set +m
  deadline=$(($(date +%s) + timeout_s))
  while kill -0 "$pid" 2>/dev/null; do
    if [ "$(date +%s)" -ge "$deadline" ]; then
      echo "== timed out after ${timeout_s}s" >>"$dir/log"
      kill -TERM -- "-$pid" 2>/dev/null || true
      sleep 5
      kill -KILL -- "-$pid" 2>/dev/null || true
      break
    fi
    sleep 5
  done
  code=0
  wait "$pid" || code=$?
  # A crashed run can leave the packaged app or riftd behind; they would steal the next run's ports and windows.
  pkill -f "$work/desktop/out/" 2>/dev/null || true
  pkill -f "$work/bin/" 2>/dev/null || true
  echo "== finished $(date '+%F %T') exit=$code" >>"$dir/log"
  echo "$code" >"$dir/exit"
  if [ "$code" = 0 ]; then echo passed >"$dir/status"; else echo failed >"$dir/status"; fi
}

worker() {
  local id d
  # A job left "running" by a crash or reboot is marked failed rather than run twice.
  for d in $(ls "$jobs"); do
    if [ "$(cat "$jobs/$d/status" 2>/dev/null)" = running ]; then
      echo "== worker restarted while running" >>"$jobs/$d/log"
      echo failed >"$jobs/$d/status"
    fi
  done
  while :; do
    find "$jobs" -mindepth 1 -maxdepth 1 -type d -mtime +"$keep_days" -exec rm -rf {} + 2>/dev/null || true
    id="$(ls "$queue" | sort | head -1)"
    if [ -z "$id" ]; then
      sleep 5
      continue
    fi
    rm -f "$queue/$id"
    run_job "$id" || echo failed >"$jobs/$id/status"
  done
}

case "${1:-}" in
submit) submit "${2:-}" "${3:-}" ;;
status) status "${2:-}" ;;
log)
  valid_id "${2:-}"
  cat "$jobs/$2/log" 2>/dev/null || true
  ;;
list) list ;;
worker) worker ;;
*)
  echo "usage: lan-ci.sh submit|status|log|list|worker" >&2
  exit 2
  ;;
esac
