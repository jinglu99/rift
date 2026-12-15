#!/usr/bin/env bash
# Queues e2e for one commit on the LAN test Mac and waits for the result (decision 0074); jobs run one
# at a time in submission order. `e2e-lan.sh --wait <id>` follows a job submitted earlier.
# Install the queue first with `make lan-ci-install`.
set -euo pipefail

host="${RIFT_E2E_HOST:-jinglu@192.168.2.6}"
key="${RIFT_E2E_KEY:-$HOME/.ssh/id_rsa}"
ssh_cmd=(ssh -i "$key" -o IdentitiesOnly=yes -o BatchMode=yes -o ConnectTimeout=10 "$host")
ci='~/rift-e2e/ci/bin/lan-ci.sh'

if [ "${1:-}" = --wait ]; then
  id="$2"
else
  commit="$(git rev-parse "${1:-HEAD}^{commit}")"
  label="$(git rev-parse --abbrev-ref HEAD) $(git log -1 --format=%s "$commit" | cut -c1-60 | tr -cd '[:alnum:][:space:]._:()/-')"
  id="$(git archive "$commit" | "${ssh_cmd[@]}" "$ci submit $commit '$label'")"
  echo "已提交到测试 Mac 的 e2e 队列：$id（$commit）"
fi

last=""
while :; do
  # Network hiccups are retried; the job keeps running on the Mac either way.
  s="$("${ssh_cmd[@]}" "$ci status $id" 2>/dev/null || echo "?")"
  case "$s" in
  passed | failed) break ;;
  unknown)
    echo "测试 Mac 上没有任务 $id" >&2
    exit 1
    ;;
  esac
  if [ "$s" != "$last" ] && [ "$s" != "?" ]; then
    case "$s" in
    "queued 1") echo "排在第 1 位，等当前任务跑完…" ;;
    queued*) echo "排队中：第 ${s#queued } 位" ;;
    running) echo "测试 Mac 正在跑 e2e…" ;;
    esac
    last="$s"
  fi
  sleep 15
done

"${ssh_cmd[@]}" "$ci log $id" | tail -60
echo "测试 Mac 上的 e2e：$([ "$s" = passed ] && echo 通过 || echo 失败)（任务 $id）"
[ "$s" = passed ]
