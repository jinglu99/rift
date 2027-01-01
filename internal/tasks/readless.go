package tasks

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"rift/internal/protocol"
)

// What the agent of a boss looks at stays in its conversation for good, so it gets what matters now and is told how to get
// the rest (decision 0295). A device with a Rift from before answers at length: that is cut here, by how it writes it.
// Nothing that waits for somebody, went wrong or was not checked is left out without saying so.
const (
	// recentDone is how many of what is over are listed with how they went, by themselves and for a search.
	recentDone  = 5
	recentFound = 5
	// openShown is how many of what is not over are listed in full, and namesShown how many more by name only.
	openShown  = 40
	namesFound = 20
	namesAll   = 200
	// putAside is how many of what is put aside or over on the board are listed by name.
	laterNamed = 60
	doneNamed  = 10
	// doneCounted is how far what is over is counted.
	doneCounted = 100
	// foundWhole is how many finds are few enough to be shown at length.
	foundWhole = 3
	// askShown is how long what a task was asked may be to be read with everything else, lastShown the same for the last
	// word, and askBegins how much is shown of one that is longer.
	askShown  = 400
	lastShown = 1500
	askBegins = 200
	readPage  = 12000
)

// allWord as the query lists everything by name: a word and no parameter, for conversations that go on with the
// description of a tool from before (decision 0287).
const allWord = "全部"

const (
	partAsk    = "ask"
	partLast   = "last"
	partAnswer = "answer"
)

var (
	// partOf is a task's id with what of it is to be read in full, such as t_1a2b#ask, and the page. It goes in the id for
	// the same reason.
	partOf    = regexp.MustCompile(`^\s*(t_[\w-]+)\s*[#＃]\s*([\p{Han}\w]+)\s*(?:[#＃]\s*(\d{1,4})\s*)?$`)
	partNames = map[string]string{"ask": partAsk, "要求": partAsk, "last": partLast, "answer": partAnswer, "回答": partAnswer, "全文": partAnswer}
	partWords = map[string]string{partAsk: "完整要求", partLast: "最近一次说的", partAnswer: "这一轮的完整回答"}
)

// lessOf has req answered in short, and takes apart what its agent wrote in the parameters there have always been.
func lessOf(req protocol.AgentHubRequest) protocol.AgentHubRequest {
	req.Brief, req.All, req.Part, req.Page = false, false, "", 0
	switch req.Action {
	case protocol.HubList, protocol.HubTodos:
		req.Brief = true
		if strings.Trim(strings.TrimSpace(req.Query), "“”\"'「」") == allWord {
			req.All, req.Query = true, ""
		}
	case protocol.HubRead:
		req.Brief = true
		if m := partOf.FindStringSubmatch(req.TaskID); m != nil {
			req.TaskID, req.Part = m[1], orElse(partNames[strings.ToLower(m[2])], m[2])
			req.Page, _ = strconv.Atoi(m[3])
		}
	}
	return req
}

func moreOf(id, part string) string { return "用 read_task，task_id 写 " + id + "#" + part }

// row is a task in a list, as this device knows it or as one with a Rift from before writes it.
type row struct {
	id, title, state string
	// more goes after the state in full, brief when only the name is given; card is the line after that.
	more, brief, card string
	// open means that it is at something, waits, went wrong or was not checked.
	open bool
}

func (r row) name() string { return fmt.Sprintf("- %s「%s」%s%s\n", r.id, r.title, r.state, r.brief) }
func (r row) full() string {
	return fmt.Sprintf("- %s「%s」%s%s\n", r.id, r.title, r.state, r.more) + r.card
}

// arranged lists rows, the latest first: what is open, then the last of what is over, and how many are left.
func arranged(rows []row, req protocol.AgentHubRequest) string {
	var open, over []row
	for _, r := range rows {
		if r.open {
			open = append(open, r)
		} else {
			over = append(over, r)
		}
	}
	recent, names := recentDone, 0
	switch {
	case req.All:
		recent, names = 0, namesAll
	case req.Query != "":
		recent, names = recentFound, namesFound
	case req.Project != "":
		recent = recentFound
	}
	var b strings.Builder
	full, rest := open[:min(len(open), openShown)], open[min(len(open), openShown):]
	if len(open) == 0 {
		b.WriteString("没有正在做、等人处理或停下的。\n")
	} else {
		fmt.Fprintf(&b, "## 还没了结的（%d 件）\n", len(open))
	}
	for _, r := range full {
		b.WriteString(r.full())
	}
	for _, r := range rest[:min(len(rest), names+namesFound)] {
		b.WriteString(r.name())
	}
	rest = rest[min(len(rest), names+namesFound):]
	if n := min(len(over), recent); n > 0 {
		b.WriteString("## 最近做完的\n")
		for _, r := range over[:n] {
			b.WriteString(r.full())
		}
		over = over[n:]
	}
	if n := min(len(over), names); n > 0 {
		b.WriteString("## 更早的，只列名字\n")
		for _, r := range over[:n] {
			b.WriteString(r.name())
		}
		over = over[n:]
	}
	if len(rest) > 0 {
		fmt.Fprintf(&b, "还没了结的还有 %d 件没列出（%s），用 project 或 query 分开查。\n", len(rest), tally(rest))
	}
	if len(over) > 0 {
		how := "要看其中一件，query 写它名字里的几个字；query 写“" + allWord + "”，只列名字。"
		if names > 0 {
			how = "把 query 写得更具体，或者加上 project 再查。"
		}
		fmt.Fprintf(&b, "更早的还有 %d 件没列出（%s）。%s\n", len(over), tally(over), how)
	}
	return b.String()
}

// tally counts rows by how they are.
func tally(rows []row) string {
	var order []string
	n := map[string]int{}
	for _, r := range rows {
		s, _, _ := strings.Cut(r.state, "，")
		if n[s]++; n[s] == 1 {
			order = append(order, s)
		}
	}
	for i, s := range order {
		order[i] = fmt.Sprintf("%s %d", s, n[s])
	}
	return strings.Join(order, "、")
}

// boardOf is what the board says of the tasks that do what is on it, and what waits there for room.
func (m *Manager) boardOf(ctx context.Context) (at map[string][]protocol.Todo, inLine []protocol.Todo, err error) {
	list, err := m.Board(ctx, "", 1, false)
	if err != nil {
		return nil, nil, err
	}
	at = map[string][]protocol.Todo{}
	for _, t := range list.Todos {
		if t.TaskID != "" && t.State == protocol.TodoDoing {
			// Two, when what it did before was taken up again after it had begun another.
			at[t.TaskID] = append(at[t.TaskID], t)
		}
		if t.State == protocol.TodoNext && lined(t) {
			inLine = append(inLine, t)
		}
	}
	return at, inLine, nil
}

// boardWord is what is still to be done about something on the board whose task has come to rest; empty when nothing is.
func boardWord(t protocol.Todo) string {
	switch t.Shows {
	case protocol.ColumnYou:
		word := orElse(waitWords[t.Wait], "等用户")
		if t.ReplaceAsk != nil {
			word = "等用户同意由另一件取代"
		}
		if t.Decide != nil && *t.Decide != "" {
			word += "，要用户定：" + *t.Decide
		}
		return word
	case protocol.ColumnFinished:
		return "还没检查，用户还不能用"
	}
	return ""
}

// rowOf is what a list has to say of t.
func (m *Manager) rowOf(ctx context.Context, from protocol.Task, me kin, t protocol.Task, board map[string][]protocol.Todo) (row, error) {
	r := row{id: t.ID, title: t.Title, state: statusWord(t)}
	c, err := m.opt.Store.Card(ctx, t.ID)
	if err != nil {
		return r, err
	}
	k := kinOf(t)
	if p := m.projectOf(k.place); p != "" {
		r.brief = "；项目 " + filepath.Base(p)
	}
	r.more = r.brief
	if t.Branch != "" {
		r.more += "；分支 " + t.Branch
	}
	switch {
	case k.parent == "" && k.parentDevice == "":
	case m.gave(from.ID, me, k):
		r.more += "；你派出的"
	default:
		r.more += "；由 " + k.parent + " 派出"
	}
	also := func(s string) {
		r.open = true
		r.more, r.brief = r.more+"；"+s, r.brief+"；"+s
	}
	things := board[t.ID]
	ended := false
	if len(things) == 0 {
		x, err := m.opt.Store.TodoOf(ctx, t.ID)
		ended = err == nil && endedSince(x, t)
	}
	switch t.Status {
	case protocol.TaskIdle:
		if c.Blocked != "" && !ended {
			r.open = true
		}
	case protocol.TaskError, protocol.TaskInterrupted:
		// What the user or its boss has ended on the board needs nobody any more.
		r.open = !ended
	default:
		r.open = true
	}
	for _, x := range things {
		if w := boardWord(x); w != "" && len(things) > 1 {
			also("「" + x.Title + "」" + w)
		} else if w != "" {
			also(w)
		}
	}
	if !atWorkNow(t.Status) && t.BackgroundRunning > 0 {
		also("后台还在跑")
	}
	if q, err := m.opt.Store.Queue(ctx, t.ID); err != nil {
		return r, err
	} else if len(q) > 0 {
		also(fmt.Sprintf("还有 %d 条消息排着", len(q)))
	}
	if w := m.claimed(t.ID); w != "" {
		also("正占着合并和完整检查：" + w)
	}
	when := "；" + m.ago(t.ActiveAt)
	r.more, r.brief = r.more+when, r.brief+when
	c.Did = c.Did[max(0, len(c.Did)-1):]
	shown := cardShown
	if t.Status == protocol.TaskIdle {
		// What it was going to do next is out of date.
		c.Next, shown = "", cardOver
	}
	r.card = briefCard(m.cardText(c, "  "), shown)
	return r, nil
}

// stopsWithin is how long it may take a task to stop once the user does not want what it does.
const stopsWithin = time.Minute

// endedSince is whether x, which t did, was ended after all that t was at: what came later is not settled by that.
func endedSince(x protocol.Todo, t protocol.Task) bool {
	if x.State != protocol.TodoDone && x.State != protocol.TodoDropped {
		return false
	}
	over, err := time.Parse(time.RFC3339Nano, x.DoneAt)
	last, lerr := time.Parse(time.RFC3339Nano, t.ActiveAt)
	if err != nil || lerr != nil {
		return false
	}
	if x.State == protocol.TodoDropped && t.Status == protocol.TaskInterrupted {
		// That itself is what stopped it.
		over = over.Add(stopsWithin)
	}
	return !over.Before(last)
}

func atWorkNow(s protocol.TaskStatus) bool {
	return s == protocol.TaskRunning || s == protocol.TaskWaiting
}

const (
	cardStuck = "卡在："
	// cardShown is how much of what a task says of itself is listed; what it is stuck on always is, as a whole.
	cardShown = 240
	// cardOver is the same for one that has come to rest.
	cardOver = 140
)

// briefCard cuts what cardText wrote, here or on another device.
func briefCard(line string, most int) string {
	line = strings.TrimRight(line, "\n")
	if line == "" {
		return ""
	}
	stuck := ""
	for _, before := range []string{"。", "："} {
		if i := strings.LastIndex(line, before+cardStuck); i >= 0 {
			line, stuck = line[:i+len(before)], line[i+len(before):]
			break
		}
	}
	return cutAt(line, most) + stuck + "\n"
}

// cutAt is clipped for a line that goes on.
func cutAt(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + cutMark
}

// listBriefly is hubListHere for an agent that wants what matters now.
func (m *Manager) listBriefly(ctx context.Context, from protocol.Task, me kin, req protocol.AgentHubRequest, want string, words []string, all []protocol.Task) (string, error) {
	board, inLine, err := m.boardOf(ctx)
	if err != nil {
		return "", err
	}
	var rows []row
	for _, t := range all {
		r, err := m.rowOf(ctx, from, me, t, board)
		if err != nil {
			return "", err
		}
		rows = append(rows, r)
	}
	cat := m.categoryOf(me)
	inLine = slices.DeleteFunc(inLine, func(t protocol.Todo) bool {
		return !m.looksAfter(cat, t.Project) && !m.ofBoss(t, cat) || want != "" && t.Project != want ||
			slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(strings.ToLower(t.Title), w) })
	})
	if len(rows)+len(inLine) == 0 {
		return "没有符合的任务。", nil
	}
	text := arranged(rows, req)
	if len(inLine) > 0 {
		var names []string
		for _, t := range inLine[:min(len(inLine), doneNamed)] {
			names = append(names, "「"+t.Title+"」")
		}
		more := ""
		if len(inLine) > len(names) {
			more = "等"
		}
		text += fmt.Sprintf("任务板上还有 %d 件在排队，没有开始：%s%s。用 list_todos 看。\n", len(inLine), strings.Join(names, ""), more)
	}
	return text + "\n" + notOrders, nil
}

// taskLine is how releases since 0.1.6 begin what they list of a task.
var taskLine = regexp.MustCompile(`^- (t_[\w-]+)「(.*)」(正在做|等用户处理|出错了|停下了|被打断了[^；]*|这一轮做完了)((?:；.*)?)$`)

const (
	cutList   = "个没列出，用 query 或 project 缩小范围。"
	olderHint = "「%s」上的 Rift 是旧版，不会说做完的里面哪些还没检查、在等用户看：用 list_todos 看。\n"
)

// listShortened is what listBriefly would make of the answer of a device with a Rift from before. A line it does not know
// stays as it is.
func listShortened(text, device string, req protocol.AgentHubRequest) string {
	var rows []row
	var other []string
	var at *row
	for l := range strings.Lines(text) {
		l = strings.TrimRight(l, "\n")
		if x := taskLine.FindStringSubmatch(l); x != nil {
			rows = append(rows, row{id: x[1], title: x[2], state: x[3], more: x[4], open: x[3] != "这一轮做完了" || strings.Contains(x[4], "；正占着")})
			at = &rows[len(rows)-1]
			at.brief = briefly(x[4])
			continue
		}
		switch {
		case at != nil && strings.HasPrefix(l, "  "):
			at.card += l + "\n"
		case strings.TrimSpace(l) == "" || l == notOrders:
			at = nil
		case at != nil && at.card != "" && !strings.HasSuffix(l, cutList):
			// A task may write more than a line of itself.
			at.card += l + "\n"
		default:
			at = nil
			other = append(other, l)
		}
	}
	if len(rows) == 0 {
		return text
	}
	for i, r := range rows {
		most := cardOver
		if r.open {
			most = cardShown
		}
		rows[i].card = briefCard(r.card, most)
		rows[i].open = r.open || strings.Contains(r.card, "。"+cardStuck) || strings.Contains(r.card, "："+cardStuck)
	}
	out := arranged(rows, req)
	if slices.ContainsFunc(rows, func(r row) bool { return !r.open }) {
		out += fmt.Sprintf(olderHint, device)
	}
	for _, l := range other {
		out += l + "\n"
	}
	return out + "\n" + notOrders
}

// briefly leaves of what an older device says after the state of a task the project and when that was.
func briefly(more string) (out string) {
	parts := strings.Split(more, "；")
	for i, p := range parts {
		if strings.HasPrefix(p, "项目 ") || strings.HasPrefix(p, "正占着") || i == len(parts)-1 && p != "" {
			out += "；" + p
		}
	}
	return out
}

// Of what stands on the board, how much of each kind of line an agent gets; what is not there is left out.
type lineLengths map[string]int

const (
	lineText, lineWhy, lineNote, lineResult = "说明", "为什么", "备注", "结果"
	lineUsual                               = 400
)

var (
	boardFull  = lineLengths{lineText: lineUsual, lineWhy: lineUsual, majorFor: lineUsual, lineNote: lineUsual, lineResult: lineUsual}
	boardFound = lineLengths{lineText: 2000, lineWhy: 2000, majorFor: 2000, lineNote: 2000, lineResult: 2000}
	// boardWaits is for what somebody has to do something about, boardGoes for what is being done or comes next.
	boardWaits = lineLengths{lineText: 120, majorFor: lineUsual, lineNote: 200, lineResult: 200}
	boardGoes  = lineLengths{lineText: 80, majorFor: lineUsual, lineNote: 120, lineResult: 120}
)

const (
	nowWaits = "等用户"
	nowGoes  = "正在做"
	nowEnds  = "已完成（任务做完了，还没检查，用户还不能用）"
	nowNext  = "接下来"
	nowLater = "暂时不做"
	nowOver  = "最近结束的"
)

func lengthsFor(column string) lineLengths {
	if column == nowGoes || column == nowNext {
		return boardGoes
	}
	return boardWaits
}

// thingName is one thing by its name, with what must not be missed of it.
func thingName(t protocol.Todo) string {
	out := fmt.Sprintf("- %s「%s」", t.ID, t.Title)
	switch {
	case t.Project != "":
		out += "；项目 " + filepath.Base(t.Project)
	case t.Place != nil:
		out += "；项目 " + t.Place.Name
	}
	if t.State == protocol.TodoDropped {
		out += "；" + userDropped
	}
	if t.State == protocol.TodoLater && t.Major != "" {
		out += "；重大"
	}
	if t.RemindAt != "" && t.State == protocol.TodoLater {
		out += "；" + t.RemindAt + " 提醒"
	}
	if t.Kept {
		out += "；用户拿回来的，只有他自己能结束"
	}
	return out + settledWord(t, 40) + "\n"
}

// namedOnly heads a column of which only the names are listed.
func namedOnly(column string, n int, more bool) string {
	count := fmt.Sprint(n)
	if more {
		count += " 件以上"
	} else {
		count += " 件"
	}
	return fmt.Sprintf("## %s（%s，只列名字，要看说明就用 query 写名字里的几个字）\n", column, count)
}

func notNamed(n int, more bool) string {
	if n <= 0 && !more {
		return ""
	}
	if n <= 0 {
		return "更早的没列出，用 query 查。\n"
	}
	if more {
		return fmt.Sprintf("还有 %d 件以上没列出，用 query 查；query 写“%s”，多列些名字。\n", n, allWord)
	}
	return fmt.Sprintf("还有 %d 件没列出，用 query 查；query 写“%s”，多列些名字。\n", n, allWord)
}

// column writes the things of one column in short.
func column(name string, list []protocol.Todo, more bool, req protocol.AgentHubRequest, few bool) string {
	if len(list) == 0 {
		if more {
			return "更早结束的没有都看过，要找其中一件，用 query 写它名字里的几个字。\n"
		}
		return ""
	}
	var b strings.Builder
	aside := name == nowLater || name == nowOver
	if aside && req.Query == "" {
		most := laterNamed
		if name == nowOver {
			most = doneNamed
		}
		if req.All {
			most = namesAll
		}
		b.WriteString(namedOnly(name, len(list), more))
		n := min(len(list), most)
		for _, t := range list[:n] {
			b.WriteString(thingName(t))
		}
		return b.String() + notNamed(len(list)-n, more)
	}
	lens, most := lengthsFor(name), openShown
	if aside {
		lens, most = boardFull, recentFound
	}
	if req.Query != "" {
		lens = boardFull
	}
	if few {
		lens = boardFound
	}
	// What came of it says more than what was to be done.
	come := maps.Clone(lens)
	if req.Query == "" {
		come[lineText] = 0
	}
	fmt.Fprintf(&b, "## %s（%d 件）\n", name, len(list))
	n := min(len(list), most)
	for _, t := range list[:n] {
		if t.Result != "" {
			b.WriteString(thingText(t, come))
			continue
		}
		b.WriteString(thingText(t, lens))
	}
	named := min(len(list)-n, namesFound)
	for _, t := range list[n : n+named] {
		b.WriteString(thingName(t))
	}
	if left := len(list) - n - named; left > 0 || more {
		b.WriteString(notNamed(left, more))
	}
	return b.String()
}

const boardHint = "说明只写了开头，要看一件的全部，用 query 写它名字里的几个字。\n"

var (
	boardHead = regexp.MustCompile(`^## (等用户|正在做|已完成（任务做完了，还没检查，用户还不能用）|接下来|暂时不做|最近结束的)$`)
	boardBit  = regexp.MustCompile(`^  (说明|为什么|重大，因为|备注|结果)：(.*)$`)
)

// boardShortened is what hubTodosHere would make in short of the answer of a device with a Rift from before. A line it does
// not know stays as it is.
func boardShortened(text string, req protocol.AgentHubRequest) string {
	if req.Query != "" {
		return text
	}
	type part struct {
		name  string
		lines []string
		n     int
	}
	var parts []part
	at := &part{}
	parts = append(parts, *at)
	at = &parts[0]
	cut := false
	for l := range strings.Lines(text) {
		l = strings.TrimRight(l, "\n")
		if x := boardHead.FindStringSubmatch(l); x != nil {
			parts = append(parts, part{name: x[1]})
			at = &parts[len(parts)-1]
			continue
		}
		if l == notOrders {
			parts = append(parts, part{})
			at = &parts[len(parts)-1]
		}
		if anyLine.MatchString(l) {
			at.n++
			if at.name == nowLater || at.name == nowOver {
				l = cutAt(l, 200)
			}
		}
		if x := boardBit.FindStringSubmatch(l); x != nil && at.name != "" {
			if at.name == nowLater || at.name == nowOver {
				continue
			}
			most := lengthsFor(at.name)[x[1]]
			if most == 0 {
				cut = true
				continue
			}
			if short := cutAt(x[2], most); short != x[2] {
				l, cut = "  "+x[1]+"："+short, true
			}
		}
		at.lines = append(at.lines, l)
	}
	var b strings.Builder
	for _, p := range parts {
		switch {
		case p.name == nowLater:
			b.WriteString(namedOnly(p.name, p.n, false))
		case p.name == nowOver:
			// It tells of no more than ten, and not that there are more.
			b.WriteString(namedOnly(p.name, p.n, p.n >= 10))
		case p.name != "":
			fmt.Fprintf(&b, "## %s（%d 件）\n", p.name, p.n)
		}
		for _, l := range p.lines {
			b.WriteString(l + "\n")
		}
	}
	out := strings.TrimRight(b.String(), "\n")
	if cut {
		out = boardHint + out
	}
	return out
}

// shorterFrom is what another device answered, in short: a Rift from before does not do that itself.
func shorterFrom(d protocol.Device, req protocol.AgentHubRequest, ans protocol.HubAnswer) string {
	if !req.Brief || ans.Brief {
		return ans.Text
	}
	switch req.Action {
	case protocol.HubList:
		return listShortened(ans.Text, d.Info.Name, req)
	case protocol.HubTodos:
		return boardShortened(ans.Text, req)
	case protocol.HubRead:
		return readShortened(ans.Text, d.Info.Name, req)
	}
	return ans.Text
}

// askedBriefly is what a task was asked, first and last, as far as that is short.
func askedBriefly(id string, asked []string) string {
	if len(asked) == 0 {
		return ""
	}
	one := func(head, text, part string, most, begins int) string {
		text = strings.TrimSpace(text)
		n := utf8.RuneCountInString(text)
		if n <= most {
			return "\n## " + head + "\n" + text + "\n"
		}
		return fmt.Sprintf("\n## %s（全文 %d 字，这里只有开头。要看完整的，%s）\n%s……\n", head, n, moreOf(id, part), strings.TrimSpace(string([]rune(text)[:begins])))
	}
	out := one("要求", asked[0], partAsk, askShown, askBegins)
	if len(asked) > 1 {
		out += one("最近一次说的", asked[len(asked)-1], partLast, lastShown, lastShown-300)
	}
	return out
}

func answeredBriefly(id, answer string, whole int) string {
	if answer == "" {
		return ""
	}
	short, left := gist(answer)
	out := "\n## 最近的回答"
	if left > 0 {
		out += fmt.Sprintf("（全文 %d 字，这里是结论和要处理的，略掉的 %d 字都标着“略”。要看全文，%s）", utf8.RuneCountInString(answer), left, moreOf(id, partAnswer))
	}
	out += "\n" + short + "\n"
	if before := whole - utf8.RuneCountInString(answer); before > smallGap {
		out += fmt.Sprintf("\n这一轮它在这之前还说过 %d 字，要看%s。\n", before, moreOf(id, partAnswer))
	}
	return out
}

// saidSince is all the agent of a conversation said since it was last written to.
func saidSince(talk []protocol.Event) string {
	var parts []string
	for i := len(talk) - 1; i >= 0 && talk[i].Type != protocol.EventUserMessage; i-- {
		if s := strings.TrimSpace(talk[i].Text); talk[i].Type == protocol.EventAssistantText && s != "" {
			parts = append(parts, s)
		}
	}
	slices.Reverse(parts)
	return strings.Join(parts, "\n\n")
}

// paged is one page of a part of a task that is read in full.
func paged(id, title, part, text, note string, page int) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", &UserError{"「" + title + "」还没有" + orElse(partWords[part], "这一段")}
	}
	pages := pagesOf(text, readPage)
	page = max(page, 1)
	if page > len(pages) {
		return "", &UserError{fmt.Sprintf("只有 %d 页", len(pages))}
	}
	out := fmt.Sprintf("「%s」%s", title, orElse(partWords[part], "那次交回的全文"))
	if len(pages) > 1 {
		out += fmt.Sprintf("，第 %d 页，共 %d 页", page, len(pages))
	}
	out += "\n\n" + strings.TrimSpace(pages[page-1]) + "\n"
	if page < len(pages) {
		out += fmt.Sprintf("\n后面还有，%s#%d\n", moreOf(id, part), page+1)
	} else if note != "" {
		out += "\n" + note + "\n"
	}
	return out + "\n" + notOrders, nil
}

// readPart is one part of a task here in full.
func readPart(t protocol.Task, talk []protocol.Event, req protocol.AgentHubRequest) (string, error) {
	asked := asks(talk)
	text := ""
	switch {
	case req.Part == partAnswer:
		text = saidSince(talk)
	case req.Part != partAsk && req.Part != partLast:
		return "", noPart(t.ID, req.Part)
	case len(asked) == 0:
	case req.Part == partAsk:
		text = asked[0]
	default:
		text = asked[len(asked)-1]
	}
	return paged(t.ID, t.Title, req.Part, text, "", req.Page)
}

func noPart(id, part string) error {
	return &UserError{"没有找到 " + id + "#" + part + "。它最近的完整回答，" + moreOf(id, partAnswer) + "；完整要求，" + moreOf(id, partAsk)}
}

const cutMark = "……（太长，后面省略）"

// readShortened is hubRead in short, or one part of it, made of the answer of a device with a Rift from before.
func readShortened(text, device string, req protocol.AgentHubRequest) string {
	const ask, last, answer = "\n## 要求\n", "\n## 最近一次说的\n", "\n## 最近的回答\n"
	head := strings.TrimSuffix(strings.TrimSpace(text), notOrders)
	// The first of each: a text that has such a line itself is then taken for more of an answer, which loses nothing.
	take := func(mark string) (string, bool) {
		before, after, ok := strings.Cut(head, mark)
		if ok {
			head = before
		}
		return strings.TrimSpace(after), ok
	}
	var asked []string
	said, spoke := "", false
	if i := strings.Index(head, ask); i >= 0 {
		top, rest := head[:i], head[i+len(ask):]
		head = rest
		said, spoke = take(answer)
		later, more := take(last)
		asked = []string{strings.TrimSpace(head)}
		if more {
			asked = append(asked, later)
		}
		head = top
	} else {
		said, spoke = take(answer)
	}
	if req.Part == "" {
		if len(asked) == 0 && !spoke {
			return text
		}
		return strings.TrimRight(head, "\n") + "\n" + askedBriefly(req.TaskID, asked) + answeredBriefly(req.TaskID, said, 0) + "\n" + notOrders
	}
	part := said
	switch {
	case req.Part == partAsk && len(asked) > 0:
		part = asked[0]
	case req.Part == partLast && len(asked) > 0:
		part = asked[len(asked)-1]
	case req.Part != partAnswer:
		part = ""
	}
	note := ""
	if strings.HasSuffix(part, cutMark) || strings.Contains(part, "省略的部分里还有这些图") {
		note = "「" + device + "」上的 Rift 是旧版，只给到这里。更新那台以后能看全。"
	}
	title := req.TaskID
	if a, b, ok := strings.Cut(strings.SplitN(head, "\n", 2)[0], "」"); ok && b != "" {
		title = strings.TrimPrefix(a, "「")
	}
	out, err := paged(req.TaskID, title, req.Part, part, note, req.Page)
	if err != nil {
		return err.Error()
	}
	return out
}

// resultHead is how tell begins what one task came to.
var resultHead = regexp.MustCompile(`^## 「.*」（(t_[\w-]+)(?:，在「.*」上)?）(.*)$`)

const stillAtIt = "还没做完，后台还在跑"

// cameTo is what one task came to, in a message that tells of several.
type cameTo struct{ task, head, body string }

// resultsOf takes such a message apart: what is before the first and after the last goes by itself.
func resultsOf(from []protocol.MessageFrom, text string) (before string, all []cameTo, after string) {
	ended := map[string]bool{stillAtIt: true}
	for _, w := range kindWords {
		ended[w] = true
	}
	if s, ok := strings.CutSuffix(text, notOrders); ok {
		text, after = s, notOrders
	}
	var b strings.Builder
	for l := range strings.Lines(text) {
		x := resultHead.FindStringSubmatch(strings.TrimRight(l, "\n"))
		if x == nil || !ended[x[2]] || !slices.ContainsFunc(from, func(f protocol.MessageFrom) bool { return f.TaskID == x[1] && isResult(f) }) {
			if len(all) == 0 {
				before += l
			} else {
				b.WriteString(l)
			}
			continue
		}
		if len(all) > 0 {
			all[len(all)-1].body = b.String()
			b.Reset()
		}
		all = append(all, cameTo{task: x[1], head: l})
	}
	if len(all) > 0 {
		all[len(all)-1].body = b.String()
	}
	return before, all, after
}

// refOf names the text of a report: whoever got it finds it again by that, whichever Rift it came from.
func refOf(body string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(body)))
	return hex.EncodeToString(sum[:4])
}

// shorter is what the agent gets of a message with results: the user, and riftd itself, have it in full.
func shorter(from []protocol.MessageFrom, text string) string {
	if slices.ContainsFunc(from, func(f protocol.MessageFrom) bool { return f.Edited }) {
		return text
	}
	before, all, after := resultsOf(from, text)
	var b strings.Builder
	b.WriteString(before)
	cut := false
	for _, r := range all {
		b.WriteString(r.head)
		short, left := gist(r.body)
		if left == 0 {
			b.WriteString(r.body)
			continue
		}
		cut = true
		fmt.Fprintf(&b, "【Rift 只给你结论和要处理的：全文 %d 字，略掉的 %d 字都标着“略”，用户那边是全的。要看全文，%s】\n\n%s\n\n",
			utf8.RuneCountInString(strings.TrimSpace(r.body)), left, moreOf(r.task, refOf(r.body)), short)
	}
	if !cut {
		return text
	}
	return b.String() + after
}

// readGiven is a report in full that a conversation of the same boss got from task id. It is kept there, so that the
// device it came from need not be on.
func (m *Manager) readGiven(ctx context.Context, from protocol.Task, me kin, req protocol.AgentHubRequest) (string, error) {
	talks := []string{from.ID}
	if me.bossy() && me.category != "" {
		talks = append(talks, m.idsWhere(func(t *task) bool {
			return t.kin.bossy() && t.kin.owner && t.kin.category == me.category && t.t.ID != from.ID
		})...)
	}
	for _, conv := range talks {
		evs, err := m.opt.Store.Mentions(ctx, conv, req.TaskID)
		if err != nil {
			return "", err
		}
		for _, ev := range slices.Backward(evs) {
			if ev.Type != protocol.EventUserMessage || len(ev.From) == 0 {
				continue
			}
			_, all, _ := resultsOf(ev.From, ev.Text)
			for _, r := range all {
				if r.task != req.TaskID || refOf(r.body) != strings.ToLower(req.Part) {
					continue
				}
				title := req.TaskID
				for _, f := range ev.From {
					if f.TaskID == req.TaskID {
						title = f.Title
					}
				}
				note := ""
				if strings.Contains(r.body, cutMark) {
					note = "交回来时就只有这么多。更后面的，" + moreOf(req.TaskID, partAnswer)
				}
				return paged(req.TaskID, title, req.Part, r.body, note, req.Page)
			}
		}
	}
	return "", noPart(req.TaskID, req.Part)
}
