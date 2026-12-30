package policy

import (
	"testing"

	"rift/internal/protocol"
)

func TestCommandsThatOnlyWait(t *testing.T) {
	for cmd, kind := range map[string]protocol.WaitKind{
		"sleep 300":                          protocol.WaitCommand,
		"gh run watch 123 --exit-status":     protocol.WaitChecks,
		"gh run watch 123 2>&1 | tail -5":    protocol.WaitChecks,
		"make ci-watch BRANCH=dev FULL=1":    protocol.WaitChecks,
		"scripts/ci-watch.sh feat/x HEAD":    protocol.WaitChecks,
		"bash scripts/ci-watch.sh feat/x":    protocol.WaitChecks,
		"timeout 550 gh pr checks 7 --watch": protocol.WaitChecks,
		"cd /w/rift && git fetch -q origin && make ci-watch > /tmp/ci.log 2>&1; tail -20 /tmp/ci.log":                                                                                          protocol.WaitChecks,
		`until [ "$(gh run view 9 --json status -q .status)" = completed ]; do sleep 20; done; gh run view 9 --json conclusion`:                                                                protocol.WaitChecks,
		"for i in $(seq 1 50); do s=$(gh run view $R --json status,conclusion -q '.status+\" \"+.conclusion'); echo \"$i $s\"; case_=1; [ \"$s\" = done ] && break; sleep 10; done":            protocol.WaitChecks,
		"while :; do\n  # how far is it\n  s=$(gh api repos/o/r/actions/runs/9 --jq .status)\n  if [ \"$s\" = completed ]; then break; fi\n  i=$((i+1)); sleep 15\ndone\ngh run view 9 | head": protocol.WaitChecks,
		"for ((i=0;i<60;i++)); do curl -fsS http://127.0.0.1:8080/health >/dev/null && break; sleep 5; done":                                                                                   protocol.WaitCommand,
		"while kill -0 4321 2>/dev/null; do sleep 5; done; tail -40 /tmp/out.log":                                                                                                              protocol.WaitCommand,
		"while pgrep -f 'go test' >/dev/null; do sleep 3; done":                                                                                                                                protocol.WaitCommand,
		"gh run list | awk '{print $1}' | head -3":             protocol.WaitChecks,
		"until grep -q done /tmp/x.log; do sleep 2; done":      protocol.WaitCommand,
		"curl -s -o /dev/null -w '%{http_code}' https://x.dev": protocol.WaitCommand,
	} {
		if k, only := Waits(cmd); !only || k != kind {
			t.Errorf("%q: %q, only %v; want %q", cmd, k, only, kind)
		}
	}
}

func TestCommandsThatDoMoreThanWait(t *testing.T) {
	for cmd, kind := range map[string]protocol.WaitKind{
		"":                                  protocol.WaitCommand,
		"git push origin HEAD:feat/x":       protocol.WaitCommand,
		"git push -q && make ci-watch":      protocol.WaitChecks,
		"make ci-watch && git push":         protocol.WaitChecks,
		"gh run watch 9 && gh pr merge 7":   protocol.WaitChecks,
		"gh run watch 9; rm -rf out":        protocol.WaitChecks,
		"gh run watch 9 > ci.log":           protocol.WaitChecks,
		"gh run rerun 9":                    protocol.WaitCommand,
		"gh run download 9":                 protocol.WaitCommand,
		"gh release create v1":              protocol.WaitCommand,
		"gh api -X POST repos/o/r/issues":   protocol.WaitCommand,
		"gh api repos/o/r/issues -f a=b":    protocol.WaitCommand,
		"gh api repos/o/r/issues -XDELETE":  protocol.WaitCommand,
		"make e2e-ci":                       protocol.WaitChecks,
		"make ci-watch release":             protocol.WaitCommand,
		"make":                              protocol.WaitCommand,
		"make dev-riftd":                    protocol.WaitCommand,
		"make check":                        protocol.WaitTests,
		"go test ./internal/...":            protocol.WaitTests,
		"cd mobile && npx jest -w 1":        protocol.WaitTests,
		"npm run test:unit -- --run":        protocol.WaitTests,
		"go build ./... && go test ./...":   protocol.WaitCommand,
		"make dist":                         protocol.WaitBuild,
		"npm run build":                     protocol.WaitBuild,
		"npm ci":                            protocol.WaitCommand,
		"npm install":                       protocol.WaitCommand,
		"brew install jq":                   protocol.WaitCommand,
		"sqlite3 a.db 'alter table x'":      protocol.WaitCommand,
		"sed -i s/a/b/ x.go":                protocol.WaitCommand,
		"sleep 60 && python3 fix.py":        protocol.WaitCommand,
		"python3 - <<'E'\nsleep\nE":         protocol.WaitCommand,
		"ssh mac 'sleep 60'":                protocol.WaitCommand,
		"while true; do ./deploy; done":     protocol.WaitCommand,
		"echo $(rm x); sleep 60":            protocol.WaitCommand,
		"echo `rm x`; sleep 60":             protocol.WaitCommand,
		"echo \"$(git push)\"; sleep 60":    protocol.WaitCommand,
		"sleep 60 & rm x":                   protocol.WaitCommand,
		"trap 'rm -rf x' EXIT; sleep 60":    protocol.WaitCommand,
		"sleep 60; eval \"$X\"":             protocol.WaitCommand,
		"sleep 60; $CMD":                    protocol.WaitCommand,
		"cat a > /tmp/../etc/x":             protocol.WaitCommand,
		"curl -X POST https://x.dev":        protocol.WaitCommand,
		"curl -sd a=b https://x.dev":        protocol.WaitCommand,
		"curl --data=a https://x.dev":       protocol.WaitCommand,
		"curl -fsSLO https://x.dev/a.tgz":   protocol.WaitCommand,
		"curl -fsSLo a.tgz https://x.dev/a": protocol.WaitCommand,
		"sleep 9; awk '{print > \"x\"}' a":  protocol.WaitCommand,
		"kill 4321":                         protocol.WaitCommand,
		"git branch -D old; sleep 60":       protocol.WaitCommand,
		"git rebase origin/dev":             protocol.WaitCommand,
		"find . -name x -delete":            protocol.WaitCommand,
	} {
		if k, only := Waits(cmd); only || k != kind {
			t.Errorf("%q: %q, only %v; want %q and not only", cmd, k, only, kind)
		}
	}
}
