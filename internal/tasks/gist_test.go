package tasks

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// plainWork is n lines that leave nothing to do.
func plainWork(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "- 第 %d 处：列表的间距改成和设计稿一样，颜色用主题里的变量，圆角统一成八\n", i+1)
	}
	return b.String()
}

func plainEnglish(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "- Part %d: the spacing of the list is the same as in the drawing, and the colours come from the theme\n", i+1)
	}
	return b.String()
}

func TestGistCutsWhatLeavesNothingToDo(t *testing.T) {
	text := "首页改好了，两端一致。\n\n## 改了什么\n\n" + plainWork(120)
	short, left := gist(text)
	if n := utf8.RuneCountInString(short); left == 0 || n > utf8.RuneCountInString(text)/2 {
		t.Fatalf("%d of %d characters stay, %d left out", n, utf8.RuneCountInString(text), left)
	}
	for _, want := range []string{"首页改好了，两端一致。", "## 改了什么", "第 1 处", "（略 "} {
		if !strings.Contains(short, want) {
			t.Errorf("no %q in\n%s", want, short)
		}
	}
	if strings.Contains(short, "第 60 处") {
		t.Error("the middle of it is still there")
	}
	// What is left out is counted, to the character.
	kept := 0
	for l := range strings.Lines(short) {
		if !strings.HasPrefix(l, "（略 ") && strings.TrimSpace(l) != "" {
			kept += utf8.RuneCountInString(l)
		}
	}
	whole := 0
	for l := range strings.Lines(text) {
		if strings.TrimSpace(l) != "" {
			whole += utf8.RuneCountInString(l)
		}
	}
	if d := whole - kept - left; d < -2 || d > 2 {
		t.Errorf("%d characters stay and %d are said to be left out of %d", kept, left, whole)
	}
}

// Whatever may be left to do is there, wherever it stands and whatever is around it.
func TestGistKeepsWhatIsLeftToDo(t *testing.T) {
	for _, line := range []string{
		"要你定：按钮放左边还是右边", "请你确认颜色", "等用户点头再合", "三张图二选一", "这样可以吗？", "由负责人拍板",
		"安卓的流程测试没过", "macOS 没有跑", "没验的：折叠屏", "登录那条失败了", "跑到一半卡住", "报错：连接被拒绝", "和旧版不兼容", "合并时会冲突",
		"结果和预期不一致", "偶发，十次里有一次", "手动改过数据库", "这一步跳过了", "建议下一版再做", "还差一张图", "风险：要停服务", "注意先备份", "密钥要换",
		"接下来合进主线", "只在电脑上看过", "❌ 安卓", "- [ ] 手机上看一遍", "沒過的有兩條", "這裡有個問題", "超时了两次", "已回退到旧的那份", "用户那边待确认",
	} {
		text := "首页改好了，两端一致。\n\n" + plainWork(60) + "\n" + line + "\n\n## 后来\n\n" + plainWork(60)
		short, left := gist(text)
		if left == 0 || !strings.Contains(short, "\n"+line+"\n") {
			t.Errorf("%q: %d left out, there is %v", line, left, strings.Contains(short, "\n"+line+"\n"))
		}
	}
	for _, line := range []string{
		"The Android test failed", "This was not tested on a phone", "Please choose one of the two", "It doesn't build on Windows", "Two steps were skipped", "TODO: the tablet",
		"You have to restart it", "There is a known issue", "One check is still pending", "It conflicts with the other branch", "I could not reach the server, unresolved",
	} {
		text := "The first page is done, and it is the same on both.\n\n" + plainEnglish(40) + "\n" + line + "\n\n## Later on\n\n" + plainEnglish(40)
		short, left := gist(text)
		if left == 0 || !strings.Contains(short, "\n"+line+"\n") {
			t.Errorf("%q: %d left out, there is %v", line, left, strings.Contains(short, "\n"+line+"\n"))
		}
	}
}

// What stands under such a line, or has to be chosen from, need not say so itself.
func TestGistKeepsWhatGoesWithIt(t *testing.T) {
	head, more := "首页改好了，两端一致。\n\n## 改了什么\n\n"+plainWork(60), "\n## 数据怎么放\n\n"+plainWork(60)
	fence := "```\nPASS a\nPASS b\n--- FAIL: TestLogin\nPASS c\n```"
	for name, c := range map[string]struct {
		text string
		want []string
	}{
		"a section":           {"\n## 没验的\n\n" + plainWork(3) + "- 折叠屏\n- 平板\n\n### 电脑\n\n" + plainWork(3) + "窗口很窄的时候\n", []string{"- 折叠屏", "- 平板", "窗口很窄的时候"}},
		"a list under a line": {"\n下面这些没验：\n" + plainWork(3) + "- 折叠屏\n- 平板\n", []string{"- 折叠屏", "- 平板"}},
		"a bold line":         {"\n**没验的**\n\n折叠屏、平板、窗口很窄的电脑\n", []string{"折叠屏、平板、窗口很窄的电脑"}},
		"a short line":        {"\n没验的\n\n1. 折叠屏\n2. 平板\n", []string{"1. 折叠屏", "2. 平板"}},
		"choices after":       {"\n## 按钮\n\n放哪边，要你定。\n\n左边：和别的页面一样。\n\n右边：拇指够得着。\n", []string{"左边：和别的页面一样。", "右边：拇指够得着。"}},
		"choices before":      {"\n## 按钮\n\n左边：和别的页面一样。\n\n右边：拇指够得着。\n\n选哪个？\n", []string{"左边：和别的页面一样。", "右边：拇指够得着。"}},
		"a table":             {"\n| 哪里 | 怎样 |\n|---|---|\n| 电脑 | 好 |\n| 安卓 | ❌ |\n", []string{"| 哪里 | 怎样 |", "| 电脑 | 好 |", "| 安卓 | ❌ |"}},
		"a piece of code":     {"\n" + fence + "\n", []string{fence}},
		"below an item":       {"\n- 登录页\n  - 电脑上看过\n  - 安卓上没看\n\n    因为模拟器打不开\n", []string{"- 登录页\n  - 电脑上看过\n  - 安卓上没看", "因为模拟器打不开"}},
		"under what it is":    {"\n## 检查\n\n### 手机\n\n全都好。\n\n- 安卓没跑\n", []string{"## 检查", "### 手机", "- 安卓没跑"}},
		"what it comes to":    {"\n## 结论\n\n两端一致，能合。\n", []string{"## 结论", "两端一致，能合。"}},
		"what to go on with":  {"\n推到 feat/home，最后一次是 ab12cd34ef。\n", []string{"feat/home，最后一次是 ab12cd34ef"}},
	} {
		short, left := gist(head + c.text + more)
		if left == 0 {
			t.Errorf("%s: all of it is there", name)
		}
		for _, want := range c.want {
			if !strings.Contains(short, want) {
				t.Errorf("%s: no %q in\n%s", name, want, short)
			}
		}
		if !strings.Contains(short, "「数据怎么放」") && !strings.Contains(short, "## 数据怎么放") {
			t.Errorf("%s: it does not say what it leaves out", name)
		}
	}
}

func TestGistSaysWhatItLeavesOut(t *testing.T) {
	short, _ := gist("好了。\n\n## 改了什么\n\n" + plainWork(40) + "\n## 数据怎么放\n\n" + plainWork(20) + "\n## 样子\n\n" + plainWork(40))
	if !strings.Contains(short, "字：「数据怎么放」") || strings.Contains(short, "## 数据怎么放") {
		t.Errorf("it does not say what it leaves out:\n%s", short)
	}
}

func TestGistLosesNoPicture(t *testing.T) {
	const a, b, file, bare = "![首页](rift-attachment://a_1)", "![手机](rift-attachment://a_2)", "[记录](rift-attachment://a_3)", "rift-attachment://a_4"
	text := "首页改好了。" + a + "\n\n" + plainWork(60) + "\n- 图：" + b + "\n- 详细：" + file + " 和 " + bare + "\n" + plainWork(60)
	short, left := gist(text)
	if left == 0 {
		t.Fatal("not cut")
	}
	for _, x := range []string{a, b, file, bare} {
		if strings.Count(short, x) != 1 {
			t.Errorf("%s is there %d times", x, strings.Count(short, x))
		}
	}
	var many strings.Builder
	for i := range 2 * maxBrought {
		fmt.Fprintf(&many, "- 图：![x](rift-attachment://m_%d)\n", i)
	}
	if short, _ = gist("好了。\n\n" + plainWork(60) + many.String() + plainWork(60)); len(imagesIn(short)) != 2*maxBrought {
		t.Errorf("%d of %d pictures", len(imagesIn(short)), 2*maxBrought)
	}
}

// Where it cannot be told what matters, or little would be saved, all of it goes.
func TestGistLeavesWholeWhatItCannotTell(t *testing.T) {
	for name, text := range map[string]string{
		"short":            "好了。\n\n" + plainWork(49),
		"little to save":   "好了。\n\n" + strings.Repeat("- 这一条没跑，原因见日志\n", 100) + "\n" + plainWork(12) + "\n" + strings.Repeat("- 这一条没跑，原因见日志\n", 100),
		"no parts":         "好了。" + strings.Repeat("间距统一了。", 700),
		"another language": strings.Repeat("レイアウトをきれいにしました。\n\n", 300),
		"and another":      strings.Repeat("Der Abstand ist jetzt gleich gross und die Farben kommen aus dem Thema.\n\n", 80),
		"all of it counts": strings.Repeat("- 这一条没跑，原因见日志\n", 300),
	} {
		if n := utf8.RuneCountInString(text); name == "short" && (n > gistOver || n < gistOver-50) {
			t.Errorf("%d characters are not just short enough", n)
		}
		if short, left := gist(text); left != 0 || short != strings.TrimSpace(text) {
			t.Errorf("%s: %d characters left out", name, left)
		}
	}
}

func TestWhatItCameToComesFirst(t *testing.T) {
	long := plainWork(120)
	for name, c := range map[string]struct {
		parts []string
		want  string
	}{
		"short":           {[]string{"先看看", "好了"}, "先看看\n\n好了"},
		"one":             {[]string{long}, long},
		"long":            {[]string{"先看看", long, strings.Repeat("好", 300)}, strings.Repeat("好", 300) + "\n\n" + saidBefore + "\n\n先看看\n\n" + long},
		"a last word":     {[]string{"先看看", long, "结论在这", "后台那条也跑完了"}, long + "\n\n结论在这\n\n后台那条也跑完了\n\n" + saidBefore + "\n\n先看看"},
		"nothing but one": {[]string{long, "跑完了"}, long + "\n\n跑完了"},
	} {
		if got := conclusionFirst(c.parts); got != c.want {
			t.Errorf("%s: %.200q", name, got)
		}
	}
}

func TestPages(t *testing.T) {
	text := plainWork(100) + strings.Repeat("长", 2500) + "\n" + plainWork(3)
	pages := pagesOf(text, 1000)
	if strings.Join(pages, "") != text || len(pages) < 5 {
		t.Errorf("%d pages do not make up the text", len(pages))
	}
	if i := slices.IndexFunc(pages, func(p string) bool { return p == "" || utf8.RuneCountInString(p) > 1000 }); i >= 0 {
		t.Errorf("page %d has %d characters", i, utf8.RuneCountInString(pages[i]))
	}
	if got := pagesOf("", 10); len(got) != 1 {
		t.Errorf("%q", got)
	}
}
