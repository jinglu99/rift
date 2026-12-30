package tasks

import (
	"context"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"rift/internal/protocol"
	"rift/internal/store"
)

const claimWhat = 100

// claim is the turn of one task at what a project has only one of: the branch everything is merged into, the full
// check, the build. It is not kept on disk: nothing goes on over a restart of riftd that could still hold it.
type claim struct {
	holder, title, what string
	since               time.Time
	// waiting are the tasks to tell once it is free.
	waiting []string
}

// hubClaim gives the task the turn in its project, or says who has it.
func (m *Manager) hubClaim(from protocol.Task, me kin, text string) (string, error) {
	what := strings.Join(strings.Fields(text), " ")
	if what == "" || utf8.RuneCountInString(what) > claimWhat {
		return "", &UserError{fmt.Sprintf("用 1 到 %d 个字说明要做什么", claimWhat)}
	}
	project := m.projectOf(me.place)
	if project == "" {
		return "", &UserError{"这个任务不在项目里，不需要占"}
	}
	t, err := m.lock(from.ID)
	if err != nil {
		return "", err
	}
	defer t.mu.Unlock()
	// Its turn may have ended while the call was under way, and nobody would let go for it.
	if !active(t) {
		return "", ErrAgentToken
	}
	m.claimMu.Lock()
	defer m.claimMu.Unlock()
	c := m.claims[project]
	switch {
	case c == nil:
		m.claims[project] = &claim{holder: from.ID, title: from.Title, what: what, since: m.now()}
	case c.holder == from.ID:
		c.what = what
	default:
		if !slices.Contains(c.waiting, from.ID) {
			c.waiting = append(c.waiting, from.ID)
		}
		return fmt.Sprintf("现在不行：「%s」（%s）%s开始在做：%s。\n它放开后 Rift 会叫你，不要自己反复查看。可以先做别的，没有别的就结束这一轮。",
			c.title, c.holder, m.ago(c.since.UTC().Format(time.RFC3339Nano)), c.what), nil
	}
	return "占住了，这台设备上现在只有你在做。它只管这台设备上的任务：别的设备上有没有人在合并，先用 list_tasks 看一眼。做完用 release_shared 放开；你停下来时也会自动放开。", nil
}

func (m *Manager) hubRelease(ctx context.Context, id string) (string, error) {
	if !m.letGo(ctx, id) {
		return "", &UserError{"你没有占着什么"}
	}
	return "已放开。", nil
}

// claimed says what id has the turn at; empty when it has none.
func (m *Manager) claimed(id string) string {
	m.claimMu.Lock()
	defer m.claimMu.Unlock()
	for _, c := range m.claims {
		if c.holder == id {
			return c.what
		}
	}
	return ""
}

// letGo ends the turn id has, if it has one, and tells those who wait for it. They ask again, whoever comes first: one
// that was stopped or deleted meanwhile must not get a turn it would never end. Caller holds no task's lock.
func (m *Manager) letGo(ctx context.Context, id string) bool {
	m.claimMu.Lock()
	var was *claim
	for p, c := range m.claims {
		if c.holder == id {
			was = c
			delete(m.claims, p)
		}
	}
	m.claimMu.Unlock()
	if was == nil {
		return false
	}
	for _, w := range was.waiting {
		if err := m.tellFree(ctx, was, w); err != nil {
			log.Printf("task %s: tell it that it can go on: %v", w, err)
		}
	}
	return true
}

func (m *Manager) tellFree(ctx context.Context, c *claim, waiter string) error {
	t, err := m.lock(waiter)
	if err != nil {
		return nil // deleted
	}
	defer t.mu.Unlock()
	// The user stopped it, or it broke down: it asks again when they have it go on.
	if t.t.Archived || t.paused || t.userStopped() || t.t.Status == protocol.TaskInterrupted || t.t.Status == protocol.TaskError {
		return nil
	}
	// It has told whoever gave it the work that it waits; what comes of it now is news again.
	if t.kin.parent != "" {
		if err := m.opt.Store.SetOwed(ctx, waiter); err != nil {
			return err
		}
	}
	from := protocol.MessageFrom{TaskID: c.holder, Title: c.title, Kind: protocol.MessageNote}
	_, _, err = m.pass(ctx, t, store.Stop{}, from, fmt.Sprintf("【来自 Rift，不是用户说的】「%s」（%s）已经放开了：%s。\n你还需要的话，再用 claim_shared 占一次，占到了再做。", c.title, c.holder, c.what))
	return err
}
