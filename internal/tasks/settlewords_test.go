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
)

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
	} {
		s := spoken{message: c.message, words: c.words, about: c.about}
		why := s.doubt(c.to)
		if why == "" {
			why = s.unclear(c.thing, []thingNamed{icon, plugins, pay}[:])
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
	others := []thingNamed{plugins}
	for name, c := range map[string]struct {
		quotes []protocol.Quote
		clear  bool
	}{
		"this one":    {quote("t_icon"), true},
		"another one": {quote("t_plugins"), false},
		"both":        {quote("t_icon", "t_plugins"), false},
	} {
		s := spoken{message: "可以", words: "可以", quotes: c.quotes, about: []string{"t_icon", "t_plugins"}}
		if why := s.unclear(icon, others); (why == "") != c.clear {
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
	} {
		s := spoken{message: c.message, words: c.words, reply: c.reply, about: c.about}
		if why := s.untried(pay, []thingNamed{icon}); (why == "") != c.tried {
			t.Errorf("%q after %q about %v: %q", c.message, c.reply, c.about, why)
		}
	}
	// Where the thing is called so itself, such a word says nothing.
	s := spoken{message: "图标我试了，图标可以", words: "图标可以", about: []string{"t_icon"}}
	if why := s.untried(icon, nil); why != "" {
		t.Error(why)
	}
}
