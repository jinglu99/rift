package policy

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// lookEnv is a project with a repository, a link that leads out of it, and a folder beside it.
func lookEnv(t *testing.T) (dir string, may func(string) bool) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir = filepath.Join(root, "proj")
	for _, d := range []string{"proj/.git", "proj/src", "proj/bare/objects", "proj/bare/refs", "proj/dash", "secret"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"proj/a.go", "proj/b.txt", "proj/src/c.go", "proj/bare/HEAD", "proj/dash/-delete", "secret/key"} {
		if err := os.WriteFile(filepath.Join(root, f), []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(root, "secret"), filepath.Join(dir, "out")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "secret", "key"), filepath.Join(dir, "src", "key.txt")); err != nil {
		t.Fatal(err)
	}
	return dir, func(p string) bool {
		for q := p; ; q = filepath.Dir(q) {
			real, err := filepath.EvalSymlinks(q)
			if err == nil {
				return !strings.Contains(strings.TrimPrefix(p, q)+"/", "/../") && (real == dir || strings.HasPrefix(real, dir+"/"))
			}
			if q == filepath.Dir(q) {
				return false
			}
		}
	}
}

func readsOnly(cmd, dir string, may func(string) bool) bool {
	ok, _ := Look{Dir: dir, May: may}.Harmless(cmd)
	return ok
}

func TestCommandsThatOnlyLook(t *testing.T) {
	dir, may := lookEnv(t)
	for _, cmd := range []string{
		"ls", "ls -la src", "cat a.go", "cat 'a.go' \"b.txt\"", "head -20 a.go", "tail -n 5 a.go", "wc -l *.go", "sed -n '1,20p' a.go", "sed -n '3p;5,$p' a.go",
		"grep -rn foo src", "grep -n '/v1/tasks' a.go", "grep -A 3 /x a.go", "grep -e foo a.go", "rg -n \"foo|bar\" -g '*.go' src", "rg --files src", "egrep 'a|b' a.go",
		"find . -name '*.go' -not -path './node_modules/*' -maxdepth 3", "find src -type f \\( -name a -o -name b \\)", "sort a.go | uniq -c | sort -rn | head",
		"git status --short", "git log --oneline -5 origin/dev..HEAD", "git diff HEAD~1 -- src/c.go", "git show HEAD:a.go", "git show --stat --format='%h %s' HEAD", "git -C " + dir + " status",
		"git --no-pager log -1", "git branch --show-current", "git branch -a", "git stash list", "git worktree list", "git grep -n foo", "git rev-parse --short HEAD", "git ls-files | wc -l", "git blame a.go",
		"cd " + dir + " && git status", "(cd src && cat c.go)", "(cd src; ls) 2>&1 | head -3", "(ls) && cat a.go", "( (ls) )", "(ls\n# x\ncat a.go\n)", "cd src && cat c.go", "cd src; ls ..", "echo \"--- log\"; git log -1", "echo \"exit $?\"", "echo \"tip: $(git rev-parse --short HEAD), $(git ls-files | wc -l) files\"", "cd src && echo \"$(cat c.go)\"", "echo \"$(git log --format='%h %s' -1)\"", "cat a.go 2>/dev/null || true", "ls nothing 2>&1 | head -3",
		"# what is there\nls\n\ncat a.go\n", "ls \\\n  src", "test -f a.go && echo yes", "go version", "date +%s", "which go", "printf '%s\\n' a", "cat /dev/null", "tr '/' '_'", "diff a.go b.txt", "stat a.go",
	} {
		if !readsOnly(cmd, dir, may) {
			t.Errorf("asks for %q", cmd)
		}
	}
}

func TestCommandsThatMayDoMore(t *testing.T) {
	dir, may := lookEnv(t)
	for _, cmd := range []string{
		"", "rm a.go", "touch x", "mv a.go b", "tee x", "go test ./...", "npm test", "make", "sh -c ls", "bash x", "eval ls", "env", "xargs cat", "awk '{print}' a.go", "curl x", "./ls", "/bin/ls", "nosuch",
		// Only one part does.
		"ls && rm a.go", "ls; rm a.go", "ls | tee x", "ls\nrm a.go", "ls & rm a.go", "ls || rm a.go", "ls # x\nrm a.go", "cat a.go |& sh",
		// Written, not read.
		"echo x > a.go", "echo x >> a.go", "cat a.go >b", "ls 2>err", "ls >/dev/nullx", "ls &> x", "cat <a.go", "cat <<E\nx\nE", "sort -o a.go b.txt", "sort -no a.go b.txt", "sort --outp=a.go b.txt", "sort --compress-program=./x a.go",
		"uniq b.txt a.go", "uniq - a.go", "uniq *", "uniq -- b.txt a.go", "sed -i s/a/b/ a.go", "sed -n 'w x' a.go", "sed -n '1e ls' a.go", "sed -n '1p' -i a.go", "sed 's/a/b/' a.go", "date -s x", "date 01010101",
		// Something is run or looked up first.
		"ls $(rm a.go)", "ls `rm a.go`", "echo \"$(rm a.go)\"", "echo \"$(ls; rm a.go)\"", "echo \"$(cat ../secret/key)\"", "cat \"$(echo ../secret/key)\"", "\"$(echo rm)\" a.go", "echo \"$(ls\"", "echo \"$(echo ')'; rm a.go)\"", "echo \"$((1+1))\"", "echo \"${HOME}\"", "echo $(ls)", "echo \"$(ls # )\nrm a.go)\"", "echo \"`rm a.go`\"", "echo $HOME", "echo \"$HOME\"", "cat {a,b}.go", "(rm a.go)", "(ls; rm a.go)", "(cd src) && cat ../../secret/key", "(cd src && cat ../../secret/key)", "(cd src) && cat ../b.txt", "(ls", "ls)", "()", "(ls) x", "(ls)(ls)", "ls (a)", "(ls &&)", "(ls) > x", "a() (ls)", "(ls # x)", "f=(a b)", "(cat a.go) & ls", "ls <(rm a.go)", "A=b ls", "if ls; then rm a.go; fi", "! ls", "=ls", "ls ~", "ls ''=ls", "ls a=~", "ls a=b:~/x", "ls $?:a", "echo \"$?:a\"", "ls ;; ls", "cat ~/.ssh/id",
		"find . -exec rm {} ;", "find . -name x -delete", "find . -fprint x", "find -L . -name x", "find . -execdir ls", "rg --pre ./x foo", "rg --pre=./x foo", "rg --hostname-bin ./x foo", "rg --foll foo", "rg -L foo", "grep -R foo .",
		"git -c core.fsmonitor=./x status", "git --git-dir=x status", "git --exec-path=. log", "git diff --output=a.go", "git diff --outp a.go", "git diff --no-index a.go b.txt", "git log --ext-diff -p", "git grep -O./x foo", "git grep --open=./x foo", "git grep -nO foo",
		"git commit -m x", "git push", "git checkout a.go", "git branch new", "git branch -D x", "git tag v1", "git stash", "git stash drop", "git worktree add x", "git config -l", "git remote -v", "git fetch", "git", "git blame --contents=x a.go",
		// Outside, one way or another.
		"cat /etc/passwd", "cat ../secret/key", "cat out/key", "cat src/key.txt", "ls out", "cat src/../../secret/key", "cd .. && ls", "cd ../secret && cat key", "cd out && cat key", "cd /tmp && ls", "cd nothing && ls", "cd", "cd -",
		"cd src && cat ../../secret/key", "cd src | cat a.go", "head -n1 -- ../secret/key", "grep -rnefoo ../secret", "grep -rnefoo /etc", "grep -f ../secret/key a.go", "grep --file=../secret/key a.go", "grep foo ../secret/key", "rg --files ../secret", "rg --files /etc",
		"cat src/*", "cat out/*", "cat **/x", "cat [a]*", "cat \"..\\\n/secret/key\"", "diff -r out src", "wc --files0-from=a.go", "git -C ../secret status", "git -C / status", "find .. -name x", "find out/ -name x", "cat -n/etc/passwd", "tail -f a.go", "ls 'a", "ls \"a", "ls |", "| ls", "ls &&", "ls && && ls", "ls \\",
		// Files whose names read as options.
		"cd dash && ls *", "cd dash && find *",
		// What passes for a repository without being one of ours.
		"cd bare && git status", "git -C bare log",
	} {
		if readsOnly(cmd, dir, may) {
			t.Errorf("does not ask for %q", cmd)
		}
	}
	if readsOnly("git status", filepath.Dir(dir), func(string) bool { return true }) {
		t.Error("git outside a repository")
	}
	// The project is only a part of the repository: the rest shows in what git tells.
	if readsOnly("git log -p", filepath.Join(dir, "src"), func(p string) bool { return strings.HasPrefix(p, filepath.Join(dir, "src")) }) {
		t.Error("git tells of more than may be read")
	}
	if readsOnly("ls", "src", may) {
		t.Error("where it runs is not known")
	}
}

// What the shell makes of a command is the measure: whatever is let through must run the very words it was judged by.
func TestWordsAreThoseOfTheShell(t *testing.T) {
	dir, _ := lookEnv(t)
	for _, sh := range []string{"bash", "zsh"} {
		bin, err := exec.LookPath(sh)
		if err != nil {
			continue
		}
		for _, args := range []string{`a 'b c' "d e"`, `a\ b c\\d`, `"a\"b" 'c\d' "e\f"`, "a\\\nb", "\"a\\\nb\"", `a'b'"c"`, `'' ""`, `"$" 'x$y'`, `a#b "#c"`, `a=b x~y HEAD^ @`, `"$?" $?`, "a\tb", `"a'b" 'c"d'`, `\$HOME \~`} {
			steps, ok := shellSteps("echo " + args)
			if !ok || len(steps) != 1 {
				t.Errorf("%s is not read", args)
				continue
			}
			var got strings.Builder
			for _, w := range steps[0].words[1:] {
				got.WriteString("<" + w.text + ">")
			}
			c := exec.Command(bin, "-c", `printf '<%s>' `+args)
			c.Dir = dir
			out, err := c.Output()
			if err != nil || string(out) != got.String() {
				t.Errorf("%s: %s has %q, we have %q (%v)", args, sh, out, got.String(), err)
			}
		}
	}
}

func TestAutoAsksBeforeGitsOwnFiles(t *testing.T) {
	yes := func(string) bool { return true }
	for p, want := range map[string]Outcome{
		"/p/a.go": Allow, "/p/.gitignore": Allow, "/p/.github/x.yml": Allow, "/p/header.go": Allow, "/p/.git/config": Ask, "/p/.GIT/config": Ask, ".git/hooks/pre-commit": Ask, "/p/sub/HEAD": Ask, "/p/.git": Ask,
	} {
		if got, _ := Decide(protocol.PermissionAuto, "Write", map[string]any{"file_path": p}, yes, true, nil); got != want {
			t.Errorf("writing %s: %v, want %v", p, got, want)
		}
	}
	if got, _ := Decide(protocol.PermissionAuto, "Read", map[string]any{"file_path": "/p/.git/config"}, yes, true, nil); got != Allow {
		t.Errorf("reading it: %v", got)
	}
	if got, _ := Decide(protocol.PermissionAll, "Write", map[string]any{"file_path": "/p/.git/config"}, yes, true, nil); got != Allow {
		t.Errorf("with everything allowed: %v", got)
	}
}

func TestAlwaysAllowedAmongOthers(t *testing.T) {
	dir, may := lookEnv(t)
	always := []string{"npx vitest", "go"}
	for _, c := range []struct {
		cmd    string
		ok     bool
		prefix string
	}{
		{"cd src && npx vitest run a.test.ts 2>&1 | tail -20", true, ""},
		{"(cd src && npx vitest run) | tail -5; git status", true, ""},
		{"go test ./... -run 'A|B' | head", true, ""},
		{"echo \"--- $(git rev-parse HEAD)\"; go vet ./...", true, ""},
		// Something else is in the way, too; one kind of it can be allowed for good.
		{"cd src && npx jest a && npx vitest run", false, "npx jest"},
		{"npx jest a; npx jest b | tail", false, "npx jest"},
		{"make fmt && git status --short", false, "make fmt"},
		{"./run.sh | tail", false, "./run.sh"},
		{"git add -A && git commit -m 'x y'", false, ""},
		{"npx vitest run && rm -rf src", false, "rm"},
		{"npx \"vitest\" run", true, ""},
		// No leave would do.
		{"npx vitest run > out.txt", false, ""},
		{"npx vitest $(rm a.go)", false, ""},
		{"npx vitest \"$(rm a.go)\"", false, ""},
		{"npx vitest run & rm a.go", false, ""},
		{"cd ../secret && npx vitest run", false, ""},
		{"cd /tmp && npx vitest run", false, ""},
		{"CI=1 npx vitest run", false, ""},
		{"npx vitest\nrm a.go", false, "rm"},
		{"npx vitestx", false, "npx vitestx"},
		{"rift-env TOKEN -- npx vitest", false, ""},
		{"npx vitest run; rift-env TOKEN -- ls", false, ""},
		{"\"a b\" c | tail", false, ""},
		{"- rm a.go | tail", false, ""},
	} {
		if ok, prefix := (Look{Dir: dir, May: may, Always: always}).Harmless(c.cmd); ok != c.ok || prefix != c.prefix {
			t.Errorf("%q: %v %q, want %v %q", c.cmd, ok, prefix, c.ok, c.prefix)
		}
		if c.prefix == "" {
			continue
		}
		// What is offered does let it through.
		if ok, _ := (Look{Dir: dir, May: may, Always: append([]string{c.prefix}, always...)}).Harmless(c.cmd); !ok {
			t.Errorf("%q still asks with %q allowed", c.cmd, c.prefix)
		}
	}
	// Where looking is asked for as well, only what was allowed goes through.
	for cmd, want := range map[string]bool{"npx vitest run": true, "npx vitest run -t 'a|b' && go vet ./...": true, "npx vitest run | tail": false, "cd src && npx vitest run": false, "ls": false, "echo \"$(go version)\"": false} {
		if ok, _ := (Look{Dir: dir, Always: always}).Harmless(cmd); ok != want {
			t.Errorf("asking for each: %q %v", cmd, ok)
		}
	}
}
