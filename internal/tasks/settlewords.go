package tasks

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"rift/internal/protocol"
)

// Whether some words of the user can end a thing on the board is decided here by fixed words, not by a model: whatever is
// in doubt is not taken for a yes, and the boss asks (decision 0271).

// clause is a part of a text up to a comma or a stop, in the line of that number; marked when that is a question mark,
// and asks when it reads like a question anyway. plain is text with the names of things blotted out: a name says nothing
// about what the user thinks.
type clause struct {
	text, plain    string
	from, to, line int
	asks, marked   bool
}

func clausesOf(text string, named ...thingNamed) []clause {
	plain := text
	for _, t := range named {
		// A shorter name may be a word like any other.
		if title := letters(t.title); utf8.RuneCountInString(title) > 3 {
			plain = strings.ReplaceAll(plain, title, strings.Repeat("_", len(title)))
		}
	}
	var out []clause
	from, line := 0, 0
	add := func(to int, marked bool) {
		if s := strings.TrimSpace(plain[from:to]); s != "" {
			asks := marked || asksItself.MatchString(noProblem.ReplaceAllString(s, ""))
			out = append(out, clause{text[from:to], s, from, to, line, asks, marked})
		} else if marked && len(out) > 0 {
			out[len(out)-1].asks, out[len(out)-1].marked = true, true
		}
	}
	for i, r := range plain {
		if strings.ContainsRune("，,。.！!？?；;：:、~～…\n ", r) {
			// 0.1.9 and 3.5 are one word.
			if r == '.' && i+1 < len(plain) && plain[i+1] >= '0' && plain[i+1] <= '9' {
				continue
			}
			add(i, r == '？' || r == '?')
			from = i + len(string(r))
			if r == '\n' {
				line++
			}
		}
	}
	add(len(plain), false)
	return out
}

var (
	asksItself = regexp.MustCompile(`(吗|呢|么|没有?)$|(可以|行|好|对|能)不$|(可以|行|好|没问题|正常|能用)了?吧$|谁|哪|什么|怎么|咋|为啥|多少|几(时|点|天|号)|何时|是否|是不是|能不能|可不可以|行不行|对不对|好不好|要不要|有没有|会不会|用不用|该不该|需不需要|算不算`)
	// asksAgain is a question that is all about what was said right before it.
	asksAgain = regexp.MustCompile(`^(是|对|行|可以|没错|确定)?了?(吗|吧|么|呢|不)?$`)
	turns     = regexp.MustCompile(`但|不过|可是|只是|可惜|然而|除了|就是(还|有|太|会|不|没|少|缺)|还(要|得|差|缺|需|想)|还有(点|个|些)?(问题|毛病|小)|的话|如果|要是|假如|等.{0,12}(再|就|以后|之后)|先.{0,8}再|还是(有|会|不|太|很|没|打|报|卡|要|得)|有点|有些|稍微|再(改|调|看|试|确认|加|想|等|来|做|弄|换|补)|[改修弄做合发装测换搞].{0,3}[完好]了?(就|再|才|以后|之后)|改(成|为|一下|下)|换(成|个|一)|[大小深浅高低粗细快慢宽窄亮暗长短多少]一?(点|些)|最好|希望`)
	refuses   = regexp.MustCompile(`不(行|对|好|可以|能|正常|太|够|满意|喜欢|是|要|想|通过|同意|赞成|合适|知道|清楚|确定|怎么|理想|一样|应该|建议)|没(好|修好|通过|做好|弄好|改好|试|测|用|看|说|同意|答应|生效|反应|变|装|更新|收到|找到)|还没|(^|[^特级区类])别|有(问题|毛病)|先(不|放)|不做|不用了|不了|打不开|算了|取消|作废|一般|凑合|看看|试试|想想|考虑|研究|(晚点|等下|待会|一会|回头|明天|改天|有空|下午|晚上|抽空)(我|再|去|来)?.{0,2}(看|试|说|弄|测)([^了过]|$)`)
	// noProblem are words of content that hold one of the words above.
	noProblem = regexp.MustCompile(`没有?(什么|啥)?(问题|毛病|意见|不对的?|要改的?)|没有?(看|发现|遇到|碰到)出?(什么|啥)?(问题|毛病|异常|不对)|没毛病|不错|不好意思|不(用|要)再?(改|管|动)[^，,。]{0,4}`)
	putsAside = regexp.MustCompile(`先(不|别|放|搁|停|缓)|不做|不急|放着|放一放|搁置|暂时(不|别|放)|以后再|后面再|回头再|改天再|下次再|晚点再|再说`)
	// longAgo is what is no longer so, unless it is about what was said or is still to come.
	longAgo    = regexp.MustCompile(`^(以前|之前|原来|原先|本来|昨天|刚才|刚开始|一开始)[^说提讲还]*$`)
	hearsay    = regexp.MustCompile(`(^|[^按照依])[你他她它](刚才|刚刚|之前|上次|前面)?(说|讲|写)`)
	approves   = regexp.MustCompile(`(?i)可以|没有?(什么|啥)?问题|没毛病|好用|正常|通过|\bok\b|搞定|行了|(^|，)行，|不错|满意|好了|能用|修好`)
	agreesOnly = regexp.MustCompile(`^(是|是的|对|对的|嗯|嗯嗯|没错|对对)$`)
	barely     = regexp.MustCompile(`(?i)^(可以|好|行|嗯|是|对|ok|没问题|同意)+[的了啊呀哦]*$`)
	// goesFurther is a yes to what is next, not to what was tried; goAhead says so by itself.
	goesFurther = regexp.MustCompile(`可以(先)?(做|写|开始|开工|合|发|派|装|试|推|改|上|继续|接着|安排|动手|删|再|等|放|给|让|交|关|跑|测|加|换|调|弄|处理|提交|更新|升级|部署)`)
	goAhead     = regexp.MustCompile(`^(那|就|那就|你)?(先)?(合(并|进|入|吧|了|到|上|$)|发(布|版|吧|了|出|$)|上线|部署|继续|接着|开始|开工|动手)`)
	guesses     = regexp.MustCompile(`应该|估计|大概|可能|基本|差不多|大致|理论上|目测|看着|看起来|看样子|好像|貌似`)
	// didTry says that the user had it in their hands, worksWell only that it does what it should.
	didTry    = regexp.MustCompile(`试(过|了|下来|完)|测(过|了|试过|完)|用(过|了|着|下来)|跑(过|了|通)|体验(过|了)|验(过|证过)|看(过|了)`)
	worksWell = regexp.MustCompile(`好用|能用|正常|修好`)
	drawn     = regexp.MustCompile(`图|画|稿|样子|设计|方案|截屏|界面`)
	// asksTried and asksNext tell the questions of a boss apart.
	asksTried = regexp.MustCompile(`试|可以了|没问题|好用|正常|能用|怎么样`)
	asksNext  = regexp.MustCompile(`合|发布|发版|继续|接着|下一步|开始|开工|顺便|另外|要不要|派|部署|上线|删`)
	// swaps is about one thing done instead of another.
	swaps = regexp.MustCompile(`取代|代替|替代|顶替|接着做|合并|并[到进入]`)
	inAll = regexp.MustCompile(`都|全部|所有|两件|三件|几件|一起|按推荐`)
	// pointless are letters no word that names something is made of, vague the words that could be of anything.
	pointless = "的了是我你他她它们这那哪不没就也都在能会有可以要说看个一二三两几上下来去到和与或跟用做好先再还吗呢么怎什把被让给对行试过已经时候点些很太更最"
	vague     = []string{"问题", "通过", "正常", "满意", "搞定", "功能", "版本", "效果", "结果", "任务", "东西", "事情", "现在", "今天", "昨天", "明天", "感觉", "觉得", "应该", "真的", "直接", "修复", "优化", "支持", "增加", "新增", "调整", "检查", "测试", "确认", "更新", "完成", "自动", "用户", "页面", "界面", "显示", "打开", "rift", "app"}
	asciiWord = regexp.MustCompile(`[A-Za-z0-9]{3,}`)
)

// namesIn are the words of text that may name something: neighbouring letters, and whole words of other scripts.
func namesIn(text string) map[string]bool {
	out := map[string]bool{}
	for _, w := range asciiWord.FindAllString(text, -1) {
		out[strings.ToLower(w)] = true
	}
	var last rune
	for _, r := range text {
		if !unicode.Is(unicode.Han, r) || strings.ContainsRune(pointless, r) {
			last = 0
			continue
		}
		if last != 0 {
			out[string([]rune{last, r})] = true
		}
		last = r
	}
	for _, w := range vague {
		delete(out, w)
	}
	return out
}

// thingNamed is something the user may mean. keys are the ids of it and of its task.
type thingNamed struct {
	keys  []string
	title string
}

func (t thingNamed) is(key string) bool { return key != "" && slices.Contains(t.keys, key) }

// calls is whether text has a word of t's title that none of the titles of others has, and names the same the other way.
func calls(text string, t thingNamed, others []thingNamed) (this, other bool) {
	said, mine := namesIn(text), namesIn(t.title)
	theirs := map[string]bool{}
	for _, o := range others {
		for w := range namesIn(o.title) {
			theirs[w] = true
		}
	}
	for w := range said {
		this = this || mine[w] && !theirs[w]
		other = other || theirs[w] && !mine[w]
	}
	return this, other
}

// spoken is a message of the user, with the part of it a boss goes by, and what the boss had said right before.
type spoken struct {
	message, words string
	quotes         []protocol.Quote
	reply          string
	// about are the keys of all that reply was about.
	about []string
	// others is what else the user may mean, known what else there is on the board.
	others, known []thingNamed
	// over is what they may mean although it is settled by now. It only ever keeps something from being taken away: what
	// they say of it is no word on another thing, and takes back none either.
	over []thingNamed
}

func (s spoken) all() []thingNamed { return slices.Concat(s.others, s.over) }

// letters is s without what does not tell two texts apart: how much space there is.
func letters(s string) string { return strings.Join(strings.Fields(s), " ") }

// lettersByLine is letters, but keeps the lines apart. Both are as long.
func lettersByLine(s string) string {
	var out []string
	for line := range strings.Lines(s) {
		if line = letters(line); line != "" {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

// covered are the clauses of s's message that its words are in, and those next to them, which may take something back:
// in the same line or right after, unless they plainly speak of something else than t.
func (s spoken) covered(t thingNamed) (in, near []clause) {
	at := strings.LastIndex(strings.ReplaceAll(s.message, "\n", " "), s.words)
	end := at + len(s.words)
	all := clausesOf(s.message, append([]thingNamed{t}, s.others...)...)
	for i, c := range all {
		if c.from < end && c.to > at {
			if next := i + 1; next < len(all) && all[next].asks && asksAgain.MatchString(all[next].plain) {
				c.asks = true
			}
			in = append(in, c)
		}
	}
	if len(in) == 0 {
		return nil, nil
	}
	first, last := in[0], in[len(in)-1]
	after := false
	for _, c := range all {
		if c.to > first.from && c.from < last.to {
			continue
		}
		next := c.from >= last.to && !after
		after = after || next
		if !next && (c.line < first.line || c.line > last.line) {
			continue
		}
		if this, other := calls(c.text, t, s.others); !other || this {
			near = append(near, c)
		}
	}
	return in, near
}

func textIn(cs []clause) string {
	out := ""
	for _, c := range cs {
		out += strings.TrimSpace(c.text) + "，"
	}
	return out
}

func plainIn(cs []clause) string {
	out := ""
	for _, c := range cs {
		out += c.plain + "，"
	}
	return out
}

// quotedIn is whether words are only between quotation marks in s: then it is what somebody else said.
func quotedIn(s, words string) bool {
	at := strings.LastIndex(s, words)
	for _, q := range [][2]string{{"“", "”"}, {"「", "」"}, {"『", "』"}, {"‘", "’"}} {
		if open := strings.LastIndex(s[:at], q[0]); open >= 0 && !strings.Contains(s[open:at], q[1]) && strings.Contains(s[at+len(words):], q[1]) {
			return true
		}
	}
	return strings.Count(s[:at], `"`)%2 == 1 && strings.Contains(s[at+len(words):], `"`)
}

// doubt is why s cannot end t, or put it aside, whatever else it is about; empty when it can.
func (s spoken) doubt(t thingNamed, to protocol.TodoState) string {
	in, near := s.covered(t)
	if len(in) == 0 {
		return "这几个字看不出意思"
	}
	if slices.ContainsFunc(in, func(c clause) bool { return c.asks }) {
		return "用户那句是在问，不是定下来"
	}
	all := plainIn(in)
	if quotedIn(strings.ReplaceAll(s.message, "\n", " "), s.words) || hearsay.MatchString(all) {
		return "用户那句是在转述别人的话"
	}
	aside, all := putsAside.MatchString(all), noProblem.ReplaceAllString(all, "")
	const more = "用户那句前后还有别的要求或条件"
	if turns.MatchString(all) && !(to == protocol.TodoLater && aside) {
		return more
	}
	switch {
	case to == protocol.TodoLater && !aside:
		return "看不出用户是说先不做"
	case to == protocol.TodoDone && (aside || refuses.MatchString(all)):
		return "用户那句不是说它可以了"
	}
	for _, c := range near {
		rest := noProblem.ReplaceAllString(c.plain, "")
		switch {
		case longAgo.MatchString(rest):
		case to == protocol.TodoLater && (putsAside.MatchString(rest) || strings.HasPrefix(rest, "等")):
		case turns.MatchString(rest), to == protocol.TodoDone && refuses.MatchString(rest):
			return more
		}
	}
	return ""
}

// unclear is why nobody can tell that s is about t; empty when it is.
func (s spoken) unclear(t thingNamed) string {
	const ask = "看不出用户说的是不是这一件"
	in, _ := s.covered(t)
	part := textIn(in)
	this, other := calls(part, t, s.all())
	switch {
	case this:
		return ""
	case other:
		return "用户那句说的是另一件"
	}
	if quoted := s.quoted(); len(quoted) > 0 {
		if s.quotesOnly(t) {
			return ""
		}
		if !slices.ContainsFunc(quoted, t.is) {
			return "用户引用的是另一件"
		}
	}
	if this, other = calls(s.message, t, s.all()); this && !other {
		return ""
	} else if other && !this {
		return ask
	}
	if _, other = calls(part+textIn(s.leadsTo(t)), t, s.known); other {
		return "用户那句说的像是任务板上的另一件"
	}
	if !slices.ContainsFunc(s.about, t.is) {
		return ask
	}
	if !s.onlyNow(t) && !inAll.MatchString(part) {
		return "你上一条说了几件，" + ask
	}
	if barely.MatchString(strings.Trim(s.message, "。.！!~ ")) {
		if len(s.asksOf(t)) > 1 {
			return "你上一条问了不止一处，" + ask
		}
	}
	return ""
}

// leadsTo are the parts of s's message around its words, and all before them in whichever line: what a mere yes is about may
// be named there. A question names what they ask about.
func (s spoken) leadsTo(t thingNamed) (out []clause) {
	in, near := s.covered(t)
	if len(in) == 0 {
		return nil
	}
	for _, c := range clausesOf(s.message) {
		if c.to <= in[0].from {
			out = append(out, c)
		}
	}
	return slices.DeleteFunc(append(out, near...), func(c clause) bool { return c.asks })
}

// only is whether what the boss said right before is about t alone.
func (s spoken) only(t thingNamed) bool {
	return len(s.about) > 0 && !slices.ContainsFunc(s.about, func(k string) bool { return !t.is(k) })
}

// onlyNow is only, with what is settled since counted in.
func (s spoken) onlyNow(t thingNamed) bool {
	return s.only(t) && !slices.ContainsFunc(s.over, func(o thingNamed) bool { return namesIt(s.reply, o) })
}

// quoted are the tasks that what the user quoted is about.
func (s spoken) quoted() []string {
	var out []string
	for _, q := range s.quotes {
		for _, m := range taskNamed.FindAllStringSubmatch(q.Text, -1) {
			out = append(out, m[1])
		}
	}
	return out
}

func (s spoken) quotesOnly(t thingNamed) bool {
	quoted := s.quoted()
	return len(quoted) > 0 && !slices.ContainsFunc(quoted, func(k string) bool { return !t.is(k) })
}

// untried is why s does not say that the user tried t and is content; empty when it does.
func (s spoken) untried(t thingNamed) string {
	in, near := s.covered(t)
	part := plainIn(in)
	around := part + plainIn(near)
	if agreesOnly.MatchString(strings.Trim(s.message, "。.！!~ ")) && s.onlyNow(t) && s.askedIfTried(t) {
		return ""
	}
	tried := didTry.MatchString(around)
	named, _ := calls(s.message, t, s.all())
	named = named || s.quotesOnly(t)
	switch {
	case !approves.MatchString(part):
		return "看不出用户是说试过、可以了"
	case goesFurther.MatchString(part):
		return "用户是同意接着做，不是说试过了"
	case drawn.MatchString(around) && !tried && !drawn.MatchString(t.title):
		return "用户说的像是图或方案，不是做好的功能"
	case guesses.MatchString(around):
		return "用户是在猜，不是说试过了"
	case tried:
		return ""
	case !named && slices.ContainsFunc(near, func(c clause) bool { return goAhead.MatchString(c.plain) }):
		return "用户是同意接着做，不是说试过了"
	case s.askedElse(t, named):
		return "你上一条还问了别的，看不出用户答的是哪个"
	case named || worksWell.MatchString(part) || s.onlyNow(t) && s.askedIfTried(t):
		return ""
	}
	return "用户只说了可以，看不出是试过了"
}

// plain is whether s speaks of t itself while the board asks whether something else may be done instead of it. To name it
// is enough unless the boss asked the same right before.
func (s spoken) plain(t thingNamed, to protocol.TodoState) bool {
	in, near := s.covered(t)
	if swaps.MatchString(plainIn(in)) {
		return false
	}
	if to == protocol.TodoDone && didTry.MatchString(plainIn(in)+plainIn(near)) {
		return true
	}
	this, _ := calls(s.message, t, s.all())
	return (this || s.quotesOnly(t)) && !slices.ContainsFunc(s.asksOf(t), func(c clause) bool { return swaps.MatchString(c.plain) })
}

// asksOf are the questions in what the boss said right before.
func (s spoken) asksOf(t thingNamed) []clause {
	// How to try something is full of 看看有没有, which asks nobody.
	return slices.DeleteFunc(clausesOf(s.reply, append([]thingNamed{t}, s.others...)...), func(c clause) bool { return !c.marked })
}

func askedTried(c clause) bool {
	return asksTried.MatchString(c.plain) && !asksNext.MatchString(c.plain)
}

// askedElse is whether the boss had asked something else than how trying t went, which the answer may be to. Of what else
// it told of, that does not matter to an answer that names t.
func (s spoken) askedElse(t thingNamed, named bool) bool {
	return slices.ContainsFunc(s.asksOf(t), func(c clause) bool {
		if askedTried(c) {
			return false
		}
		this, _ := calls(c.text, t, s.others)
		return !named || this || s.only(t)
	})
}

// askedIfTried is whether a yes to what the boss said can only mean that t was tried: it says that this can be done, and
// asks nothing else.
func (s spoken) askedIfTried(t thingNamed) bool {
	return strings.Contains(s.reply, "试") && !s.askedElse(t, false)
}
