# Breaks each rule once and has the tests say so. Runs where the repo is checked out; prints what nothing caught.
import subprocess, sys
S='internal/tasks/settle.go'; C='internal/tasks/clearing.go'; T='internal/tasks/todos.go'; W='internal/tasks/settlewords.go'
M=[
('别的总管的对话也算',S,'me.category != "" && t.kin.category == me.category &&',''),
('单独聊不算',S,'for _, id := range append([]string{from.ID}, ids...)','for _, id := range append([]string{from.ID}, ids[:0]...)'),
('没看过也算',S,'why = unseen\n','return false, nil\n'),
('只提了一句也算',S,'		if !this && !s.quotesOnly(about) && !inAll','		if false && !this && !s.quotesOnly(about) && !inAll'),
('没告诉他也算',S,'	if why != "" {\n		return false, notByThat(why)','	if false {\n		return false, notByThat(why)'),
('交回之前说的也算',S,'case i < from:\n\t\t\tearly = true','case i < from && false:\n\t\t\tearly = true'),
('不是用户发的也算',S,'if ev.Type != protocol.EventUserMessage || !byUser(ev.From) || ev.Resumed {\n\t\t\tcontinue','if ev.Type != protocol.EventUserMessage || ev.Resumed {\n\t\t\tcontinue'),
('引用的也算',S,'text, _ := protocol.SplitMessage(ev.Text)\n\t\tswitch','text := ev.Text\n\t\tswitch'),
('后来又说的不管',S,'if talk.takesBack(i, about, s.others) {','if false {'),
('排队的按送到算',S,'			w.Wrote = q.CreatedAt','			_ = q.CreatedAt'),
('整个任务板的话算说这件',S,'if boardWide(s.words) {','if false {'),
('清理的话再走指名那条路',S,'if clears {','if clears && no == nil {'),
('旧版设备也去清',S,'words.Clears != "" && !d.Info.ClearsTodos','false'),
('不是总管也能收',S,'case !me.bossy():\n\t\treturn "", &UserError{"按用户','case false:\n\t\treturn "", &UserError{"按用户'),
('刚收走的不算',S,"""		if later1(at, spoke) {
			add(&over, t)
		}
""",'		_ = spoke\n'),
('这一批刚收的不算',S,"""		add(&over, thingNamed{[]string{n.ID}, n.Title})
		add(&known, thingNamed{[]string{n.ID}, n.Title})
""",'		_ = n\n'),
('早结束的不认名字',S,"""		if later1(at, long) {
			add(&known, t)
		}
""",'		_ = long\n'),
('名字写在前一句不认',W,'calls(part+textIn(s.leadsTo(t)), t, s.known)','calls(part, t, s.known)'),
('别的设备上听说过的不认名字',S,'if isResult(f) && (later1(ev.TS, long) ||','if isResult(f) && false && (later1(ev.TS, long) ||'),
('总管刚点名的不认',S,'|| f.Title != "" && strings.Contains(reply, f.Title))','|| f.Title != "" && false)'),
('名字写在前一行不认',W,'if c.to <= in[0].from {','if c.to <= in[0].from && c.line == in[0].line {'),
('刚结束的不影响只说一件',W,'return s.only(t) && !slices.ContainsFunc(s.over','return s.only(t) || !slices.ContainsFunc(s.over'),
('问句也清',C,'slices.ContainsFunc(in, func(c clause) bool { return c.asks })','false'),
('多别的词也清',C,'clearFill.ReplaceAllString(all, "") != "" || ',''),
('已经清了也清',C,' || wentAlready.MatchString(all) && !bidden.MatchString(all)',''),
('没点到的也收',C,'case alone && pointsAt.MatchString(s.words) && !namesIt(s.reply, about):','case false:'),
('答应别的也清',C,'len(asks) == 1 && asksToClear.MatchString(asks[0].plain) &&','len(asks) >= 0 &&'),
('没列出来也清',C,'if !namesIt(s.reply, t) {','if false {'),
('旁边说留着不管',C,'if holdsBack(rest, about, nil, repeats) {','if holdsBack(rest, about, nil, repeats) && false {'),
('后来说别收不管',C,'if holdsBack(clausesOf(lettersByLine(text)), thingNamed{}, nil, repeats) {','if holdsBack(clausesOf(lettersByLine(text)), thingNamed{}, nil, repeats) && false {'),
('别段后来说留着不管',C,'if talk.takesBack(i, about, nil) {','if false {'),
('没告诉过结论也清',C,'if told < 0 || told > i {','if told < 0 {\n\t\treturn nil\n\t}\n\tif false {'),
('没看过结论也清',C,'if _, err := m.heardBefore(ctx, about, talk, told, i, w.Wrote); err != nil {','if _, err := m.heardBefore(ctx, about, talk, told, i, w.Wrote); err != nil && false {'),
('总管还在问也清',C,'if talk.stillAsks(about, told, i) {','if false {'),
('互相取代都清',C,'if slices.ContainsFunc(gone, went) ||','if false && slices.ContainsFunc(gone, went) ||'),
('分两次互相取代都清',C,'|| slices.ContainsFunc(talk.evs, func(ev protocol.Event) bool { return ev.Settled','|| false && slices.ContainsFunc(talk.evs, func(ev protocol.Event) bool { return ev.Settled'),
('拿回来的也清',C,'case was.Kept:','case false:'),
('重大的也清',C,'case was.Major != "":','case false:'),
('正在开始的也清',C,'case was.Moving != nil || was.Begin != nil || pending(was) || lined(was):','case false:'),
('等他定的也清',C,'case was.Decide != nil && *was.Decide != "":','case false:'),
('要试的也清',C,'case was.Ready != "" && was.Ready != lookAndSay:','case false:'),
('没做完也清',C,'case was.State == protocol.TodoDoing && !was.Rested:','case false:'),
('后标的也清',C,'if !later1(wrote, orElse(asked.At, was.UpdatedAt)) {','if false {'),
('取代它的没了也清',C,'errors.Is(err, store.ErrNoTodo) && asked.DeviceID == "", err == nil && by.State == protocol.TodoDropped:','false && by.State == "":'),
('没到能看也清',C,'case was.Ready == "":','case false:'),
('没写要不要定也清',C,'case was.Decide == nil && was.Unsaid:','case false:'),
('后来变过也清',C,'case !later1(wrote, was.UpdatedAt):','case false:'),
('任务不安静也清',C,'		if why != "" {\n			return stays(why)','		if false {\n			return stays(why)'),
('改了代码也清',C,'} else if !only {','} else if !only && false {'),
('清理算他同意',C,'By: protocol.SettledBySwept, Boss','By: protocol.SettledBySaid, Boss'),
('放下的拿回来去了接下来',C,'t.Settled.State = t.State','_ = t.State'),
('没人做的拿回来还能再收',T,'			takenBack(t, settled)\n			return err','			return err'),
('重标一次算新提问',T,'			ref.At = was.At','			_ = was.At'),
]
RUN='NamingOne|NamingWhat|WordsAboutBoth|WhatIsOver|AllThatWas|Clear|HoldsSomething|TwoThatReplace|ToldInOne|AnotherBossIs|CodeToldElsewhere|SeveralThingsBy|BoardIs|StaysWhen|Words|TakesAway|BoardAsks'
part,of=int(sys.argv[1]),int(sys.argv[2])
only=sys.argv[3:]
base=subprocess.run(['go','test','./internal/tasks','-run',RUN,'-count=1','-timeout','15m'],capture_output=True,text=True)
if base.returncode!=0: print('!! 没改坏就没过',base.stdout[-1500:],flush=True); sys.exit(1)
for n,(name,f,a,b) in enumerate([m for m in M if not only or m[0] in only]):
    if n%of!=part: continue
    s=open(f).read()
    if s.count(a)!=1: print('?? 找不到或不唯一',name,s.count(a),flush=True); continue
    open(f,'w').write(s.replace(a,b))
    r=subprocess.run(['go','test','./internal/tasks','-run',RUN,'-count=1','-timeout','15m'],capture_output=True,text=True)
    open(f,'w').write(s)
    out=r.stdout+r.stderr
    if r.returncode==0: print('!! 没抓到',name,flush=True)
    elif '[build failed]' in out: print('?? 编译不过',name,out[:400],flush=True)
    else:
        import re
        print('抓到',name,'：',', '.join(re.findall(r'--- FAIL: (\S+)',out)[:3]),flush=True)
