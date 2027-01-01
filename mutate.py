# breaks each rule of decision 0295 in turn and wants the tests to notice: python3 mutate.py [name,name]
import subprocess,sys
G,R,H,F,T,O,B,D='gist.go','readless.go','hub.go','far.go','todos.go','hubreport.go','begun.go','tasks.go'
P='internal/tasks/'
M=[
 ('head',G,'n < gistHead; i++ {\n		all[i].keep = true','n < gistHead; i++ {\n		_ = i'),
 ('matters',G,'return matters.MatchString(s) ||','return false ||'),
 ('people',G,'|| people.MatchString(s) ','|| false '),
 ('uneven',G,'|| uneven(s) ||','|| false ||'),
 ('maybe',G,'<= remark && maybe.MatchString(x)','<= remark && false'),
 ('maybe: only remarks',G,'widthOf(strings.TrimSpace(x)) <= remark && ',''),
 ('alone',G,'if j-i <= mostAlone {','if false {'),
 ('alone: not many',G,'if j-i <= mostAlone {','if true {'),
 ('alone: prose',G,'return b.prose && ','return false && '),
 ('alone: item',G,'|| b.item && ','|| false && '),
 ('ended since',R,'return !over.Before(last)','return !over.Before(last) || true'),
 ('ended by stopping',R,'over = over.Add(stopsWithin)','_ = stopsWithin'),
 ('ended by stopping: only that',R,'if x.State == protocol.TodoDropped && t.Status == protocol.TaskInterrupted {','if true {'),
 ('ended: unknown',R,'if err != nil || lerr != nil {\n		return false','if err != nil || lerr != nil {\n		return true'),
 ('two things',R,'at[t.TaskID] = append(at[t.TaskID], t)','at[t.TaskID] = []protocol.Todo{t}'),
 ('section',G,'sizeOf(all[i:end])*10 < total*6','false'),
 ('concludes',G,'if concludes.MatchString(plain) {','if false {'),
 ('asks',G,'if asksSomebody(plain) {','if false {'),
 ('handles',G,'size <= 300 && handles.MatchString','false && handles.MatchString'),
 ('ancestors',G,'all[j].keep, at = true, lv','at = lv'),
 ('files',G,'len(files) > 0','false'),
 ('language',G,'|| !canTell(text)',''),
 ('worth',G,'left < gistWorth || left*5 < total','false'),
 ('worth: over',G,'total <= gistOver || ','' ),
 ('traditional',G,'plain := simpler.Replace(b.text)','plain := b.text'),
 ('says what is gone',G,'n, headingsIn(all[i:j]))','n, "")'),
 ('conclusion first',O,'len(parts) < 2','true'),
 ('last word',O,'last > 0 && n < 300','false'),
 ('open: error',R,'r.open = !ended','r.open = false'),
 ('open: ended',R,'r.open = !ended','r.open = true'),
 ('open: stuck',R,'if c.Blocked != "" && !ended {','if false {'),
 ('open: board',R,'		} else if w != "" {\n			also(w)','		} else if false {\n			also(w)'),
 ('open: queue',R,'} else if len(q) > 0 {\n		also','} else if false {\n		also'),
 ('board: finished',R,'	case protocol.ColumnFinished:\n		return "还没检查，用户还不能用"\n',''),
 ('board: decide',R,'if t.Decide != nil && *t.Decide != "" {','if false {'),
 ('board: replace',R,'if t.ReplaceAsk != nil {\n			word','if false {\n			word'),
 ('count: open',R,'if len(rest) > 0 {','if false {'),
 ('count: over',R,'	if len(over) > 0 {\n		how','	if false {\n		how'),
 ('in line',R,'if len(inLine) > 0 {','if false {'),
 ('in line: search',R,'slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(strings.ToLower(t.Title), w) })','false && len(words) > 0'),
 ('stuck whole',R,'return cutAt(line, most) + stuck','return cutAt(line+stuck, most)'),
 ('all word',R,'== allWord {','== "x" {'),
 ('older list: stuck',R,'rows[i].open = r.open || ','rows[i].open = r.open || false && '),
 ('older list: hint',R,'		out += fmt.Sprintf(olderHint, device)\n','		_ = device\n'),
 ('older list: odd lines',R,'			other = append(other, l)\n',''),
 ('older list: more lines',R,'			at.card += l + "\\n"\n		default:','		default:'),
 ('older list',R,'		return listShortened(ans.Text, d.Info.Name, req)','		return ans.Text'),
 ('older board',R,'		return boardShortened(ans.Text, req)','		return ans.Text'),
 ('older read',R,'		return readShortened(ans.Text, d.Info.Name, req)','		return ans.Text'),
 ('older board: more',R,'namedOnly(p.name, p.n, p.n >= 10)','namedOnly(p.name, p.n, false)'),
 ('older read: note',R,'if strings.HasSuffix(part, cutMark) ||','if false && strings.HasSuffix(part, cutMark) || false &&'),
 ('board: dropped',R,'if t.State == protocol.TodoDropped {\n		out','if false {\n		out'),
 ('board: major put aside',R,'if t.State == protocol.TodoLater && t.Major != "" {','if false {'),
 ('board: not named',R,'return b.String() + notNamed(len(list)-n, more)','return b.String()'),
 ('board: more',R,'		if more {\n			return "更早结束的没有都看过','		if false {\n			return "更早结束的没有都看过'),
 ('board: found',R,'	if few {\n','	if false {\n'),
 ('board: hint',T,'			b.WriteString(boardHint)\n','			_ = 0\n'),
 ('board: count more',T,'col.is == protocol.ColumnDone && list.MoreDone','false'),
 ('others: brief',F,'ans.Brief = req.Brief && ','ans.Brief = '),
 ('others: not brief',T,'	if req.Brief {\n		if req.Query','	if true {\n		if req.Query'),
 ('others: list',H,'	if req.Brief {\n		return m.listBriefly','	if true {\n		return m.listBriefly'),
 ('others: read',H,'	if req.Brief {\n		b.WriteString(asked','	if true {\n		b.WriteString(asked'),
 ('agent says brief',R,'req.Brief, req.All, req.Part, req.Page = false, false, "", 0',''),
 ('read: whole',R,'left, moreOf(id, partAnswer))','left, "")'),
 ('read: ask',R,'n, moreOf(id, part), strings','n, "", strings'),
 ('result: cut',D,'protocol.NoQuotes(shorter(from, text))','protocol.NoQuotes(text)'),
 ('result: said before',B,'shorter(ev.From, ev.Text)','ev.Text'),
 ('result: edited',R,'return f.Edited }','return false }'),
 ('result: kinds',R,'f.TaskID == x[1] && isResult(f)','f.TaskID == x[1]'),
 ('result: of whom',R,'f.TaskID == x[1] && isResult(f)','isResult(f)'),
 ('result: other talks',R,'if me.bossy() && me.category != "" {','if false {'),
 ('result: not others',R,'t.kin.bossy() && t.kin.owner && t.kin.category == me.category && t.t.ID != from.ID','t.t.ID != from.ID'),
 ('result: which',R,'|| refOf(r.body) != strings.ToLower(req.Part)',''),
 ('pages',R,'	if page < len(pages) {','	if false {'),
]
only=sys.argv[1].split(',') if len(sys.argv)>1 and sys.argv[1] else None
go='go test ./internal/tasks -count=1 -timeout 10m -run "TestGist|TestWhatWent|TestATaskWith|TestWhatItCame|TestPages|TestTheList|TestMany|TestSearchCounts|TestWhatAn|TestWhatATaskIsStuck|TestTheBoard|TestMoreThan|TestALong|TestOnlyResults|TestReading|TestOlderDevices|TestWhatIsShort|TestWhatWasNotHeard|TestLongAnswer|TestReportText"'
def run(): return subprocess.run(go,shell=True,capture_output=True,text=True)
r=run()
if r.returncode: print('RED BEFORE',r.stdout[-3000:]); sys.exit(1)
bad=0
for name,f,a,b in M:
    if only and name not in only: continue
    s=open(P+f).read()
    if s.count(a)!=1: print('NO MATCH' if a not in s else 'SEVERAL',name); bad+=1; continue
    open(P+f,'w').write(s.replace(a,b))
    v=subprocess.run('go vet ./internal/tasks',shell=True,capture_output=True,text=True)
    if 'declared and not used' in v.stderr or 'vet:' in v.stderr: print('DOES NOT BUILD',name,v.stderr[-300:]); bad+=1
    else:
        r=run()
        print('noticed' if r.returncode else 'MISSED',name,flush=True); bad+=not r.returncode
    open(P+f,'w').write(s)
sys.exit(bad>0)
