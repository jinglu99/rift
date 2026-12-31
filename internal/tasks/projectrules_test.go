package tasks

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"rift/internal/protocol"
	"rift/internal/workdirs"
)

// rulesEnv has a project group with two repositories and says where it is.
func rulesEnv(t *testing.T) (*env, string) {
	t.Helper()
	e, _ := worktreeEnv(t)
	dir := filepath.Join(realDir(t, filepath.Dir(e.workdir)), "team")
	for _, n := range []string{"api", "web"} {
		gitRepo(t, filepath.Join(dir, n))
	}
	if _, err := e.opt.Workdirs.Add(dir); err != nil {
		t.Fatal(err)
	}
	return e, dir
}

func (e *env) rules(t *testing.T, dir string) protocol.ProjectRules {
	t.Helper()
	r, err := e.m.ProjectRules(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (e *env) save(req protocol.SaveRulesRequest) (protocol.ProjectRules, error) {
	return e.m.SaveProjectRules(context.Background(), req)
}

func refusedAs(err error, code protocol.ErrorCode) bool {
	var ce *ConflictError
	return errors.As(err, &ce) && ce.Code == code
}

func onlyFiles(t *testing.T, dir string, want ...string) {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range ents {
		if !e.IsDir() {
			got = append(got, e.Name())
		}
	}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("files = %v, want %v", got, want)
	}
}

func TestTheFirstRules(t *testing.T) {
	e, dir := rulesEnv(t)
	r := e.rules(t, dir)
	if r.Path != dir || r.Agents.State != protocol.RuleFileMissing || r.Claude.State != protocol.RuleFileMissing || r.Agents.Version != "" || r.ClaudeUses != "" {
		t.Fatalf("nothing there = %+v", r)
	}
	r, err := e.save(protocol.SaveRulesRequest{Path: dir, File: protocol.RulesAgents, Text: "# 规范\n"})
	if err != nil || r.Agents.Text != "# 规范\n" || r.Agents.State != protocol.RuleFileReady || r.Agents.Version == "" || r.Agents.ChangedAt == "" || r.Claude.State != protocol.RuleFileMissing {
		t.Fatalf("saved = %+v %v", r, err)
	}
	// Claude Code reads AGENTS.md itself only as long as there is no CLAUDE.md.
	onlyFiles(t, dir, "AGENTS.md")
	if r, err = e.save(protocol.SaveRulesRequest{Path: dir, File: protocol.RulesAgents, Text: "再改", Version: r.Agents.Version}); err != nil || r.Agents.Text != "再改" {
		t.Fatalf("saved again = %+v %v", r, err)
	}
}

func TestSavingOneRulesFileLeavesTheOtherAlone(t *testing.T) {
	e, dir := rulesEnv(t)
	writeFile(t, filepath.Join(dir, "AGENTS.md"), "给 Antigravity\n")
	writeFile(t, filepath.Join(dir, "CLAUDE.md"), "给 Claude\n")
	r := e.rules(t, dir)
	if r.ClaudeUses != "" || r.Agents.Text != "给 Antigravity\n" || r.Claude.Text != "给 Claude\n" {
		t.Fatalf("both = %+v", r)
	}
	if _, err := e.save(protocol.SaveRulesRequest{Path: dir, File: protocol.RulesAgents, Text: "新的\n", Version: r.Agents.Version}); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(dir, "CLAUDE.md")); got != "给 Claude\n" {
		t.Fatalf("CLAUDE.md = %q", got)
	}
	if _, err := e.save(protocol.SaveRulesRequest{Path: dir, File: protocol.RulesClaude, Text: "也是新的\n", Version: r.Claude.Version}); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(dir, "AGENTS.md")); got != "新的\n" {
		t.Fatalf("AGENTS.md = %q", got)
	}
}

func TestOnlyClaudeFileIsEditedByItself(t *testing.T) {
	e, dir := rulesEnv(t)
	writeFile(t, filepath.Join(dir, "CLAUDE.md"), "旧\n")
	r := e.rules(t, dir)
	if _, err := e.save(protocol.SaveRulesRequest{Path: dir, File: protocol.RulesClaude, Text: "新\n", Version: r.Claude.Version}); err != nil {
		t.Fatal(err)
	}
	onlyFiles(t, dir, "CLAUDE.md")
}

func TestRulesChangedMeanwhileAreNotOverwritten(t *testing.T) {
	e, dir := rulesEnv(t)
	at := filepath.Join(dir, "AGENTS.md")
	save := func(version string) error {
		_, err := e.save(protocol.SaveRulesRequest{Path: dir, File: protocol.RulesAgents, Text: "我写的", Version: version})
		return err
	}
	// Made by someone else since it was shown as missing.
	writeFile(t, at, "别人写的")
	if err := save(""); !refusedAs(err, protocol.ErrorRulesChanged) || readFile(t, at) != "别人写的" {
		t.Fatalf("made meanwhile: %v", err)
	}
	was := e.rules(t, dir).Agents.Version
	// Same length, same second: only the content tells.
	writeFile(t, at, "别人改的")
	if err := save(was); !refusedAs(err, protocol.ErrorRulesChanged) || readFile(t, at) != "别人改的" {
		t.Fatalf("changed meanwhile: %v", err)
	}
	was = e.rules(t, dir).Agents.Version
	if err := os.Remove(at); err != nil {
		t.Fatal(err)
	}
	if err := save(was); !refusedAs(err, protocol.ErrorRulesChanged) {
		t.Fatalf("deleted meanwhile: %v", err)
	}
	onlyFiles(t, dir)
}

func TestSavingTheSameAgainIsNoChange(t *testing.T) {
	e, dir := rulesEnv(t)
	req := protocol.SaveRulesRequest{Path: dir, File: protocol.RulesAgents, Text: "规范\n"}
	first, err := e.save(req)
	must(t, err)
	before, err := os.Stat(filepath.Join(dir, "AGENTS.md"))
	must(t, err)
	// The answer got lost, so it comes again with what was there before.
	again, err := e.save(req)
	if err != nil || again.Agents.Version != first.Agents.Version {
		t.Fatalf("again = %+v %v", again, err)
	}
	if after, err := os.Stat(filepath.Join(dir, "AGENTS.md")); err != nil || !os.SameFile(before, after) {
		t.Fatalf("written again: %v", err)
	}
}

// What appears while a new file is being written stays, too.
func TestANewRulesFileDoesNotReplaceOne(t *testing.T) {
	_, dir := rulesEnv(t)
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	writeFile(t, filepath.Join(dir, "CLAUDE.md"), "用户的")
	if err := putRules(root, "CLAUDE.md", []byte("@AGENTS.md\n"), rulesNow{}); !refusedAs(err, protocol.ErrorRulesChanged) {
		t.Fatalf("put = %v", err)
	}
	if got := readFile(t, filepath.Join(dir, "CLAUDE.md")); got != "用户的" {
		t.Fatalf("CLAUDE.md = %q", got)
	}
	// Nor does a changed one replace what it was not read as.
	if err := putRules(root, "CLAUDE.md", []byte("新"), rulesNow{found: true, data: []byte("旧"), mode: 0o600}); !refusedAs(err, protocol.ErrorRulesChanged) {
		t.Fatalf("put over a change = %v", err)
	}
	if got := readFile(t, filepath.Join(dir, "CLAUDE.md")); got != "用户的" {
		t.Fatalf("CLAUDE.md = %q", got)
	}
	onlyFiles(t, dir, "CLAUDE.md")
}

func TestEmptyingRulesNeedsTheUsersWord(t *testing.T) {
	e, dir := rulesEnv(t)
	at := filepath.Join(dir, "AGENTS.md")
	if _, err := e.save(protocol.SaveRulesRequest{Path: dir, File: protocol.RulesAgents, Text: " \n", Clear: true}); err == nil {
		t.Fatal("made an empty file")
	}
	writeFile(t, at, "内容")
	req := protocol.SaveRulesRequest{Path: dir, File: protocol.RulesAgents, Text: " \n", Version: e.rules(t, dir).Agents.Version}
	if _, err := e.save(req); !refusedAs(err, protocol.ErrorRulesEmpty) || readFile(t, at) != "内容" {
		t.Fatalf("emptied without asking: %v", err)
	}
	req.Clear = true
	if r, err := e.save(req); err != nil || r.Agents.State != protocol.RuleFileReady || strings.TrimSpace(r.Agents.Text) != "" {
		t.Fatalf("cleared = %+v %v", r, err)
	}
	onlyFiles(t, dir, "AGENTS.md")
}

func TestRulesKeepTheirPermissionsAndLineEnds(t *testing.T) {
	e, dir := rulesEnv(t)
	at := filepath.Join(dir, "AGENTS.md")
	writeFile(t, at, "一\r\n二\r\n")
	if err := os.Chmod(at, 0o640); err != nil {
		t.Fatal(err)
	}
	r := e.rules(t, dir)
	// A text field turns every line end into \n.
	if _, err := e.save(protocol.SaveRulesRequest{Path: dir, File: protocol.RulesAgents, Text: "一\n二\n三\n", Version: r.Agents.Version}); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, at); got != "一\r\n二\r\n三\r\n" {
		t.Fatalf("line ends = %q", got)
	}
	if fi, err := os.Stat(at); err != nil || fi.Mode().Perm() != 0o640 {
		t.Fatalf("mode = %v %v", fi.Mode(), err)
	}
}

func TestReadOnlyRulesStayAsTheyAre(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes anything")
	}
	e, dir := rulesEnv(t)
	at := filepath.Join(dir, "AGENTS.md")
	writeFile(t, at, "旧")
	if err := os.Chmod(at, 0o400); err != nil {
		t.Fatal(err)
	}
	_, err := e.save(protocol.SaveRulesRequest{Path: dir, File: protocol.RulesAgents, Text: "新", Version: e.rules(t, dir).Agents.Version})
	var ue *UserError
	if !errors.As(err, &ue) || !strings.Contains(ue.Msg, "只读") || readFile(t, at) != "旧" {
		t.Fatalf("read-only = %v", err)
	}
}

func TestRulesRiftDoesNotTouch(t *testing.T) {
	for _, c := range []struct {
		name, says string
		make       func(t *testing.T, at, outside string)
	}{
		{"link outside", "符号链接", func(t *testing.T, at, outside string) { must(t, os.Symlink(outside, at)) }},
		{"link to nothing", "符号链接", func(t *testing.T, at, outside string) { must(t, os.Symlink(outside+"-gone", at)) }},
		{"link inside", "符号链接", func(t *testing.T, at, _ string) {
			writeFile(t, filepath.Join(filepath.Dir(at), "other.md"), "SECRET")
			must(t, os.Symlink("other.md", at))
		}},
		{"hard link", "硬链接", func(t *testing.T, at, outside string) { must(t, os.Link(outside, at)) }},
		{"folder", "不是普通文件", func(t *testing.T, at, _ string) { must(t, os.Mkdir(at, 0o700)) }},
		{"pipe", "不是普通文件", func(t *testing.T, at, _ string) { must(t, syscall.Mkfifo(at, 0o600)) }},
		{"binary", "不是文字", func(t *testing.T, at, _ string) { writeFile(t, at, "SECRET\x00") }},
		{"other encoding", "不是文字", func(t *testing.T, at, _ string) { writeFile(t, at, "SECRET\xff\xfe") }},
		{"too long", "256 KB", func(t *testing.T, at, _ string) { writeFile(t, at, strings.Repeat("S", maxRules+1)) }},
	} {
		for _, file := range []string{protocol.RulesAgents, protocol.RulesClaude} {
			t.Run(c.name+" "+file, func(t *testing.T) {
				e, dir := rulesEnv(t)
				outside := filepath.Join(filepath.Dir(dir), "outside.md")
				writeFile(t, outside, "SECRET")
				at := filepath.Join(dir, file)
				c.make(t, at, outside)
				before, _ := os.Lstat(at)

				r := e.rules(t, dir)
				got := r.Agents
				if file == protocol.RulesClaude {
					got = r.Claude
				}
				if got.State != protocol.RuleFileBlocked || !strings.Contains(got.Problem, c.says) || got.Text != "" || got.Version != "" {
					t.Fatalf("read = %+v", got)
				}
				for _, version := range []string{"", "x"} {
					_, err := e.save(protocol.SaveRulesRequest{Path: dir, File: file, Text: "新", Version: version, Clear: true})
					var ue *UserError
					if !errors.As(err, &ue) || !strings.Contains(ue.Msg, c.says) {
						t.Fatalf("save = %v", err)
					}
				}
				if after, err := os.Lstat(at); err != nil || !os.SameFile(before, after) || after.Mode() != before.Mode() {
					t.Fatalf("the file is another one now: %v", err)
				}
				if readFile(t, outside) != "SECRET" {
					t.Fatal("wrote outside the group")
				}
			})
		}
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// A CLAUDE.md riftd does not touch stays when AGENTS.md is saved.
func TestSavingRulesBesideALinkedClaudeFile(t *testing.T) {
	e, dir := rulesEnv(t)
	must(t, os.Symlink("AGENTS.md", filepath.Join(dir, "CLAUDE.md")))
	if r := e.rules(t, dir); r.ClaudeUses != protocol.UseSame || r.Claude.State != protocol.RuleFileBlocked {
		t.Fatalf("linked = %+v", r)
	}
	r, err := e.save(protocol.SaveRulesRequest{Path: dir, File: protocol.RulesAgents, Text: "规范"})
	if err != nil || r.ClaudeUses != protocol.UseSame {
		t.Fatalf("saved = %+v %v", r, err)
	}
	if to, err := os.Readlink(filepath.Join(dir, "CLAUDE.md")); err != nil || to != "AGENTS.md" || readFile(t, filepath.Join(dir, "CLAUDE.md")) != "规范" {
		t.Fatalf("link = %q %v", to, err)
	}
}

func TestTooMuchToSaveAsRules(t *testing.T) {
	e, dir := rulesEnv(t)
	for _, text := range []string{strings.Repeat("x", maxRules+1), "a\x00b"} {
		if _, err := e.save(protocol.SaveRulesRequest{Path: dir, File: protocol.RulesAgents, Text: text}); err == nil {
			t.Fatal("saved what could not be read again")
		}
	}
	onlyFiles(t, dir)
	if r, err := e.save(protocol.SaveRulesRequest{Path: dir, File: protocol.RulesAgents, Text: strings.Repeat("x", maxRules)}); err != nil || r.Agents.State != protocol.RuleFileReady {
		t.Fatalf("as long as may be = %v", err)
	}
}

func TestRulesAreOnlyThoseOfAProjectGroup(t *testing.T) {
	e, dir := rulesEnv(t)
	ctx := context.Background()
	var ue *UserError
	single := realDir(t, e.workdir)
	if _, err := e.m.ProjectRules(ctx, single); !errors.As(err, &ue) {
		t.Fatalf("single repository = %v", err)
	}
	if _, err := e.save(protocol.SaveRulesRequest{Path: single, File: protocol.RulesAgents, Text: "x"}); !errors.As(err, &ue) {
		t.Fatalf("save in a single repository = %v", err)
	}
	for _, path := range []string{"", filepath.Dir(dir), filepath.Join(dir, "api"), dir + "/../team", "team"} {
		if _, err := e.m.ProjectRules(ctx, path); !errors.Is(err, workdirs.ErrNotProject) {
			t.Errorf("read %q = %v", path, err)
		}
		if _, err := e.save(protocol.SaveRulesRequest{Path: path, File: protocol.RulesAgents, Text: "x"}); !errors.Is(err, workdirs.ErrNotProject) {
			t.Errorf("save %q = %v", path, err)
		}
	}
	for _, file := range []string{"", "GEMINI.md", "agents.md", "../AGENTS.md", "api/AGENTS.md", "/etc/AGENTS.md", ".mcp.json"} {
		if _, err := e.save(protocol.SaveRulesRequest{Path: dir, File: file, Text: "x"}); !errors.As(err, &ue) {
			t.Errorf("file %q = %v", file, err)
		}
	}
	onlyFiles(t, dir)
}

func TestWhetherClaudeIsToldOfTheOtherFile(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	for text, want := range map[string]bool{
		"@AGENTS.md":                        true,
		"# 规范\n\n见 @AGENTS.md\n\n其他":        true,
		"@./AGENTS.md\r\n":                  true,
		"@/srv/team/AGENTS.md":              true,
		"- @AGENTS.md":                      true,
		"":                                  false,
		"AGENTS.md":                         false,
		"见@AGENTS.md":                       false,
		"@AGENTS.md。":                       false,
		"@api/AGENTS.md":                    false,
		"@../AGENTS.md":                     false,
		"@~/AGENTS.md":                      false,
		"写成 `@AGENTS.md` 就行":                false,
		"`` a ` @AGENTS.md ``":              false,
		"```\n@AGENTS.md\n```":              false,
		"~~~md\n@AGENTS.md\n~~~\n":          false,
		"````\n```\n@AGENTS.md\n````":       false,
		"```\n一\n```\n@AGENTS.md":           true,
		"<!-- @AGENTS.md -->":               false,
		"<!--\n@AGENTS.md\n-->\n@AGENTS.md": true,
		"    @AGENTS.md":                    false,
		"mail@AGENTS.md":                    false,
		"@AGENTS.md.bak":                    false,
		"@~/" + "nowhere/AGENTS.md":         false,
		"一个反引号 ` 没有收尾\n\n@AGENTS.md": true,
	} {
		if got := namesAgents(text, "/srv/team", home); got != want {
			t.Errorf("%q = %v", text, got)
		}
	}
	if !namesAgents("@~/x/AGENTS.md", filepath.Join(home, "x"), home) {
		t.Error("from the home folder")
	}
}

func TestWhatClaudesFileMakesOfTheOther(t *testing.T) {
	e, dir := rulesEnv(t)
	for text, want := range map[string]protocol.AgentsUse{
		"@AGENTS.md":                protocol.UseOnly,
		"\n  @AGENTS.md \r\n\n":     protocol.UseOnly,
		"\ufeff@AGENTS.md\n":        protocol.UseOnly,
		"@./AGENTS.md\n":            protocol.UseOnly,
		"# 规范\n@AGENTS.md\n":        protocol.UseAlso,
		"@AGENTS.md\n@other.md\n":   protocol.UseAlso,
		"@AGENTS.md @AGENTS.md":     protocol.UseAlso,
		"<!-- 说明 -->\n@AGENTS.md\n": protocol.UseAlso,
		"AGENTS.md\n":               "",
		"`@AGENTS.md`":              "",
		"@../AGENTS.md":             "",
		"":                          "",
	} {
		writeFile(t, filepath.Join(dir, "CLAUDE.md"), text)
		if got := e.rules(t, dir).ClaudeUses; got != want {
			t.Errorf("%q = %q, want %q", text, got, want)
		}
	}
}

// links lists what of a project group a new task's folder has links to.
func links(t *testing.T, group string) string {
	t.Helper()
	task := t.TempDir()
	must(t, linkGroup(group, task))
	ents, err := os.ReadDir(task)
	must(t, err)
	var out []string
	for _, e := range ents {
		if !linksTo(filepath.Join(task, e.Name()), filepath.Join(group, e.Name())) {
			t.Fatalf("%s is no link to the group's", e.Name())
		}
		out = append(out, e.Name())
	}
	return strings.Join(out, " ")
}

func TestTasksGoWithoutAClaudeFileThatOnlyNamesTheOther(t *testing.T) {
	_, dir := rulesEnv(t)
	agents, claude := filepath.Join(dir, "AGENTS.md"), filepath.Join(dir, "CLAUDE.md")
	writeFile(t, filepath.Join(dir, "notes.md"), "@AGENTS.md")
	must(t, os.MkdirAll(filepath.Join(dir, ".claude"), 0o700))
	writeFile(t, claude, "@AGENTS.md\n")
	if got := links(t, dir); got != ".claude CLAUDE.md notes.md" {
		t.Fatalf("without AGENTS.md = %s", got)
	}
	must(t, os.Symlink("gone.md", agents))
	if got := links(t, dir); got != ".claude AGENTS.md CLAUDE.md notes.md" {
		t.Fatalf("with a broken AGENTS.md = %s", got)
	}
	must(t, os.Remove(agents))
	writeFile(t, agents, "规范")
	if got := links(t, dir); got != ".claude AGENTS.md notes.md" {
		t.Fatalf("with AGENTS.md = %s", got)
	}
	if readFile(t, claude) != "@AGENTS.md\n" {
		t.Fatal("the user's own file changed")
	}
	for _, text := range []string{"# 规范\n@AGENTS.md\n", "自己的规范", "", "`@AGENTS.md`"} {
		writeFile(t, claude, text)
		if got := links(t, dir); got != ".claude AGENTS.md CLAUDE.md notes.md" {
			t.Errorf("CLAUDE.md %q = %s", text, got)
		}
	}
	must(t, os.Remove(claude))
	must(t, os.Symlink("AGENTS.md", claude))
	if got := links(t, dir); got != ".claude AGENTS.md CLAUDE.md notes.md" {
		t.Errorf("linked CLAUDE.md = %s", got)
	}
}

// A task without the link is as clean as any other, and gets the same again when it is brought back.
func TestNothingIsMissedOfATaskWithoutThatFile(t *testing.T) {
	e, dir := rulesEnv(t)
	writeFile(t, filepath.Join(dir, "AGENTS.md"), "规范")
	writeFile(t, filepath.Join(dir, "CLAUDE.md"), "@AGENTS.md\n")
	task, err := e.m.CreateAs(context.Background(), Creator{}, protocol.CreateTaskRequest{Workdir: dir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "hi", ClientMsgID: "rules1", Worktree: &protocol.NewWorktree{Branch: "rift/rules"}})
	must(t, err)
	if _, err := os.Lstat(filepath.Join(task.Workdir, "CLAUDE.md")); !os.IsNotExist(err) {
		t.Fatalf("CLAUDE.md in the task's folder: %v", err)
	}
	if got := readFile(t, filepath.Join(task.Workdir, "AGENTS.md")); got != "规范" {
		t.Fatalf("AGENTS.md in the task's folder = %q", got)
	}
	if more := groupExtras(task); len(more) != 0 {
		t.Fatalf("counted as added by the task: %v", more)
	}
	if h := e.m.lookInto(context.Background(), task, true, nil); len(h.loses) != 0 {
		t.Fatalf("cleaning would lose %v", h.loses)
	}
	// One the task makes itself is its own.
	writeFile(t, filepath.Join(task.Workdir, "CLAUDE.md"), "任务写的")
	if more := groupExtras(task); strings.Join(more, " ") != "CLAUDE.md" {
		t.Fatalf("what the task made = %v", more)
	}
}

func TestASingleRepositoryKeepsBothFiles(t *testing.T) {
	e, _ := worktreeEnv(t)
	run := func(args ...string) {
		t.Helper()
		_, err := git(context.Background(), e.workdir, nil, append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
		must(t, err)
	}
	writeFile(t, filepath.Join(e.workdir, "AGENTS.md"), "规范")
	writeFile(t, filepath.Join(e.workdir, "CLAUDE.md"), "@AGENTS.md\n")
	run("add", "-A")
	run("commit", "-qm", "rules")
	task, err := e.m.CreateAs(context.Background(), Creator{}, protocol.CreateTaskRequest{Workdir: e.workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "hi", ClientMsgID: "rules2", Worktree: &protocol.NewWorktree{Branch: "rift/rules"}})
	must(t, err)
	if got := readFile(t, filepath.Join(task.Workdir, "CLAUDE.md")); got != "@AGENTS.md\n" {
		t.Fatalf("CLAUDE.md = %q", got)
	}
}

// The file of the group is the one its tasks have, also right after a save replaced it.
func TestTasksHaveTheRulesJustSaved(t *testing.T) {
	e, dir := rulesEnv(t)
	writeFile(t, filepath.Join(dir, "AGENTS.md"), "旧")
	writeFile(t, filepath.Join(dir, rulesTemp+"AGENTS.md"), "没写完的")
	task := t.TempDir()
	must(t, linkGroup(dir, task))
	if _, err := os.Lstat(filepath.Join(task, rulesTemp+"AGENTS.md")); !os.IsNotExist(err) {
		t.Fatalf("a half-written file was linked: %v", err)
	}
	if _, err := e.save(protocol.SaveRulesRequest{Path: dir, File: protocol.RulesAgents, Text: "新", Version: e.rules(t, dir).Agents.Version}); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(task, "AGENTS.md")); got != "新" {
		t.Fatalf("the task has %q", got)
	}
	onlyFiles(t, dir, "AGENTS.md")
}

func TestAFolderNothingCanBeWrittenIn(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes anything")
	}
	e, dir := rulesEnv(t)
	at := filepath.Join(dir, "AGENTS.md")
	writeFile(t, at, "x")
	v := e.rules(t, dir).Agents.Version
	must(t, os.Chmod(dir, 0o500))
	defer os.Chmod(dir, 0o700)
	var ue *UserError
	if _, err := e.save(protocol.SaveRulesRequest{Path: dir, File: protocol.RulesAgents, Text: "y", Version: v}); !errors.As(err, &ue) || readFile(t, at) != "x" {
		t.Fatalf("save = %v", err)
	}
}

// Of two that save at once, only one had the user see what it replaces.
func TestTwoSavingAtOnce(t *testing.T) {
	e, dir := rulesEnv(t)
	writeFile(t, filepath.Join(dir, "AGENTS.md"), "旧")
	v := e.rules(t, dir).Agents.Version
	const n = 8
	errs := make(chan error, n)
	for i := range n {
		go func() {
			_, err := e.save(protocol.SaveRulesRequest{Path: dir, File: protocol.RulesAgents, Text: strings.Repeat("新", i+1), Version: v})
			errs <- err
		}()
	}
	saved := 0
	for range n {
		select {
		case err := <-errs:
			if err == nil {
				saved++
			} else if !refusedAs(err, protocol.ErrorRulesChanged) {
				t.Errorf("save = %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("stuck")
		}
	}
	if saved != 1 {
		t.Fatalf("%d saved on %s", saved, runtime.GOOS)
	}
}
