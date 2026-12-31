package tasks

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A long result is cut for the agent that gets it, never for the user (decision 0295). What stays is decided by how the
// text is built and by words: its beginning, and all that may leave something to do. Whatever cannot be told stays.
const (
	// gistOver is how long, in characters, a text may be and still goes whole.
	gistOver = 2000
	// gistHead is how much of its beginning stays, whatever that says, and gistTail of its end.
	gistHead = 900
	gistTail = 400
	// gistWorth is what has to be saved for it to be cut at all.
	gistWorth = 600
	// smallGap is what is not worth leaving out by itself.
	smallGap = 60
	// aroundAsk is how long the part around a question may be and still stays whole.
	aroundAsk = 3000
)

// saidBefore stands between the conclusion of a report and what its agent had said on the way there.
const saidBefore = "## 在这之前说的"

var (
	listItem  = regexp.MustCompile(`^(\s*)(?:[-*+•]|\d{1,3}[.)、])\s+\S`)
	boldLine  = regexp.MustCompile(`^\*\*[^*]+\*\*[：:]?$`)
	fenceLine = regexp.MustCompile("^\\s*(`{3,}|~{3,})")
	shownFile = regexp.MustCompile(`!?\[[^\]\n]*\]\(` + attachmentURL.String() + `\)`)

	// matters is in what may leave something to do, or says that something is not as it should be. It is broad on purpose.
	matters = regexp.MustCompile(`没|未|无法|失败|出错|报错|错误|有错|异常|崩|坏[了掉]|漏|丢|卡[住在死]|阻塞|冲突|` +
		`不(对|行|能|通|了|到|确定|清楚|知道|支持|兼容|一致|同|稳|足|够|齐|全|敢|过|建议|保证)|(做|修|查|跑|看|装|连|合|改|说|认)不|` +
		`风险|警告|注意|小心|当心|问题|疑|隐患|待|等(你|您|用户|他|她|批准|确认|合并|发布|回)|需要|必须|务必|记得|建议|推荐|拿主意|拍板|` +
		`是否|要不要|能不能|可不可以|还(差|剩|缺|要|有|得)|剩下|遗留|接下来|下一步|后续|之后要|暂时|先放|除了|除外|例外|但|可惜|` +
		`超时|跳过|退回|回退|撤|中断|打断|停[在下]|手动|手工|密钥|令牌|密码|凭证|泄露|危险|误|偏差|偶发|只(在|能|验|测|跑|看|做)|` +
		`[?？❌✗✘⚠🔴🚫⛔]|\[ \]|` +
		`(?i:\b(not|never|none|fail\w*|error\w*|wrong|broken|break\w*|bugs?|issues?|problems?|risk\w*|warn\w*|conflict\w*|block\w*|stuck|miss\w*|skip\w*|todo|pending|un(verified|tested|able|clear|sure|known|resolved|finished)|cannot|need\w*|must|should|please|you|your|decide\w*|decision|choose|question\w*|remain\w*|but|however|except|time(d)? ?out\w*|crash\w*|revert\w*|abort\w*|without|flaky|incomplete)\b|n't\b)`)
	// concludes is in what sums up.
	concludes = regexp.MustCompile(`结论|结果(是|[：:])|^\W*结果$|总结|小结|总的来说|总之|一句话|做完了|已完成|完成了|都完成|搞定|(?i:\b(conclusions?|summary|results?|in short|tl;?dr|done)\b)`)
	// handles is in what one goes on with: a commit, a branch, an address.
	handles = regexp.MustCompile(`\b[0-9a-f]{7,40}\b|分支|提交|https?://|(?i:\b(branch|commit)\b)`)

	latinWord  = regexp.MustCompile(`[A-Za-z]+`)
	plainWords = regexp.MustCompile(`(?i)\b(the|and|to|is|are|of|in|for|it|with|was|on|this)\b`)

	// simpler makes the traditional characters of what matters looks for into the simplified ones.
	simpler = strings.NewReplacer("沒", "没", "過", "过", "驗", "验", "測", "测", "錯", "错", "誤", "误", "報", "报", "異", "异", "壞", "坏", "丟", "丢",
		"衝", "冲", "無", "无", "敗", "败", "風", "风", "險", "险", "問", "问", "題", "题", "請", "请", "選", "选", "決", "决", "確", "确", "認", "认",
		"還", "还", "個", "个", "結", "结", "論", "论", "總", "总", "議", "议", "後", "后", "續", "续", "暫", "暂", "時", "时", "須", "须", "務", "务",
		"記", "记", "單", "单", "讓", "让", "們", "们", "會", "会", "對", "对", "僅", "仅", "隻", "只", "鑰", "钥", "憑", "凭", "證", "证", "動", "动", "寫", "写", "帶", "带",
		"嗎", "吗", "麼", "么", "這", "这", "樣", "样", "處", "处", "點", "点", "劃", "划", "試", "试", "聯", "联", "齊", "齐", "穩", "稳", "夠", "够", "補", "补", "點頭", "点头")
)

// block is a part of a text that stays or goes as a whole: a paragraph, one item of a list with what is under it, a
// table, a piece of code, or a line that says what comes next.
type block struct {
	text string
	// level is that of a heading, 7 for a line that only leads to what follows, 0 for all else.
	level int
	// apart means that an empty line is before it.
	apart bool
	keep  bool
}

const leadLevel = 7

func blocksOf(text string) (out []block) {
	lines := strings.Split(text, "\n")
	apart := false
	blank := func(i int) bool { return strings.TrimSpace(lines[i]) == "" }
	fence := func(i int) int {
		mark := fenceLine.FindStringSubmatch(lines[i])[1]
		for j := i + 1; j < len(lines); j++ {
			if s := strings.TrimSpace(lines[j]); strings.HasPrefix(s, mark) && strings.Trim(s, mark[:1]) == "" {
				return j + 1
			}
		}
		return len(lines)
	}
	indent := func(s string) int { return len(s) - len(strings.TrimLeft(s, " \t")) }
	for i := 0; i < len(lines); {
		if blank(i) {
			apart = true
			i++
			continue
		}
		b, j := block{apart: apart && len(out) > 0}, i+1
		switch l := lines[i]; {
		case fenceLine.MatchString(l):
			j = fence(i)
		case headingLine.MatchString(l):
			b.level = len(strings.SplitN(strings.TrimSpace(l), " ", 2)[0])
			b.level = min(b.level, 6)
		case strings.HasPrefix(strings.TrimSpace(l), "|"):
			for j < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[j]), "|") {
				j++
			}
		case listItem.MatchString(l):
			own := indent(l)
			for j < len(lines) {
				k := j
				for k < len(lines) && blank(k) {
					k++
				}
				if k == len(lines) || k > j && indent(lines[k]) <= own {
					break
				}
				if indent(lines[k]) <= own && (listItem.MatchString(lines[k]) || headingLine.MatchString(lines[k]) || fenceLine.MatchString(lines[k])) {
					break
				}
				if j = k + 1; fenceLine.MatchString(lines[k]) {
					j = fence(k)
				}
			}
		default:
			for j < len(lines) && !blank(j) && !fenceLine.MatchString(lines[j]) && !headingLine.MatchString(lines[j]) && !listItem.MatchString(lines[j]) && !strings.HasPrefix(strings.TrimSpace(lines[j]), "|") {
				j++
			}
			if leads(strings.Join(lines[i:j], "\n")) {
				b.level = leadLevel
			}
		}
		b.text = strings.TrimRight(strings.Join(lines[i:j], "\n"), " \t\n")
		out = append(out, b)
		apart, i = false, j
	}
	return out
}

// leads is whether a paragraph only says what comes next, as a heading does.
func leads(s string) bool {
	s = strings.TrimSpace(s)
	bare := strings.TrimRight(s, "* ")
	if strings.HasSuffix(bare, "：") || strings.HasSuffix(bare, ":") || boldLine.MatchString(s) {
		return true
	}
	return !strings.Contains(s, "\n") && utf8.RuneCountInString(s) <= 20 && !strings.ContainsAny(s, "。！？；，.!?;,")
}

// under are the blocks from i that a heading or a leading line at i is about: up to the returned index.
func under(all []block, i int) int {
	j := i + 1
	for j < len(all) && (all[j].level == 0 || all[j].level > all[i].level) {
		j++
	}
	return j
}

func sizeOf(all []block) (n int) {
	for _, b := range all {
		n += utf8.RuneCountInString(b.text) + 1
	}
	return n
}

// asksSomebody is whether what s says is for the user to settle, or for whoever reads it.
func asksSomebody(s string) bool {
	return leavesToThem(s) || strings.ContainsAny(noWords.ReplaceAllString(s, " "), "?？")
}

// canTell is whether the words of a text are of a kind matters knows: Chinese or English.
func canTell(text string) bool {
	han, other := 0, 0
	for _, r := range text {
		switch {
		case unicode.Is(unicode.Han, r):
			han++
		case unicode.IsLetter(r) && !unicode.Is(unicode.Latin, r):
			other++
		}
	}
	words := len(latinWord.FindAllString(text, -1))
	if other*10 > han+words {
		return false
	}
	return han*3 > words || len(plainWords.FindAllString(text, -1))*12 > words
}

// gist is what of a long text an agent has to know at once: how it begins, what it comes to, and everything that may be
// left to do or went wrong, with a mark wherever something is left out. left is how many characters that were; 0 means
// that all of it is there.
func gist(text string) (short string, left int) {
	text = strings.TrimSpace(text)
	total := utf8.RuneCountInString(text)
	if total <= gistOver || !canTell(text) {
		return text, 0
	}
	all := blocksOf(text)
	keep := func(from, to int) {
		for i := max(0, from); i < min(to, len(all)); i++ {
			all[i].keep = true
		}
	}
	for i, n := 0, 0; i < len(all) && n < gistHead; i++ {
		all[i].keep = true
		n += sizeOf(all[i : i+1])
	}
	if !slices.ContainsFunc(all, func(b block) bool { return b.text == saidBefore }) {
		for i, n := len(all)-1, 0; i >= 0; i-- {
			if n += sizeOf(all[i : i+1]); n > gistTail {
				break
			}
			all[i].keep = true
		}
	}
	for i, b := range all {
		plain := simpler.Replace(b.text)
		end := i + 1
		if b.level > 0 {
			end = under(all, i)
		}
		if matters.MatchString(plain) {
			all[i].keep = true
			// The title of the whole says nothing of its parts.
			if sizeOf(all[i:end])*10 < total*6 {
				keep(i, end)
			}
		}
		if concludes.MatchString(plain) {
			all[i].keep = true
			for j, n := i+1, 0; j < end && n < gistHead; j++ {
				all[j].keep = true
				n += sizeOf(all[j : j+1])
			}
		}
		if asksSomebody(plain) {
			// What there is to choose from is before or after the question, and need not say so.
			from, to := i, len(all)
			for from > 0 && (all[from].level == 0 || all[from].level == leadLevel) {
				from--
			}
			if lv := all[from].level; lv > 0 && lv < leadLevel {
				to = under(all, from)
			}
			if sizeOf(all[from:to]) > aroundAsk {
				from, to = max(from, i-3), min(to, i+7)
			}
			keep(from, to)
		}
	}
	for i, n := 0, 0; i < len(all) && n < gistOver; i++ {
		size := sizeOf(all[i : i+1])
		if !all[i].keep && size <= 300 && handles.MatchString(all[i].text) {
			all[i].keep = true
		}
		if all[i].keep {
			n += size
		}
	}
	// What stays says under what.
	for i := range all {
		if !all[i].keep {
			continue
		}
		at := all[i].level
		if at == 0 {
			at = leadLevel + 1
		}
		for j := i - 1; j >= 0 && at > 1; j-- {
			if lv := all[j].level; lv > 0 && lv < at {
				all[j].keep, at = true, lv
			}
		}
	}
	for i := 0; i < len(all); {
		j := i
		for j < len(all) && !all[j].keep {
			j++
		}
		if j > i && sizeOf(all[i:j]) < smallGap {
			keep(i, j)
		}
		i = j + 1
	}
	var b strings.Builder
	var gone []string
	for i := 0; i < len(all); {
		if all[i].keep {
			if b.Len() > 0 {
				b.WriteString("\n")
				if all[i].apart || i > 0 && !all[i-1].keep {
					b.WriteString("\n")
				}
			}
			b.WriteString(all[i].text)
			i++
			continue
		}
		j := i
		for j < len(all) && !all[j].keep {
			j++
		}
		n := sizeOf(all[i:j])
		left += n
		fmt.Fprintf(&b, "\n\n（略 %d 字%s）", n, headingsIn(all[i:j]))
		for _, x := range all[i:j] {
			gone = append(gone, x.text)
		}
		i = j
	}
	if left < gistWorth || left*5 < total {
		return text, 0
	}
	short = b.String()
	if files := addressesIn(strings.Join(gone, "\n"), short); len(files) > 0 {
		short += "\n\n略掉的部分里还有这些图和附件：\n" + strings.Join(files, "\n")
	}
	return short, left
}

// headingsIn says what the first of the parts left out are about.
func headingsIn(all []block) string {
	var said []string
	for _, b := range all {
		if s := strings.Trim(b.text, "#*：: \t"); b.level > 0 && s != "" {
			said = append(said, "「"+clipped(strings.Join(strings.Fields(s), " "), 40)+"」")
		}
	}
	if len(said) == 0 {
		return ""
	}
	more := ""
	if len(said) > 4 {
		said, more = said[:4], "等"
	}
	return "：" + strings.Join(said, "") + more
}

// addressesIn are the images and files text has addresses of, as it shows them, without those short has as well.
func addressesIn(text, short string) (out []string) {
	has := map[string]bool{}
	for _, id := range imagesIn(short) {
		has[id] = true
	}
	for _, s := range shownFile.FindAllString(text, -1) {
		if id := imagesIn(s)[0]; !has[id] {
			has[id] = true
			out = append(out, s)
		}
	}
	for _, s := range attachmentURL.FindAllString(text, -1) {
		if id := imagesIn(s)[0]; !has[id] {
			has[id] = true
			out = append(out, s)
		}
	}
	return out
}

// pagesOf splits a text at the ends of lines into parts of no more than about n characters.
func pagesOf(text string, n int) (out []string) {
	var b strings.Builder
	size := 0
	for l := range strings.Lines(text) {
		r := []rune(l)
		if size > 0 && size+len(r) > n {
			out = append(out, b.String())
			b.Reset()
			size = 0
		}
		for len(r) > n {
			out = append(out, string(r[:n]))
			r = r[n:]
		}
		b.WriteString(string(r))
		size += len(r)
	}
	if size > 0 || len(out) == 0 {
		out = append(out, b.String())
	}
	return out
}
