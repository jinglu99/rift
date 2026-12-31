package tasks

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"rift/internal/protocol"
)

// tools is what this device has.
func (m *Manager) tools(ctx context.Context) protocol.DeviceTools {
	if m.opt.Tools == nil {
		return protocol.DeviceTools{Tools: []protocol.DeviceTool{}}
	}
	return m.opt.Tools(ctx)
}

// Capabilities is what this device has, for its owner.
func (m *Manager) Capabilities(ctx context.Context) protocol.DeviceTools { return m.tools(ctx) }

func toolKey(t protocol.DeviceTool) string { return string(t.Kind) + ":" + t.Name }

// usable is whether an agent of a kind can use t; empty stands for any agent.
func usable(t protocol.DeviceTool, agent protocol.AgentKind) bool {
	return !t.Off && (t.Agents == nil || agent == "" || slices.Contains(t.Agents, agent))
}

// others is whether t is only for tasks of other categories than this one.
func (m *Manager) others(t protocol.DeviceTool, category string) bool {
	if t.Kind != protocol.ToolSkill && t.Kind != protocol.ToolMCP {
		return false
	}
	cs := m.keptFor(toolKey(t))
	return len(cs) > 0 && !slices.ContainsFunc(cs, func(c protocol.Category) bool { return c.ID == category })
}

// lacks says which of needs a task of category with this agent would not find here; empty when it has all.
func (m *Manager) lacks(ctx context.Context, category string, agent protocol.AgentKind, needs []string) string {
	if len(needs) == 0 {
		return ""
	}
	have := m.tools(ctx).Tools
	var out []string
	for _, need := range needs {
		need = strings.TrimSpace(need)
		var hit *protocol.DeviceTool
		var near []string
		_, bare, kinded := strings.Cut(need, ":")
		if !kinded {
			bare = need
		}
		for i, t := range have {
			switch {
			case strings.EqualFold(toolKey(t), need):
				hit = &have[i]
			case strings.Contains(strings.ToLower(t.Name), strings.ToLower(bare)) && len(near) < 3:
				near = append(near, toolKey(t))
			}
		}
		switch {
		case hit == nil && len(near) > 0:
			out = append(out, "没有 "+need+"（相近的有 "+strings.Join(near, "、")+"）")
		case hit == nil:
			out = append(out, "没有 "+need)
		case m.others(*hit, category):
			out = append(out, need+" 只给别的总管用")
		case hit.Off:
			out = append(out, need+" 装了但没打开，要用户到设置里打开")
		case !usable(*hit, agent):
			out = append(out, "这个 Agent 用不了 "+need)
		}
	}
	return strings.Join(out, "；")
}

// refuses says why a task of me's category cannot be done in the project at dir here; empty when it can.
func (m *Manager) refuses(ctx context.Context, from protocol.Task, me kin, req protocol.AgentHubRequest) string {
	category := m.categoryOf(me)
	if err := m.outside(category, "", ""); err != nil {
		return err.Error()
	}
	agent, provider := m.workerOf(from, req)
	if _, ok := m.adapters[agent]; !ok {
		return "没有这个 Agent"
	}
	if err := m.beyondLimit(me, agent, provider); err != nil {
		return err.Error()
	}
	if provider != "" {
		if err := m.providerUsable(ctx, Creator{}, agent, provider, category); err != nil {
			return err.Error()
		}
	}
	return m.lacks(ctx, category, agent, req.Needs)
}

// workerOf is the agent work goes to, and the provider when that goes on with the one of whoever gives it.
func (m *Manager) workerOf(from protocol.Task, req protocol.AgentHubRequest) (protocol.AgentKind, string) {
	if req.Agent == "" || req.Agent == from.Agent {
		return from.Agent, from.ProviderID
	}
	return req.Agent, ""
}

// placeHere finds the project another device means.
func (m *Manager) placeHere(me kin, p protocol.HubPlace) (string, error) {
	mine := m.reach(me)
	if p.Path != "" {
		if i := slices.IndexFunc(mine, func(x protocol.Project) bool { return x.Path == p.Path }); i >= 0 {
			return mine[i].Path, nil
		}
		return "", &UserError{noProject}
	}
	if p.Repo == "" {
		if p.Name == "" {
			return "", &UserError{"没有这个项目"}
		}
		if len(matching(p.Name, mine)) == 0 {
			return "", &UserError{noProject}
		}
		return m.findProject(p.Name, mine)
	}
	for _, x := range mine {
		if r := m.repoAt(x.Path); r.remote == p.Repo && r.dir == p.RepoDir {
			return x.Path, nil
		}
	}
	for _, x := range m.opt.Workdirs.Projects() {
		if m.repoAt(x.Path).remote == p.Repo {
			return "", &UserError{"有这个项目，但那里没把它归给同一个总管"}
		}
	}
	return "", &UserError{"没有这个项目"}
}

// placeOf is how other devices can tell the project at dir.
func (m *Manager) placeOf(dir string) protocol.HubPlace {
	r := m.repoAt(dir)
	return protocol.HubPlace{Repo: r.remote, RepoDir: r.dir}
}

const toolsListed = 40

// describeHere tells an agent what this device has; words narrow the tools down.
func (m *Manager) describeHere(ctx context.Context, me kin, query string) string {
	category := m.categoryOf(me)
	var b strings.Builder
	if m.outside(category, "", "") != nil {
		return "不能做你这个总管的事\n"
	}
	if n, err := m.atWork(ctx); err == nil {
		fmt.Fprintf(&b, "正在跑 %d 个任务\n", n)
	}
	var names []string
	for _, p := range m.reach(me) {
		names = append(names, p.Name)
	}
	fmt.Fprintf(&b, "项目：%s\n", orElse(strings.Join(names, "、"), "没有"))
	if me.bossy() && m.opt.Bosses != nil {
		var free []string
		for _, p := range m.projectsHere(category, me.device != "") {
			if p.Hold == protocol.HoldNone {
				free = append(free, p.Name)
			}
		}
		if len(free) > 0 {
			fmt.Fprintf(&b, "没有总管的项目：%s\n", strings.Join(free, "、"))
		}
	}
	b.WriteString(m.describeTools(m.tools(ctx).Tools, category, query))
	return b.String()
}

// describeTools tells which of tools there are for tasks of category.
func (m *Manager) describeTools(tools []protocol.DeviceTool, category, query string) string {
	var b strings.Builder
	words := strings.Fields(strings.ToLower(query))
	counts := map[protocol.ToolKind]int{}
	shown := 0
	for _, t := range tools {
		if m.others(t, category) {
			continue
		}
		counts[t.Kind]++
		text := strings.ToLower(toolKey(t) + " " + t.Note)
		few := t.Kind == protocol.ToolSystem || t.Kind == protocol.ToolOther
		if len(words) == 0 && !few || slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) }) {
			continue
		}
		if shown++; shown > toolsListed {
			continue
		}
		fmt.Fprintf(&b, "- %s", toolKey(t))
		if t.Note != "" {
			fmt.Fprintf(&b, "：%s", clipped(strings.Join(strings.Fields(t.Note), " "), 120))
		}
		switch {
		case t.Off:
			b.WriteString("（没打开）")
		case len(t.Agents) == 1:
			fmt.Fprintf(&b, "（只有 %s 能用）", t.Agents[0])
		}
		b.WriteString("\n")
	}
	if shown > toolsListed {
		fmt.Fprintf(&b, "还有 %d 个没列出，把 query 写具体些\n", shown-toolsListed)
	}
	if len(words) == 0 {
		fmt.Fprintf(&b, "技能 %d 个、MCP %d 个、命令 %d 个，用 query 查有没有需要的\n", counts[protocol.ToolSkill], counts[protocol.ToolMCP], counts[protocol.ToolCommand])
	} else if shown == 0 {
		b.WriteString("没有符合的工具\n")
	}
	return b.String()
}

// atWork counts the tasks at work here.
func (m *Manager) atWork(ctx context.Context) (int, error) {
	all, err := m.opt.Store.Tasks(ctx)
	n := 0
	for _, t := range all {
		if t.Status == protocol.TaskRunning || t.Status == protocol.TaskWaiting {
			n++
		}
	}
	return n, err
}
