package policy

import (
	"os"
	"path/filepath"
	"testing"

	"rift/internal/protocol"
)

// scripts is a folder with some a task may have written for itself.
func scripts(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{
		"wait4.sh": `#!/bin/bash
# wait4.sh <run> : until something in the run changes
st(){ gh run view "$1" --json status,conclusion,jobs --jq '.status+"/"+.conclusion+" "+([.jobs[]|.name[0:12]+":"+(.conclusion//"")+.status]|join(" "))'; }
a=$(st "$1"); for n in $(seq 36); do b=$(st "$1"); [ "$a" = "$b" ] || break; sleep 15; done; echo "$b"
`,
		"gh.sh":    "set -e\ngit push -q origin HEAD:refs/heads/tmp/x\nR=$(gh run list -L 1)\ngh run watch $R\n",
		"clean.sh": "clean() { rm -rf \"$1\"; }\nsleep 5\nclean out\n",
		"again.sh": "sleep 5; ./again.sh\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestCommandsThatOnlyWait(t *testing.T) {
	dir := scripts(t)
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
		// As tasks have written them.
		`R=$(gh run list --branch fix/x --json databaseId --jq '.[0].databaseId'); gh run watch $R --interval 20 >/dev/null 2>&1; gh run view $R --json jobs,url --jq '.url,(.jobs[]|[.name,.conclusion]|@tsv)'`:                                                                                                     protocol.WaitChecks,
		`for i in $(seq 1 18); do s=$(gh run view 5 --json jobs --jq '.jobs[]|select(.name=="go")|.status+" "+(.conclusion//"")'); case "$s" in completed*) break;; esac; sleep 30; done; gh run view 5 --log-failed 2>/dev/null | grep -E "FAIL|_test.go:[0-9]+|panic" | cut -c1-400 | head -60`:                    protocol.WaitChecks,
		"while sleep 9; do case \"$(gh run view 5)\" in\n done|over) break ;;\n fail*) echo no; exit 1 ;;\n *) echo \"still\" ;;\nesac; done":                                                                                                                                                                        protocol.WaitChecks,
		`for i in $(seq 29); do s=$(for b in new old; do R=$(gh run list --branch tmp/$b -L 1 --json databaseId -q '.[0].databaseId'); gh run view $R --json jobs -q '.jobs[]|"'$b' "+.name'; done); echo "$s" | grep -qE "failure" && break; echo "$s" | grep -qvE "completed" || break; sleep 20; done; echo "$s"`: protocol.WaitChecks,
		`perl -e 'alarm 585; exec @ARGV' bash -c 'until [ "$(gh run view 5 --json status -q .status)" = completed ]; do sleep 15; done'; gh run view 5 --json status`:                                                                                                                                                protocol.WaitChecks,
		`for i in $(seq 1 115); do grep -q "exit=" bin/dev.log && break; perl -e 'select(undef,undef,undef,5)'; done; tail -c 2500 bin/dev.log`:                                                                                                                                                                      protocol.WaitCommand,
		`until ! pgrep -f "qci.sh trial" >/dev/null; do sleep 5; done; grep -v "^20" /tmp/t.log | grep "^PASS\|FAIL" | cut -c1-240 | head -60`:                                                                                                                                                                       protocol.WaitCommand,
		`T=/tmp/out; for i in $(seq 57); do grep -q "exited" $T/b.output && grep -q "png" $T/c.output && break; sleep 10; done; sed -n '/one-board/,$p' $T/b.output | cut -c1-900; cat $T/c.output`:                                                                                                                  protocol.WaitCommand,
		`until [ "$(grep -c '^== ' /tmp/b.output)" -ge 2 ] || ! pgrep -f 527 >/dev/null; do sleep 5; done; gh run view -R o/r 527 --json jobs -q '.jobs[]|.name' | sed 's/ /_/g'`:                                                                                                                                    protocol.WaitChecks,
		`for i in $(seq 36); do a=$(gh run view 5 --json jobs --jq '.jobs|length'); b=$(gh run view 6 --json status --jq .status); [[ $a == true && ( $b == completed || $b > x ) ]] && break; sleep 15; done; gh run view 5`:                                                                                        protocol.WaitChecks,
		"until [[ -s /tmp/a && -s /tmp/b ]]; do sleep 5; done; cat /tmp/a; uptime": protocol.WaitCommand,
		`sleep 60; gh run view 5 | sed 's/a/b/g; s/ → .*//; s/^ *//'`:              protocol.WaitChecks,
		"./wait4.sh 527":                                       protocol.WaitChecks,
		"bash wait4.sh $(cat /tmp/f) | head -4":                protocol.WaitChecks,
		"gh run list | awk '{print $1}' | head -3":             protocol.WaitChecks,
		"until grep -q done /tmp/x.log; do sleep 2; done":      protocol.WaitCommand,
		"curl -s -o /dev/null -w '%{http_code}' https://x.dev": protocol.WaitCommand,
	} {
		if k, only := Waits(cmd, dir); !only || k != kind {
			t.Errorf("%q: %q, only %v; want %q", cmd, k, only, kind)
		}
	}
}

func TestCommandsThatDoMoreThanWait(t *testing.T) {
	dir := scripts(t)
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
		// It pushes first, or cleans up; run again it would do so twice.
		"./gh.sh 'go test ./...'": protocol.WaitChecks,
		"./clean.sh":              protocol.WaitCommand,
		"./again.sh":              protocol.WaitCommand,
		"./missing.sh 5":          protocol.WaitCommand,
		`rm -rf /tmp/shots/*; until gh run view 5 | grep -q completed; do sleep 5; done; gh run download 5 -D /tmp/shots`: protocol.WaitChecks,
		`git commit -qam x; (make e2e-ci > /tmp/ci.log 2>&1) & sleep 575; tail -2 /tmp/ci.log`:                            protocol.WaitChecks,
		`sed -i '' 's/a/b/' docs/x.md; sleep 240; cat /tmp/*.output`:                                                      protocol.WaitCommand,
		`sleep 4; app; ltc pf; $A shell wm size reset`:                                                                    protocol.WaitCommand,
		"case $x in a) rm b;; esac; sleep 60":                                                                             protocol.WaitCommand,
		"case $x in a) echo;; b) rm b;; esac; sleep 60":                                                                   protocol.WaitCommand,
		"perl -e 'unlink q(a)'; sleep 60":                                                                                 protocol.WaitCommand,
		"bash -c 'rm a; sleep 60'":                                                                                        protocol.WaitCommand,
		"sed 's/a/b/w out' x; sleep 60":                                                                                   protocol.WaitCommand,
		"[[ -f x && -f y ]] && rm x; sleep 60":                                                                            protocol.WaitCommand,
		"[[ -f x ]] || rm x; sleep 60":                                                                                    protocol.WaitCommand,
		"[[ -f x && $(rm y) ]]; sleep 60":                                                                                 protocol.WaitCommand,
		"[[ -f x; rm y; sleep 60":                                                                                         protocol.WaitCommand,
		"sed 's/a/b/; w out' x; sleep 60":                                                                                 protocol.WaitCommand,
		"sed 's/a/b/; s/c/d/w out' x; sleep 60":                                                                           protocol.WaitCommand,
		"sed 's/a/b/e' x; sleep 60":                                                                                       protocol.WaitCommand,
		"kill 4321":                                                                                                       protocol.WaitCommand,
		"git branch -D old; sleep 60":                                                                                     protocol.WaitCommand,
		"git rebase origin/dev":                                                                                           protocol.WaitCommand,
		"find . -name x -delete":                                                                                          protocol.WaitCommand,
	} {
		if k, only := Waits(cmd, dir); only || k != kind {
			t.Errorf("%q: %q, only %v; want %q and not only", cmd, k, only, kind)
		}
	}
}
