package tasks

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"rift/internal/protocol"
)

// Whoever writes to a task again before it has seen what they wrote before puts one message in the place of those,
// instead of having them pile up (decision 0291).

// wrote is a message to a task that its sender takes to be waiting still.
type wrote struct {
	id, text string
	// back is set once the user took it back; old when it is from before riftd started, and what became of others since
	// the sender last heard is not known.
	back, old bool
}

const (
	headEnd   = "），不是用户直接说的】\n\n"
	wordsHead = "## 用户的原话\n"
	textHead  = "\n\n## 总管的说明\n"
	// shownBack is how much of the user's words, and of what the sender need not write again, it is shown.
	shownBack = 2000
)

// noteBody is what a task reads of a message from another: who it is from, what the user said, oldest first, and text.
func noteBody(from protocol.Task, said []string, text string) string {
	return "【来自 Rift 里的任务「" + from.Title + "」（" + from.ID + headEnd + quoted(said, text)
}

// quoted puts the user's own words before what a boss makes of them, so that nothing is lost on the way.
func quoted(said []string, text string) string {
	switch len(said) {
	case 0:
		return text
	case 1:
		return wordsHead + said[0] + textHead + text
	}
	var b strings.Builder
	for i, s := range said {
		fmt.Fprintf(&b, "## 用户的原话（分几次说的，按先后，第 %d 次）\n%s\n\n", i+1, s)
	}
	return strings.TrimSuffix(b.String(), "\n\n") + textHead + text
}

// partsOf takes a message of a task apart again: the user's words in it and what its sender wrote.
func partsOf(q protocol.QueuedMessage) (said []string, text string) {
	_, body, ok := strings.Cut(q.Text, headEnd)
	if !ok {
		return nil, q.Text
	}
	if said = q.From[0].Said; said != nil {
		if len(said) == 0 {
			return nil, body
		}
		return said, strings.TrimPrefix(body, quoted(said, ""))
	}
	// Queued by a Rift from before, which did not note where the words end.
	if rest, ok := strings.CutPrefix(body, wordsHead); ok {
		if words, text, ok := strings.Cut(rest, textHead); ok {
			return []string{words}, text
		}
	}
	return nil, body
}

// notesOf are the messages in queue that the task sender wrote. One the user has changed is theirs since.
func notesOf(queue []protocol.QueuedMessage, sender string) []protocol.QueuedMessage {
	return slices.DeleteFunc(slices.Clone(queue), func(q protocol.QueuedMessage) bool {
		return len(q.From) != 1 || q.From[0].TaskID != sender || q.From[0].Kind != protocol.MessageNote || q.From[0].Edited
	})
}

// merged is what of notes goes on in the one message that takes their place: the user's words, the images and whether
// the sender hears what comes of it.
func merged(notes []protocol.QueuedMessage, said []string, refs []protocol.AttachmentRef) ([]string, []protocol.AttachmentRef, bool) {
	words, all, asks := []string{}, []protocol.AttachmentRef(nil), false
	add := func(list []string) {
		for _, s := range list {
			if !slices.Contains(words, s) {
				words = append(words, s)
			}
		}
	}
	for _, q := range notes {
		old, _ := partsOf(q)
		add(old)
		all, asks = append(all, q.Attachments...), asks || q.From[0].Asks
	}
	add(said)
	var once []protocol.AttachmentRef
	for _, r := range append(all, refs...) {
		if !slices.ContainsFunc(once, func(o protocol.AttachmentRef) bool { return o.ID == r.ID }) {
			once = append(once, r)
		}
	}
	return words, once, asks
}

// missed is what became, without sender knowing, of what it takes to be waiting for a task with this queue. Caller holds
// o.mu.
type missed struct {
	seen, back []string
	edited     []protocol.QueuedMessage
	unsure     bool
}

func (o *task) missed(sender string, queue []protocol.QueuedMessage) (out missed) {
	for _, w := range o.wrote[sender] {
		i := slices.IndexFunc(queue, func(q protocol.QueuedMessage) bool { return q.ID == w.id })
		switch {
		case i >= 0 && queue[i].From[0].Edited:
			out.edited = append(out.edited, queue[i])
		case i >= 0:
			out.unsure = out.unsure || w.old
		case w.back:
			out.back = append(out.back, w.text)
		default:
			out.seen = append(out.seen, w.text)
		}
	}
	return out
}

func (x missed) any() bool { return len(x.seen)+len(x.back)+len(x.edited) > 0 }

// short says so to a sender whose message went all the same.
func (x missed) short() string {
	out := ""
	if n := len(x.seen); n > 0 {
		out += fmt.Sprintf("你之前发的 %d 条它已经看到了。", n)
	}
	if n := len(x.back); n > 0 {
		out += fmt.Sprintf("你之前发的 %d 条被用户撤回了，它不会看到。", n)
	}
	if n := len(x.edited); n > 0 {
		out += fmt.Sprintf("你之前发的 %d 条被用户改过，照他改的留着。", n)
	}
	return out
}

// knows notes that sender has been told how it stands with what it wrote to o. Caller holds o.mu.
func (o *task) knows(sender string, queue []protocol.QueuedMessage) {
	var now []wrote
	for _, q := range notesOf(queue, sender) {
		now = append(now, wrote{id: q.ID, text: written1(q)})
	}
	if o.wrote == nil {
		o.wrote = map[string][]wrote{}
	}
	if o.wrote[sender] = now; now == nil {
		delete(o.wrote, sender)
	}
}

// recalls is knows for all that wait as riftd starts.
func (o *task) recalls(queue []protocol.QueuedMessage) {
	for _, q := range queue {
		if len(q.From) == 1 && q.From[0].Kind == protocol.MessageNote && !q.From[0].Edited {
			if o.wrote == nil {
				o.wrote = map[string][]wrote{}
			}
			o.wrote[q.From[0].TaskID] = append(o.wrote[q.From[0].TaskID], wrote{id: q.ID, text: written1(q), old: true})
		}
	}
}

// userTook notes that the user took a queued message back. Caller holds o.mu.
func (o *task) userTook(id string) {
	for _, list := range o.wrote {
		for i := range list {
			list[i].back = list[i].back || list[i].id == id
		}
	}
}

// written1 is what the sender of q wrote in it, without the addresses images have where it went: they are none of its own.
func written1(q protocol.QueuedMessage) string {
	_, text := partsOf(q)
	if len(q.Attachments) > 0 {
		if at := strings.LastIndex(text, picturesHead); at >= 0 {
			text = text[:at]
		}
	}
	return attachmentURL.ReplaceAllString(text, "图会自动带过去")
}

// handBack is what a sender is told whose message was not sent, for it to write one that takes the place of notes.
func handBack(x missed, notes []protocol.QueuedMessage) string {
	var b strings.Builder
	b.WriteString("这条没有发出，也没有排队。\n")
	list := func(head string, texts []string) {
		if len(texts) == 0 {
			return
		}
		fmt.Fprintf(&b, "\n%s\n", fmt.Sprintf(head, len(texts)))
		for _, s := range texts {
			b.WriteString("- " + clipped(s, shownBack) + "\n")
		}
	}
	list("你之前发的 %d 条它已经看到了，不要再写一遍：", x.seen)
	list("用户撤回了你发的 %d 条，它不会看到，不要照着再发：", x.back)
	var edited []string
	for _, q := range x.edited {
		_, body, ok := strings.Cut(q.Text, headEnd)
		if !ok {
			body = q.Text
		}
		edited = append(edited, body)
	}
	list("用户改过你发的 %d 条，现在算用户的，照他改的留着，你不用再说：", edited)
	if len(notes) == 0 {
		b.WriteString("\n接下来：只写它还不知道的，当作补充再发一次，不带 withdraw。")
		return b.String()
	}
	fmt.Fprintf(&b, "\n你之前发的 %d 条它还没看到，全文如下：\n", len(notes))
	for i, q := range notes {
		said, _ := partsOf(q)
		fmt.Fprintf(&b, "\n### 第 %d 条\n%s\n", i+1, written1(q))
		for _, s := range said {
			b.WriteString("（里面带着用户的原话：" + clipped(s, shownBack) + "）\n")
		}
		if n := len(q.Attachments); n > 0 {
			fmt.Fprintf(&b, "（里面带着 %d 个附件）\n", n)
		}
	}
	b.WriteString("\n接下来：不要一条条往后排。把上面还有效的和这次要说的写成完整的一条，放进 text，带上 withdraw: true 再发一次。" +
		"Rift 会一次换掉上面这几条，排在原来最早那条的位置，它只看到新的这一条。用户的原话、图和引用会自动带过去，不用抄，也不要把你写的说成用户说的。\n" +
		"只有和上面互不相关、要分开做的，才把这条原样再发一次，带上 apart: true（工具说明里没写这个参数也能用）。")
	return b.String()
}

// place puts a message in o's queue where the first of notes is and drops all of them, or behind everything when there
// are none. Caller holds o.mu.
func (m *Manager) place(ctx context.Context, o *task, notes []protocol.QueuedMessage, from protocol.MessageFrom, body string, refs []protocol.AttachmentRef) (string, error) {
	id := "q_" + randHex(8)
	if len(notes) == 0 {
		_, err := m.opt.Store.EnqueueFrom(ctx, o.t.ID, id, body, []protocol.MessageFrom{from}, refs...)
		return id, err
	}
	var ids []string
	for _, q := range notes {
		ids = append(ids, q.ID)
	}
	if err := m.opt.Store.ReplaceQueued(ctx, o.t.ID, ids, protocol.QueuedMessage{ID: id, Text: body, From: []protocol.MessageFrom{from}, Attachments: refs}); err != nil {
		return "", err
	}
	// The user may have wanted one of them said once o has stopped.
	next := slices.DeleteFunc(slices.Clone(o.next), func(x string) bool { return slices.Contains(ids, x) })
	if len(next) < len(o.next) {
		o.next = append(next, id)
	}
	return id, nil
}

// viaBoss tells a task that is no boss how something gets into o's turn all the same: the boss decides on it, who sees
// what everybody is at.
func (m *Manager) viaBoss(me kin, o *task) string {
	id := ""
	if role, ok := m.givenBy(me); me.device == "" && me.parent != "" && ok && role.Bossy() {
		_, id = m.hears(me)
	} else {
		_, id = m.theBoss(orElse(m.categoryOf(me), m.categoryOf(o.kin)), "")
	}
	if id == "" || id == o.t.ID {
		return ""
	}
	return "真的等不到它做完这一轮，就用 message_task 告诉总管（" + id + "），写清：要插给哪个任务（" + o.t.ID + "）、要它现在停下或改掉什么、为什么等不得。由总管决定要不要替你插进去；它插了，你就把排着的这条用 withdraw 撤回。"
}
