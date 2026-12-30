package tasks

import (
	"strings"
	"testing"

	"rift/internal/protocol"
)

var (
	icon    = thingNamed{[]string{"todo_icon", "t_icon"}, "新图标用哪版"}
	plugins = thingNamed{[]string{"todo_plugins", "t_plugins"}, "插件市场要不要做"}
	pay     = thingNamed{[]string{"todo_pay", "t_pay"}, "付款页改版"}
	white   = thingNamed{[]string{"todo_white", "t_white"}, "登录后白屏的问题"}
)

// besides are all of them but t.
func besides(t thingNamed) (out []thingNamed) {
	for _, o := range []thingNamed{icon, plugins, pay, white} {
		if !t.is(o.keys[0]) {
			out = append(out, o)
		}
	}
	return out
}

func TestWhatTheUserSaidSettles(t *testing.T) {
	const done, later = protocol.TodoDone, protocol.TodoLater
	for _, c := range []struct {
		message, words string
		to             protocol.TodoState
		about          []string
		thing          thingNamed
		no             string
	}{
		{"图标就用第二版。插件市场先不做", "就用第二版", done, nil, icon, ""},
		{"图标就用第二版。插件市场先不做", "先不做", later, nil, plugins, ""},
		{"图标就用第二版。插件市场先不做", "插件市场先不做", later, nil, icon, "另一件"},
		{"图标就用第二版。插件市场先不做", "先不做", done, nil, plugins, "不是说它可以"},
		{"图标就用第二版。插件市场先不做", "就用第二版", later, nil, icon, "先不做"},
		{"可以", "可以", done, []string{"t_icon"}, icon, ""},
		{"可以", "可以", done, []string{"t_icon", "todo_icon"}, icon, ""},
		{"可以", "可以", done, []string{"t_icon", "t_plugins"}, icon, "几件"},
		{"都可以", "都可以", done, []string{"t_icon", "t_plugins"}, icon, ""},
		{"可以", "可以", done, []string{"t_plugins"}, icon, "是不是这一件"},
		{"可以", "可以", done, nil, icon, "是不是这一件"},
		{"图标可以吗", "图标可以", done, nil, icon, "在问"},
		{"图标可以？", "可以", done, []string{"t_icon"}, icon, "在问"},
		{"图标可以，但是颜色再深一点", "图标可以", done, nil, icon, "别的要求"},
		{"图标可以。不过颜色浅了", "图标可以", done, nil, icon, "别的要求"},
		{"图标不行", "图标不行", done, nil, icon, "不是说它可以"},
		{"图标还没看", "图标还没看", done, nil, icon, "不是说它可以"},
		{"图标没问题", "没问题", done, nil, icon, ""},
		{"图标特别好", "图标特别好", done, nil, icon, ""},
		{"图标可以了，插件什么时候做？", "图标可以了", done, nil, icon, ""},
		{"插件市场先放着，以后再说", "先放着", later, nil, plugins, ""},

		// Questions without a mark, and what somebody else said.
		{"图标是谁画的", "图标是谁画的", done, nil, icon, "在问"},
		{"图标现在什么进度", "图标现在什么进度", done, nil, icon, "在问"},
		{"图标可以了，对吗？", "图标可以了", done, nil, icon, "在问"},
		{"图标可以了吧", "图标可以了", done, nil, icon, "在问"},
		{"图标要不要再出一版", "图标", done, nil, icon, "在问"},
		{"图标就用第二版吧", "就用第二版", done, nil, icon, ""},
		{"你说的图标可以是哪版", "图标可以", done, nil, icon, "在问"},
		{"你刚才说图标可以了，我这边没看到", "图标可以了", done, nil, icon, "转述"},
		{"“图标可以了”这句不对", "图标可以了", done, nil, icon, "转述"},
		{"“新图标用哪版”可以了", "“新图标用哪版”可以了", done, nil, icon, ""},

		// A yes that the rest of the line takes back, before or after it.
		{"图标可以了，我觉得颜色再深一点", "图标可以了", done, nil, icon, "别的要求"},
		{"图标可以，辛苦了，边上深一点", "图标可以", done, nil, icon, "别的要求"},
		{"第一版有点丑，图标第二版可以", "图标第二版可以", done, nil, icon, "别的要求"},
		{"图标改完就可以", "图标改完就可以", done, nil, icon, "别的要求"},
		{"图标没问题的话就定了", "图标没问题的话就定了", done, nil, icon, "别的要求"},
		{"图标可以了，手机上还没好", "图标可以了", done, nil, icon, "别的要求"},
		{"图标可以\n\n不过颜色浅了", "图标可以", done, nil, icon, "别的要求"},
		{"图标可以了。以前看不清，现在清楚了", "图标可以了", done, nil, icon, ""},
		{"图标可以了，插件市场还没看", "图标可以了", done, nil, icon, ""},
		{"图标可以了\n辛苦\n首页的字小一点", "图标可以了", done, nil, icon, ""},

		// Not decided yet, or not wanted.
		{"图标我晚点看", "图标我晚点看", done, nil, icon, "不是说它可以"},
		{"图标我看看", "图标我看看", done, nil, icon, "不是说它可以"},
		{"图标不用了", "图标不用了", done, nil, icon, "不是说它可以"},
		{"图标不能这样", "图标不能这样", done, nil, icon, "不是说它可以"},
		{"图标不用再改了", "图标不用再改了", done, nil, icon, ""},

		// A name says nothing of what they think, and a word that could be of anything names nothing.
		{"插件市场要不要做 先不做", "插件市场要不要做 先不做", later, nil, plugins, ""},
		{"没问题", "没问题", done, []string{"t_icon", "t_white"}, white, "几件"},
		{"没问题", "没问题", done, []string{"t_icon"}, white, "是不是这一件"},
		{"搜索可以了", "搜索可以了", done, []string{"t_icon"}, icon, "任务板上的另一件"},
	} {
		s := spoken{message: c.message, words: c.words, about: c.about, others: besides(c.thing), known: []thingNamed{{[]string{"todo_find"}, "搜索更快"}}}
		why := s.doubt(c.thing, c.to)
		if why == "" {
			why = s.unclear(c.thing)
		}
		if (why == "") != (c.no == "") || !strings.Contains(why, c.no) {
			t.Errorf("%q in %q for %s, about %v: %q, want %q", c.words, c.message, c.thing.title, c.about, why, c.no)
		}
	}
}

func TestAQuoteSaysWhichThingIsMeant(t *testing.T) {
	quote := func(ids ...string) (out []protocol.Quote) {
		for _, id := range ids {
			out = append(out, protocol.Quote{Text: "## [好了](rift-task:" + id + ")\n看看"})
		}
		return out
	}
	s := spoken{message: "可以", words: "可以", quotes: quote("t_plugins"), about: []string{"t_icon"}}
	if why := s.unclear(icon); !strings.Contains(why, "另一件") {
		t.Errorf("another one quoted, right after this was told of: %q", why)
	}
	for name, c := range map[string]struct {
		quotes []protocol.Quote
		clear  bool
	}{
		"this one":    {quote("t_icon"), true},
		"another one": {quote("t_plugins"), false},
		"both":        {quote("t_icon", "t_plugins"), false},
	} {
		s := spoken{message: "可以", words: "可以", quotes: c.quotes, about: []string{"t_icon", "t_plugins"}, others: []thingNamed{plugins}}
		if why := s.unclear(icon); (why == "") != c.clear {
			t.Errorf("%s: %q", name, why)
		}
	}
}

func TestWhatSaysThatTheUserTriedIt(t *testing.T) {
	const invites = "付款从 4 步减到 2 步，可以试了。"
	for _, c := range []struct {
		message, words, reply string
		about                 []string
		tried                 bool
	}{
		{"付款页我试过了，可以", "我试过了，可以", invites, []string{"t_pay"}, true},
		{"试过，可以了", "试过，可以了", "", []string{"t_pay", "t_icon"}, true},
		{"付款页没问题", "付款页没问题", "", nil, true},
		{"用了两天，好用", "用了两天，好用", "", nil, true},
		{"我试过了", "我试过了", invites, []string{"t_pay"}, false},
		{"可以", "可以", invites, []string{"t_pay"}, true},
		{"可以", "可以", invites, []string{"t_pay", "t_icon"}, false},
		{"可以", "可以", invites + "要不要顺便合进主分支？", []string{"t_pay"}, false},
		{"可以", "可以", "付款页做好了。", []string{"t_pay"}, false},
		{"是的", "是的", "付款页是试过可以了吗？", []string{"t_pay"}, true},
		{"是的", "是的", "付款页要合进去吗？", []string{"t_pay"}, false},
		{"付款页可以合了", "可以合了", invites, []string{"t_pay"}, false},
		{"付款页的图不错", "图不错", invites, []string{"t_pay"}, false},
		{"付款页的样子可以", "样子可以", invites, []string{"t_pay"}, false},

		// Not yet, or only a guess.
		{"等下去试，付款页应该可以", "付款页应该可以", invites, []string{"t_pay"}, false},
		{"看着可以", "看着可以", invites, []string{"t_pay"}, false},
		{"付款页基本可以", "付款页基本可以", invites, []string{"t_pay"}, false},

		// A yes to what comes next, or to something else the boss asked.
		{"没问题", "没问题", invites + "要不要顺便合进主分支？", []string{"t_pay"}, false},
		{"付款页没问题", "付款页没问题", invites + "付款页要不要顺便加上微信？", []string{"t_pay", "t_icon"}, false},
		{"付款页没问题", "付款页没问题", invites + "图标用哪版？", []string{"t_pay", "t_icon"}, true},
		{"付款页试过了，没问题", "没问题", invites + "要不要顺便合进主分支？", []string{"t_pay"}, true},
		{"可以", "可以", invites + "可以直接发布吗？", []string{"t_pay"}, false},
		{"可以，继续吧", "可以", invites, []string{"t_pay"}, false},
		{"付款页可以再等等", "付款页可以再等等", invites, []string{"t_pay"}, false},
		{"没问题", "没问题", "付款页做好了。", []string{"t_pay"}, false},
		{"没问题", "没问题", invites + "点进去看看有没有新按钮。", []string{"t_pay"}, true},
		{"试过付款页，界面没问题", "界面没问题", invites, []string{"t_pay"}, true},
	} {
		s := spoken{message: c.message, words: c.words, reply: c.reply, about: c.about, others: []thingNamed{icon}}
		if why := s.untried(pay); (why == "") != c.tried {
			t.Errorf("%q after %q about %v: %q", c.message, c.reply, c.about, why)
		}
	}
	// Where the thing is called so itself, such a word says nothing.
	s := spoken{message: "图标我试了，图标可以", words: "图标可以", about: []string{"t_icon"}}
	if why := s.untried(icon); why != "" {
		t.Error(why)
	}
	// Quoting what the boss said of it is as good as naming it.
	s = spoken{message: "可以", words: "可以", about: []string{"t_icon", "t_pay"}, quotes: []protocol.Quote{{Text: "## [可以试了](rift-task:t_pay)"}}}
	if why := s.untried(pay); why != "" {
		t.Error(why)
	}
}

// What is not tried yet is told by what stands beside the yes.
func TestAYesBeforeTryingIsNone(t *testing.T) {
	for _, m := range []string{"我还没试，应该可以", "没试过，可以", "付款页可以，我晚点试"} {
		s := spoken{message: m, words: "可以", about: []string{"t_pay"}, reply: "可以试了。"}
		if s.doubt(pay, protocol.TodoDone) == "" && s.untried(pay) == "" {
			t.Errorf("%q ends it", m)
		}
	}
}
