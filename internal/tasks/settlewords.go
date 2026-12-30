package tasks

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"rift/internal/protocol"
)

// Whether some words of the user can end a thing on the board is decided here by fixed words, not by a model: whatever is
// in doubt is not taken for a yes, and the boss asks (decision 0271).

// clause is a part of a message up to a comma or a stop, and asks when that is a question mark.
type clause struct {
	text     string
	from, to int
	asks     bool
}

func clausesOf(text string) []clause {
	var out []clause
	from := 0
	add := func(to int, asks bool) {
		if s := strings.TrimSpace(text[from:to]); s != "" {
			out = append(out, clause{s, from, to, asks || asksItself.MatchString(s)})
		} else if asks && len(out) > 0 {
			out[len(out)-1].asks = true
		}
	}
	for i, r := range text {
		if strings.ContainsRune("，,。.！!？?；;：:、~～…\n ", r) {
			// 0.1.9 and 3.5 are one word.
			if r == '.' && i+1 < len(text) && text[i+1] >= '0' && text[i+1] <= '9' {
				continue
			}
			add(i, r == '？' || r == '?')
			from = i + len(string(r))
		}
	}
	add(len(text), false)
	return out
}

var (
	asksItself = regexp.MustCompile(`(吗|呢|么|没有|是不是|能不能|可不可以|行不行|对不对|好不好)$|^(是不是|能不能|可不可以|怎么|为什么|为啥|什么时候)`)
	turns      = regexp.MustCompile(`但|不过|可是|只是|除了|就是还|还要|还得|还差|还缺|还有(点|个|些)?(问题|毛病|小)|如果|要是|等.{0,12}(再|以后|之后)|先.{0,8}再|还是(有|会|不|太|很)|有点|有些|再(改|调|看|试|确认|加|想)|改(成|为|一下|下)|换成`)
	refuses    = regexp.MustCompile(`不(行|对|好|可以|能用|正常|太|够|满意|喜欢|是|要|想|通过)|没(好|修好|通过|做好|弄好|改好|试|看)|还没|(^|[^特级区性类])别|有问题|先不|不做|先放`)
	noProblem  = regexp.MustCompile(`没有?(什么|啥)?(问题|毛病)|没毛病|不错|不用(改|管|再|动)[^，,。]{0,4}`)
	putsAside  = regexp.MustCompile(`先(不|别|放|搁|停|缓)|不做|不急|放着|放一放|搁置|暂时(不|别|放)|以后再|后面再|回头再|改天再|下次再|晚点再|再说`)
	approves   = regexp.MustCompile(`(?i)可以|没有?(什么|啥)?问题|没毛病|好用|正常|通过|\bok\b|搞定|行了|(^|，)行，|不错|满意|好了|能用|修好`)
	agreesOnly = regexp.MustCompile(`^(是|是的|对|对的|嗯|嗯嗯|没错|对对)$`)
	// goesOn is a yes to what is next, not to what was tried.
	goesOn = regexp.MustCompile(`可以(先)?(做|写|开始|开工|合|发|派|装|试|推|改|上|继续|接着|安排|动手|删)`)
	tried  = regexp.MustCompile(`试|用过|用了|用着|用起来|能用|好用|正常|看过|看了|没有?(什么|啥)?问题|好了|修好`)
	drawn  = regexp.MustCompile(`图|画|稿|样子|设计|方案|截屏|截图|界面`)
	inAll  = regexp.MustCompile(`都|全部|所有|两件|三件|几件|一起|按推荐`)
	// pointless are letters no word that names something is made of.
	pointless = "的了是我你他她它们这那哪不没就也都在能会有可以要说看个一二三两几上下来去到和与或跟用做好先再还吗呢么怎什把被让给对行试过已经时候点些很太更最"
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
}

// letters is s without what does not tell two texts apart: how much space there is.
func letters(s string) string { return strings.Join(strings.Fields(s), " ") }

// covered are the clauses of s's message that its words are in, and what comes right after them.
func (s spoken) covered() (in []clause, next string) {
	at := strings.LastIndex(s.message, s.words)
	end := at + len(s.words)
	for _, c := range clausesOf(s.message) {
		switch {
		case c.from < end && c.to > at:
			in = append(in, c)
		case c.from >= end && next == "":
			next = c.text
		}
	}
	return in, next
}

// doubt is why s cannot end what t is, or put it aside, whatever it is about; empty when it can.
func (s spoken) doubt(to protocol.TodoState) string {
	in, next := s.covered()
	if len(in) == 0 {
		return "这几个字看不出意思"
	}
	all := ""
	for _, c := range in {
		if c.asks {
			return "用户那句是在问，不是定下来"
		}
		all += c.text + "，"
	}
	if turns.MatchString(noProblem.ReplaceAllString(all, "")) && !(to == protocol.TodoLater && putsAside.MatchString(all)) || next != "" && turnsFirst(next) {
		return "用户那句后面还有别的要求或条件"
	}
	aside := putsAside.MatchString(all)
	switch {
	case to == protocol.TodoLater && !aside:
		return "看不出用户是说先不做"
	case to == protocol.TodoDone && (aside || refuses.MatchString(noProblem.ReplaceAllString(all, ""))):
		return "用户那句不是说它可以了"
	}
	return ""
}

func turnsFirst(s string) bool {
	at := turns.FindStringIndex(s)
	return at != nil && at[0] == 0
}

// unclear is why nobody can tell that s is about t; empty when it is.
func (s spoken) unclear(t thingNamed, others []thingNamed) string {
	const ask = "看不出用户说的是不是这一件"
	in, _ := s.covered()
	part := ""
	for _, c := range in {
		part += c.text + "，"
	}
	this, other := calls(part, t, others)
	switch {
	case this:
		return ""
	case other:
		return "用户那句说的是另一件"
	}
	if quoted := s.quoted(); len(quoted) > 0 {
		if !slices.ContainsFunc(quoted, func(k string) bool { return !t.is(k) }) {
			return ""
		}
		if !slices.ContainsFunc(quoted, t.is) {
			return "用户引用的是另一件"
		}
	}
	if this, other = calls(s.message, t, others); this && !other {
		return ""
	} else if other && !this {
		return ask
	}
	if !slices.ContainsFunc(s.about, t.is) {
		return ask
	}
	if slices.ContainsFunc(s.about, func(k string) bool { return !t.is(k) }) && !inAll.MatchString(part) {
		return "你上一条说了几件，" + ask
	}
	return ""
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

// untried is why s does not say that the user tried t and is content; empty when it does.
func (s spoken) untried(t thingNamed, others []thingNamed) string {
	in, _ := s.covered()
	part := ""
	for _, c := range in {
		part += c.text + "，"
	}
	only := len(s.about) > 0 && !slices.ContainsFunc(s.about, func(k string) bool { return !t.is(k) })
	switch {
	case agreesOnly.MatchString(strings.Trim(s.message, "。.！!~ ")) && only && asksIfTried(s.reply):
		return ""
	case !approves.MatchString(part):
		return "看不出用户是说试过、可以了"
	case goesOn.MatchString(part):
		return "用户是同意接着做，不是说试过了"
	case drawn.MatchString(part) && !drawn.MatchString(t.title):
		return "用户说的像是图或方案，不是做好的功能"
	}
	if this, _ := calls(s.message, t, others); this || tried.MatchString(s.message) {
		return ""
	}
	if only && asksIfTried(s.reply) {
		return ""
	}
	return "用户只说了可以，看不出是试过了"
}

// asksIfTried is whether a yes to reply can only mean that what it is about was tried: it says that this can be done, and
// asks nothing else.
func asksIfTried(reply string) bool {
	for _, c := range clausesOf(reply) {
		if c.asks && !tried.MatchString(c.text) && !approves.MatchString(c.text) {
			return false
		}
	}
	return strings.Contains(reply, "试")
}
