package tasks

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"rift/internal/protocol"
)

// recorders are desk, where the boss lives, and box, which alone has junction, a repository, and notes, a plain folder.
func recorders(t *testing.T) (l *lan, junction, notes string) {
	t.Helper()
	l = one(t, "desk", "box")
	l.devs["desk"].opt.LineEvery = 50 * time.Millisecond
	l.restart("desk")
	junction, notes = l.project("box", "junction", junctionRepo, "work"), l.project("box", "notes", "", "work")
	desk := l.devs["desk"]
	desk.m.Seen(context.Background())
	eventuallyTrue(t, "the boss knows of both", func() bool {
		text := l.guide("desk", desk.boss.ID)
		_, a := lineOf(text, "- junction")
		_, b := lineOf(text, "- notes")
		return a == 1 && b == 1
	})
	return l, junction, notes
}

func (l *lan) notes(ch protocol.TodoChange) (string, error) {
	return l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubTodoAdd, Todo: &ch})
}

func (l *lan) called(n, title string) (x protocol.Todo, ok bool) {
	l.t.Helper()
	list, err := l.devs[n].m.Board(context.Background(), "", 50, true)
	if err != nil {
		l.t.Fatal(err)
	}
	for _, x := range list.Todos {
		if x.Title == title {
			return x, true
		}
	}
	return x, false
}

// The boss puts down what concerns a project only another device has, also while that is off, and it is done there.
func TestABossPutsDownWhatIsForAnotherDevice(t *testing.T) {
	for _, c := range []struct{ name, project string }{{"a repository", "junction"}, {"a folder", "notes"}} {
		t.Run(c.name, func(t *testing.T) {
			l, junction, notes := recorders(t)
			dir := map[string]string{"junction": junction, "notes": notes}[c.project]
			l.set(l.off, "box", true)
			out, err := l.notes(protocol.TodoChange{Title: ptr("首页换头图"), Text: ptr("换成秋天的"), Project: ptr(c.project)})
			if err != nil {
				t.Fatal(err)
			}
			mentions(t, out, "首页换头图", "「box」", "离线")
			x, ok := l.called("desk", "首页换头图")
			if !ok || x.Project != "" || x.Text != "换成秋天的" || x.CategoryID != "work" || x.AddedBy == nil {
				t.Fatalf("%+v", x)
			}
			list, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubTodos})
			if err != nil {
				t.Fatal(err)
			}
			mentions(t, list, x.ID, "项目 "+c.project)
			if only, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubTodos, Project: c.project}); err != nil || !strings.Contains(only, x.ID) {
				t.Errorf("of that project: %q %v", only, err)
			}
			give := protocol.AgentHubRequest{Action: protocol.HubStart, TodoID: x.ID, Text: "换掉头图"}
			_, err = l.boss("desk", give)
			refused(t, "box is off", err, "离线")
			if got, _ := l.stored("desk", x.ID); got.State != protocol.TodoNext || got.Moving != nil {
				t.Errorf("%+v", got)
			}

			l.set(l.off, "box", false)
			if out, err := l.boss("desk", give); err != nil {
				t.Fatalf("%q %v", out, err)
			}
			got, there := l.stored("box", x.ID)
			if !there || got.Project != dir || got.Place != nil || got.Text != "换成秋天的" {
				t.Errorf("on box: %v %+v", there, got)
			}
			if n := l.children("box", "desk"); len(n) != 1 || n[0].Workdir != dir {
				t.Errorf("%+v", n)
			}
			if _, still := l.stored("desk", x.ID); still {
				t.Error("it is on desk as well")
			}
		})
	}
}

// The user has it begin from the board: it is begun where the project is, as the boss would.
func TestTheUserBeginsWhatIsForAnotherDevice(t *testing.T) {
	ctx := context.Background()
	l, junction, _ := recorders(t)
	desk := l.devs["desk"]
	if _, err := l.notes(protocol.TodoChange{Title: ptr("首页换头图"), Text: ptr("换成秋天的"), Project: ptr("junction"), Major: ptr("用户会看到")}); err != nil {
		t.Fatal(err)
	}
	x, _ := l.called("desk", "首页换头图")
	_, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, TodoID: x.ID, Text: "换掉头图"})
	if n := len(l.children("box", "desk")); n != 0 {
		t.Fatalf("begun without a yes: %v", err)
	}
	if _, err := desk.m.StartTodo(ctx, x.ID, 0); err != nil {
		t.Fatal(err)
	}
	eventuallyTrue(t, "it is done on box", func() bool {
		got, there := l.stored("box", x.ID)
		return there && got.Approved && got.Major != "" && got.Project == junction
	})
	y, err := l.notes(protocol.TodoChange{Title: ptr("页脚加上电话"), Project: ptr("junction")})
	if err != nil {
		t.Fatalf("%q %v", y, err)
	}
	z, _ := l.called("desk", "页脚加上电话")
	if _, err := desk.m.StartTodo(ctx, z.ID, 0); err != nil {
		t.Fatal(err)
	}
	eventuallyTrue(t, "so is one nobody wrote anything for", func() bool { _, there := l.stored("box", z.ID); return there })
}

// Whose project it is counts, not who put it down: once it is another boss's, this one knows nothing of it any more.
func TestWhatIsForAProjectOfAnotherBoss(t *testing.T) {
	l, _, _ := recorders(t)
	l.project("box", "diary", "https://code.example.com/me/diary.git", "personal")
	l.devs["desk"].m.Seen(context.Background())
	_, err := l.notes(protocol.TodoChange{Title: ptr("写今天的"), Project: ptr("diary")})
	refused(t, "another boss's project", err, "没有这个项目")
	if out := err.Error(); strings.Contains(out, "个人") || strings.Contains(out, "personal") {
		t.Errorf("it is told whose it is: %s", out)
	}

	if _, err := l.notes(protocol.TodoChange{Title: ptr("首页换头图"), Project: ptr("junction")}); err != nil {
		t.Fatal(err)
	}
	x, _ := l.called("desk", "首页换头图")
	desk := l.devs["desk"]
	repo := strings.TrimSuffix(strings.TrimPrefix(junctionRepo, "https://"), ".git")
	if err := desk.opt.Marks.Say("repo:"+repo+"#", protocol.MarkBoss, "personal"); err != nil {
		t.Fatal(err)
	}
	if list, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubTodos}); err != nil || strings.Contains(list, x.ID) {
		t.Errorf("it is still told of it: %q %v", list, err)
	}
	_, err = l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, TodoID: x.ID, Text: "换掉头图"})
	refused(t, "given away", err, "没有")
	if n := len(l.children("box", "desk")); n != 0 {
		t.Errorf("%d tasks", n)
	}
	if _, ok := l.called("desk", "首页换头图"); !ok {
		t.Error("the user does not see it any more")
	}
	// Nor does the user have the wrong boss do it.
	_, err = desk.m.StartTodo(context.Background(), x.ID, 0)
	refused(t, "its boss lives nowhere", err, "它的总管也不在这里")
	if n := len(l.children("box", "desk")); n != 0 {
		t.Errorf("%d tasks", n)
	}
}

// What the user set apart is that one place, also when this device has the same repository.
func TestWhatIsSetApartIsDoneThere(t *testing.T) {
	ctx := context.Background()
	l := one(t, "desk", "box")
	junction := l.project("box", "junction", junctionRepo, "work")
	desk, box := l.devs["desk"], l.devs["box"]
	if _, err := box.m.UpdateProject(ctx, protocol.UpdateProjectRequest{Path: junction, Group: &protocol.ProjectGroup{Mode: protocol.GroupAlone}}); err != nil {
		t.Fatal(err)
	}
	desk.m.Seen(ctx)
	eventuallyTrue(t, "desk knows that", func() bool {
		far, _ := desk.m.farSpots(kin{owner: true, role: protocol.RoleBoss, category: "work"})
		return slices.ContainsFunc(far, func(p spot) bool { return p.Path == junction && p.Group.Mode == protocol.GroupAlone })
	})
	if _, err := l.notes(protocol.TodoChange{Title: ptr("首页换头图"), Project: ptr(junction)}); err != nil {
		t.Fatal(err)
	}
	l.project("desk", "junction", junctionRepo, "work")
	x, _ := l.called("desk", "首页换头图")
	if _, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, TodoID: x.ID, Text: "换掉头图"}); err != nil {
		t.Fatal(err)
	}
	if got, there := l.stored("box", x.ID); !there || got.Project != junction {
		t.Errorf("on box: %v %+v", there, got)
	}
}

// What is on another board already is not put down again, and what could not be looked at is said.
func TestTheSameOnAnotherBoardIsNotPutDownTwice(t *testing.T) {
	l, _, _ := recorders(t)
	box := l.devs["box"]
	x := box.next(t, box.app, "登录页加上短信验证", protocol.TodoChange{})
	_, err := l.notes(protocol.TodoChange{Title: ptr("登录页加上短信验证"), Project: ptr("app")})
	refused(t, "there is one", err, x.ID)
	refused(t, "there is one", err, "「box」")
	dropped := protocol.TodoDropped
	if _, err := box.m.ChangeTodo(context.Background(), x.ID, protocol.TodoChange{State: &dropped, Note: ptr("太贵")}); err != nil {
		t.Fatal(err)
	}
	_, err = l.notes(protocol.TodoChange{Title: ptr("登录页加上短信验证"), Project: ptr("app")})
	refused(t, "the user said no", err, "用户说过不做")
	l.set(l.off, "box", true)
	out, err := l.notes(protocol.TodoChange{Title: ptr("登录页换颜色"), Project: ptr("app")})
	if err != nil {
		t.Fatal(err)
	}
	mentions(t, out, "没能核对", "「box」离线")
}

// One thing is done instead of another on another board, whichever of the two the boss lives beside.
func TestDoneInsteadOnAnotherDevice(t *testing.T) {
	l, _, _ := recorders(t)
	desk, box := l.devs["desk"], l.devs["box"]
	replace := func(id, by string) (string, error) {
		return l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubTodoChange, TodoID: id, Todo: &protocol.TodoChange{ReplacedBy: &by, Note: ptr("合在一起做")}})
	}
	there := box.next(t, box.app, "付款页改版", protocol.TodoChange{})
	users := desk.next(t, desk.app, "付款步骤太多", protocol.TodoChange{})
	if out, err := replace(users.ID, there.ID); err != nil {
		t.Fatalf("%q %v", out, err)
	}
	got := desk.at(t, users.ID)
	if got.State != protocol.TodoNext || got.ReplaceAsk == nil || got.ReplaceAsk.ID != there.ID || got.ReplaceAsk.Title != "付款页改版" || got.ReplaceAsk.DeviceID != "d_box" || got.ReplaceAsk.Device != "box" {
		t.Errorf("the user's: %+v %+v", got.State, got.ReplaceAsk)
	}
	if _, err := l.notes(protocol.TodoChange{Title: ptr("付款按钮太小"), Project: ptr("app")}); err != nil {
		t.Fatal(err)
	}
	own, _ := l.called("desk", "付款按钮太小")
	if _, err := replace(own.ID, there.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := l.stored("desk", own.ID); got.State != protocol.TodoDropped || got.ReplacedBy == nil || got.ReplacedBy.DeviceID != "d_box" {
		t.Errorf("its own: %+v", got)
	}

	// The other way round: the one that ends is on box, what is done instead on desk. And both on box.
	here := desk.next(t, desk.app, "登录页重做", protocol.TodoChange{})
	old := box.next(t, box.app, "登录按钮错位", protocol.TodoChange{})
	if _, err := replace(old.ID, here.ID); err != nil {
		t.Fatal(err)
	}
	if got := box.at(t, old.ID); got.ReplaceAsk == nil || got.ReplaceAsk.ID != here.ID || got.ReplaceAsk.DeviceID != "d_desk" {
		t.Errorf("on box: %+v", got.ReplaceAsk)
	}
	both := box.next(t, box.app, "付款太慢", protocol.TodoChange{})
	if _, err := replace(both.ID, there.ID); err != nil {
		t.Fatal(err)
	}
	if got := box.at(t, both.ID); got.ReplaceAsk == nil || got.ReplaceAsk.DeviceID != "" {
		t.Errorf("both on box: %+v", got.ReplaceAsk)
	}

	// What is over itself stands in for nothing, wherever it is.
	gone, dropped := box.next(t, box.app, "付款页换字体", protocol.TodoChange{}), protocol.TodoDropped
	if _, err := box.m.ChangeTodo(context.Background(), gone.ID, protocol.TodoChange{State: &dropped, Note: ptr("不要")}); err != nil {
		t.Fatal(err)
	}
	for _, by := range []string{gone.ID, own.ID} {
		_, err := replace(here.ID, by)
		refused(t, "one that is over", err, "还算数")
	}

	// What cannot be found is not taken for gone, and an older Rift is said to be one.
	left := desk.next(t, desk.app, "注册页加提示", protocol.TodoChange{})
	l.set(l.off, "box", true)
	_, err := replace(left.ID, there.ID)
	refused(t, "box is off", err, "「box」离线")
	if got := desk.at(t, left.ID); got.ReplaceAsk != nil {
		t.Errorf("%+v", got.ReplaceAsk)
	}
	l.set(l.off, "box", false)
	l.set(l.old, "box", true)
	l.set(l.hub, "box", true)
	_, err = replace(both.ID, here.ID)
	refused(t, "an older one", err, "旧版")
	if _, err := replace(left.ID, there.ID); err != nil {
		t.Errorf("done instead on an older one: %v", err)
	}
}

// What another boss's board has is not given away by trying its id.
func TestDoneInsteadTellsNothingOfOthers(t *testing.T) {
	l, _, _ := recorders(t)
	desk, box := l.devs["desk"], l.devs["box"]
	diary := l.project("box", "diary", "", "personal")
	secret := box.next(t, diary, "写给妈妈的信", protocol.TodoChange{})
	mine := desk.next(t, desk.app, "付款步骤太多", protocol.TodoChange{})
	_, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubTodoChange, TodoID: mine.ID, Todo: &protocol.TodoChange{ReplacedBy: &secret.ID}})
	refused(t, "another boss's", err, "没有找到")
	if strings.Contains(err.Error(), "妈妈") {
		t.Errorf("told: %v", err)
	}
	by := func(id string) *protocol.TodoChange { return &protocol.TodoChange{ReplacedBy: &id} }
	theirs := desk.next(t, desk.blog, "写今天的", protocol.TodoChange{})
	_, err = l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubTodoChange, TodoID: theirs.ID, Todo: by(mine.ID)})
	refused(t, "another boss's here", err, "没有")

	// Box looks for itself, whatever a device says it found.
	ctx := context.Background()
	open := box.next(t, box.app, "登录按钮错位", protocol.TodoChange{})
	send := func(role protocol.TaskRole, id, title string) error {
		_, err := peerOf{l, "desk"}.Call(ctx, "d_box", protocol.HubCall{ID: "call_" + randHex(6),
			Caller:  protocol.HubCaller{TaskID: desk.boss.ID, Title: "x", Agent: protocol.AgentClaudeCode, Mode: protocol.PermissionAuto, Role: role, CategoryID: "work"},
			Request: protocol.AgentHubRequest{Action: protocol.HubTodoChange, TodoID: id, Todo: by(mine.ID)},
			Ref:     &protocol.TodoRef{ID: mine.ID, Title: title, DeviceID: "d_desk"}})
		return err
	}
	refused(t, "another boss's there", send(protocol.RoleBoss, secret.ID, "x"), "没有")
	if err := send("", open.ID, "x"); !isUserError(err) {
		t.Errorf("from one who is no boss: %v", err)
	}
	for _, id := range []string{secret.ID, open.ID} {
		if got := box.at(t, id); got.ReplaceAsk != nil || got.State != protocol.TodoNext {
			t.Errorf("%+v", got)
		}
	}
	if err := send(protocol.RoleBoss, open.ID, strings.Repeat("长", 3*todoTitle)); err != nil {
		t.Fatal(err)
	}
	if got := box.at(t, open.ID); got.ReplaceAsk == nil || utf8.RuneCountInString(got.ReplaceAsk.Title) > 2*todoTitle {
		t.Errorf("%+v", got.ReplaceAsk)
	}
}
