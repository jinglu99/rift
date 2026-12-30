package tasks

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"rift/internal/protocol"
)

const (
	cleanLookWait = 45 * time.Second
	cleanDoWait   = 3 * time.Minute
)

var errNotAsked = &UserError{"这一轮不是用户说的话引起的，用户也没有打开自动清理，现在不能清"}

// hubClean shows a boss what its tasks are done with on all of the user's devices, and cleans what the rules let go. Each
// device looks after its own: one that is away or too old is left as it is.
func (m *Manager) hubClean(ctx context.Context, from protocol.Task, me kin, asked bool, req protocol.AgentHubRequest) (string, error) {
	req.Asked = asked
	here, err := m.hubCleanHere(ctx, me, req)
	var no *UserError
	// What may not be cleaned here may not be elsewhere: another device may not know yet that it was turned off.
	if err != nil && (m.opt.Peers == nil || !errors.As(err, &no) || errors.Is(err, errNotAsked)) {
		return "", err
	}
	if err != nil {
		here = no.Msg
	}
	category := m.categoryOf(me)
	open, closed := m.reachable(category)
	if len(open)+len(closed) == 0 {
		if err != nil {
			return "", err
		}
		return here + cleanEnd, nil
	}
	wait := cleanLookWait
	if req.Clean {
		wait = cleanDoWait
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	said := make([]string, len(open))
	var wg sync.WaitGroup
	for i, d := range open {
		if !d.Info.Cleans {
			said[i] = "需要更新 Rift 才能清理，先留着"
			continue
		}
		wg.Go(func() {
			ans, err := m.opt.Peers.Call(ctx, d.Info.DeviceID, protocol.HubCall{ID: "call_" + randHex(12), Caller: m.callerOf(from, me, category, ""), Request: req})
			var no *UserError
			switch {
			case err == nil:
				said[i] = strings.TrimSpace(ans.Text)
			case errors.As(err, &no):
				said[i] = no.Msg
			default:
				said[i] = "没有回应，不确定清了没有，稍后再看"
			}
		})
	}
	wg.Wait()
	var b strings.Builder
	b.WriteString("# 这台设备\n" + strings.TrimSpace(here) + "\n")
	for i, d := range open {
		fmt.Fprintf(&b, "\n# 「%s」\n%s\n", d.Info.Name, said[i])
	}
	for _, c := range closed {
		if c != unlisted {
			c += "，它上面的先不清"
		}
		b.WriteString("\n" + c + "\n")
	}
	return b.String() + cleanEnd, nil
}

const cleanEnd = "\n清理后会话在“已归档”里，能找回。因为会丢东西而没清的，只有用户能清：请用户在电脑上点你对话右上角的“清理”，在那里自己勾选。"

// hubCleanHere is that for the tasks on this device.
func (m *Manager) hubCleanHere(ctx context.Context, me kin, req protocol.AgentHubRequest) (string, error) {
	category := m.categoryOf(me)
	if err := m.cleanFor(category); err != nil || !me.bossy() {
		return "", errNoClean
	}
	c, ok := m.opt.Bosses.Get(category)
	if !ok || c.Clean == nil {
		return "", errNoClean
	}
	by := protocol.CleanedByRift
	if req.Asked {
		by = protocol.CleanedByBoss
	}
	if req.Clean && !req.Asked && !c.Clean.On {
		return "", errNotAsked
	}
	// What only looks tells how it would go if the user asked for it.
	rule := by
	if !req.Clean {
		rule = protocol.CleanedByBoss
	}
	var may, not []string
	var gone []protocol.CleanOutcome
	for _, j := range m.judgeAll(ctx, category, moreRules(c).Match) {
		if len(req.TaskIDs) > 0 && !slices.Contains(req.TaskIDs, j.t.ID) {
			continue
		}
		name := fmt.Sprintf("- %s「%s」", j.t.ID, j.t.Title)
		why := m.keeps(j, c, rule)
		switch {
		case why != "":
			not = append(not, name+"："+why)
		case !req.Clean:
			may = append(may, name)
		default:
			o := m.cleanOne(context.WithoutCancel(ctx), category, j.t.ID, by, false, func(j judged, now protocol.Category) string { return m.keeps(j, now, by) })
			if o.Done {
				gone = append(gone, o)
			} else {
				not = append(not, name+"："+o.Why)
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return "", &UserError{"没能在限定的时间里看完，稍后再试"}
	}
	var parts []string
	switch {
	case len(gone) > 0:
		parts = append(parts, "已清理"+cleanedText(gone)+"。")
	case req.Clean:
		parts = append(parts, "没有清理任何任务。")
	case len(may) > 0:
		parts = append(parts, "可以清理的：\n"+strings.Join(may, "\n"))
	default:
		parts = append(parts, "没有可以直接清理的任务。")
	}
	if len(not) > 0 {
		list := not
		if len(list) > hubListed {
			list = append(slices.Clone(list[:hubListed]), fmt.Sprintf("还有 %d 个没列出", len(not)-hubListed))
		}
		parts = append(parts, "先不清的，和原因：\n"+strings.Join(list, "\n"))
	}
	auto := "自动清理没有打开，用户可以在电脑上的“设置 → 总管”里打开。"
	if c.Clean.On {
		auto = "自动清理开着。"
	}
	return strings.Join(append(parts, auto), "\n\n"), nil
}
