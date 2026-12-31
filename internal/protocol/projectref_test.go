package protocol

import (
	"slices"
	"strings"
	"testing"
)

const aboutProjects = "探索一下「web-app」和「商城 2 个」\n\n<quoted_message by=\"用户\" note=\"资料\">\n路径 /not/this\n</quoted_message>\n\n<quoted_message by=\"项目\" at=\"2026-12-31T20:20+08:00\" chat=\"web-app、商城 2 个\" kind=\"project\" note=\"只说明\">\n[web-app] 在「书房 Mac」上\n仓库 example.com/shop/web-app 里的 packages/app\n路径 /code/web-app\n也在「客厅电脑」上\n路径 /home/lin/web-app\n[商城 2 个] 项目组「商城」里的 2 个仓库，在「书房 Mac」上\n路径 /code/mall/shop-api\n路径 /code/mall/admin\n</quoted_message>\n\n<pasted_text>\n日志\n</pasted_text>"

// Each folder is asked about with the device and the repository it was said to be in, and what is doubted says so there.
func TestCheckProjects(t *testing.T) {
	var asked []ProjectRef
	got := CheckProjects(aboutProjects, func(r ProjectRef) string {
		asked = append(asked, r)
		if r.Path == "/home/lin/web-app" {
			return "没找到"
		}
		return ""
	})
	want := []ProjectRef{
		{"书房 Mac", "/code/web-app", "example.com/shop/web-app", "packages/app"},
		{"客厅电脑", "/home/lin/web-app", "example.com/shop/web-app", "packages/app"},
		{"书房 Mac", "/code/mall/shop-api", "", ""},
		{"书房 Mac", "/code/mall/admin", "", ""},
	}
	if !slices.Equal(asked, want) {
		t.Errorf("asked about %+v", asked)
	}
	if want := strings.Replace(aboutProjects, "路径 /home/lin/web-app\n", "路径 /home/lin/web-app\n（没找到）\n", 1); got != want {
		t.Errorf("the message is %s", got)
	}
}

func TestCheckProjectsLeavesOthersAlone(t *testing.T) {
	for _, msg := range []string{"", "路径 /x", aboutWork, quotedOne, "[web-app] 在「书房 Mac」上\n路径 /x", "x\n\n<pasted_text>\n[a] 在「b」上\n路径 /x\n</pasted_text>"} {
		if got := CheckProjects(msg, func(ProjectRef) string { return "没找到" }); got != msg {
			t.Errorf("%q became %q", msg, got)
		}
	}
}

// Passed on, it says which projects are meant, not that something said before is quoted.
func TestProjectsAreNamedToTheAgent(t *testing.T) {
	i := slices.IndexFunc(Quotes(aboutProjects), func(q Quote) bool { return q.Kind == QuoteProject })
	read := Quotes(aboutProjects)[i].Readable()
	if !strings.HasPrefix(read, "用户说的是这些项目") || strings.Contains(read, "以前的话") || !strings.Contains(read, "> 路径 /code/web-app\n") {
		t.Errorf("it reads %s", read)
	}
	if told := QuotesForAgent(aboutProjects); !strings.Contains(told, "路径 /code/web-app") || !strings.Contains(told, `kind="project"`) {
		t.Errorf("the agent gets %s", told)
	}
}
