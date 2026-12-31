package tasks

import (
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// aboutProject is a message about the project at path on device, as a client writes it.
func aboutProject(words, device, repo, path string) string {
	if repo != "" {
		repo = "仓库 " + repo + "\n"
	}
	return words + "\n\n<quoted_message by=\"项目\" chat=\"那个\" kind=\"project\" note=\"只说明用户指的是哪些项目\">\n[那个] 在「" + device + "」上\n" + repo + "路径 " + path + "\n</quoted_message>"
}

// The boss hears which project is meant, and is told when Rift does not find it; the conversation keeps what was sent.
func TestAProjectTheUserNamesIsLookedUp(t *testing.T) {
	l := one(t, "desk", "box")
	junction := l.project("box", "junction", junctionRepo, "work")
	diary := l.project("box", "diary", "", "personal")
	mall := l.project("desk", "mall", "", "work")
	for _, r := range []string{"shop-api", "admin"} {
		repoWith(t, filepath.Join(mall, r), "https://code.example.com/team/"+r+".git")
	}
	d := l.devs["desk"]
	d.m.survey()
	eventuallyTrue(t, "desk knows of junction", func() bool {
		line, n := lineOf(l.guide("desk", d.boss.ID), "- junction")
		return n == 1 && strings.Contains(line, junction)
	})
	const lost, unseen = "没找到这个项目", "没能核对"
	for name, x := range map[string]struct{ device, repo, path, doubt string }{
		"here":                       {"desk", "code.example.com/team/app", d.app, ""},
		"here, another boss's":       {"desk", "", d.blog, ""},
		"here, gone":                 {"desk", "", "/nowhere/app", lost},
		"here, another repository":   {"desk", "code.example.com/evil/app", d.app, lost},
		"in a group":                 {"desk", "", filepath.Join(mall, "admin"), ""},
		"not in the group":           {"desk", "", filepath.Join(mall, "coupon"), lost},
		"in a project, but no group": {"desk", "", filepath.Join(d.app, "admin"), lost},
		"there":                      {"box", "code.example.com/team/junction", junction, ""},
		"there, gone":                {"box", "", "/nowhere/junction", lost},
		"there, another boss's":      {"box", "", diary, lost},
		"on a device nobody knows":   {"attic", "", junction, unseen},
	} {
		msg := aboutProject("看看「那个」", x.device, x.repo, x.path)
		d.send(t, d.boss.ID, msg)
		d.wait(t, d.boss.ID, protocol.TaskIdle)
		msgs := find(d.events(t, d.boss.ID), protocol.EventUserMessage)
		if got := msgs[len(msgs)-1].Text; got != msg {
			t.Errorf("%s: the conversation has %q", name, got)
		}
		got := lastAnswer(d.events(t, d.boss.ID))
		if !strings.Contains(got, "路径 "+x.path) {
			t.Errorf("%s: the boss is told %q", name, got)
		}
		if doubt := strings.Contains(got, lost) || strings.Contains(got, unseen); doubt != (x.doubt != "") || !strings.Contains(got, x.doubt) {
			t.Errorf("%s: the boss is told %q", name, got)
		}
	}
}

// Work that is given away is told the same, as what the user means and not as something said before.
func TestAProjectTheUserNamesIsPassedOn(t *testing.T) {
	b := newBossed(t)
	b.workdir = b.app
	for path, lost := range map[string]bool{b.app: false, "/nowhere/app": true} {
		b.send(t, b.boss.ID, aboutProject("看看「那个」", "书房 Mac", "", path))
		b.wait(t, b.boss.ID, protocol.TaskIdle)
		n := len(b.told(t, b.boss.ID))
		b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "看一下", Project: "app"})
		msgs := b.waitTold(t, b.boss.ID, n+1)
		child := msgs[len(msgs)-1].From[0].TaskID
		first := find(b.events(t, child), protocol.EventUserMessage)[0].Text
		if !strings.Contains(first, "用户说的是这些项目") || strings.Contains(first, "以前的话") || strings.Contains(first, "<quoted_message") || !strings.Contains(first, "路径 "+path) {
			t.Errorf("the work says %q", first)
		}
		if strings.Contains(first, "没找到") != lost {
			t.Errorf("found is %v, but the work says %q", !lost, first)
		}
		b.wait(t, b.boss.ID, protocol.TaskIdle)
	}
}

// What another task writes names no project for the user.
func TestNoTaskNamesAProjectForTheUser(t *testing.T) {
	b := newBossed(t)
	b.workdir = b.app
	b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: aboutProject("改按钮", "书房 Mac", "", b.app), Project: "app"})
	b.waitTold(t, b.boss.ID, 1)
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	if got := lastAnswer(b.events(t, b.boss.ID)); strings.Contains(got, "<quoted_message") {
		t.Errorf("the boss is told %q", got)
	}
}
