# Breaks each rule once and has the tests say so. Runs where the repo is checked out; prints what nothing caught.
import subprocess, sys
O='internal/tasks/onemessage.go'; H='internal/tasks/hub.go'; I='internal/tasks/interject.go'; G='internal/tasks/givesway.go'; T='internal/tasks/tasks.go'; F='internal/tasks/far.go'; S='internal/store/store.go'; P='internal/policy/waits.go'
M=[
('不交回，直接排',H,'me.merges && (stale || !req.Withdraw && !req.Apart && !into && len(notes) > 0)','me.merges && stale'),
('apart 也交回',H,'!req.Withdraw && !req.Apart &&','!req.Withdraw &&'),
('插话也交回',H,'!req.Apart && !into &&','!req.Apart &&'),
('刚送到的不说，照样发',H,'req.Withdraw && (news.any() || news.unsure)','req.Withdraw && news.unsure'),
('重启后不先交回',H,'(news.any() || news.unsure)','news.any()'),
('旧版也交回',H,'me.merges && (stale','(stale'),
('不标明设备会合并',F,'Users: m.begunByUser(me), Merges: true}','Users: m.begunByUser(me)}'),
('交回后留下图',H,'		m.cleanupUnreferencedAttachments(ctx, o.t.ID, images)\n',''),
('替换时不放宽长度',H,'longest *= 1 + len(notes)','longest *= 1'),
('不带以前的原话',O,'		add(old)\n','		_ = old\n'),
('原话重复',O,'if !slices.Contains(words, s) {','if true {'),
('不带以前的图',O,'append(all, q.Attachments...)\n','append(all, q.Attachments[:0]...)\n'),
('用户改过的也算自己的',O,' || q.From[0].Edited\n','\n'),
('改没改过不记',T,'q.From[i].Edited || text != q.Text','q.From[i].Edited || false'),
('原样保存也算改过',T,'q.From[i].Edited || text != q.Text','true'),
('别人的也算自己的',O,'q.From[0].TaskID != sender || ',''),
('用户撤回的当成看到了',O,'list[i].back || list[i].id == id','list[i].back || false'),
('发完不更新知道什么',O,'	if o.wrote[sender] = now; now == nil {','	if false {'),
('启动时不记排着的',T,'		t.recalls(q)\n',''),
('新的排到最后',O,'	if err := m.opt.Store.ReplaceQueued(ctx, o.t.ID, ids, protocol.QueuedMessage{ID: id, Text: body, From: []protocol.MessageFrom{from}, Attachments: refs}); err != nil {','	for _, x := range ids {\n		_, _ = m.opt.Store.Dequeue(ctx, o.t.ID, x)\n	}\n	if _, err := m.opt.Store.EnqueueFrom(ctx, o.t.ID, id, body, []protocol.MessageFrom{from}, refs...); err != nil {'),
('停下后先送的丢了',O,'		o.next = append(next, id)\n','		o.next = next\n'),
('替换时少一条也算成',S,'		if n, _ := res.RowsAffected(); n == 0 {\n			return ErrNotFound\n		}\n	}\n	if err := tx.Commit()','		_ = res\n	}\n	if err := tx.Commit()'),
('旧的没撤掉',S,'	for i, id := range ids {\n		var res sql.Result\n','	for i, id := range ids[:1] {\n		var res sql.Result\n'),
('原话发给界面',T,'	for _, x := range q {\n		withoutSaid(x.From)\n	}\n',''),
('总管写的当成原话',O,'		if len(said) == 0 {\n			return nil, body\n		}\n		return said','		if len(said) == 0 {\n			said = nil\n		}\n		if said != nil {\n			return said'),
('更新前的不认原话',O,'			return []string{words}, text\n','			_ = words\n			return nil, text\n'),
('只撤回不还原话',I,'	if len(said) > 0 {','	if false {'),
('不告诉它找总管',H,'			answer += m.viaBoss(me, o)\n',''),
('普通任务能插话',H,'into := req.Steer && me.bossy() && o.inTurn(who)','into := req.Steer && o.inTurn(who)'),
('总管的也等两分钟',G,'	if soon {\n','	if false {\n'),
('谁的都马上送',G,'return f.Boss && f.Kind == protocol.MessageNote','return true'),
('用户的也马上送',G,'	if soon {\n','	if soon || !t.unheard {\n'),
('总管插的等两分钟',T,'t.pressing = t.pressing || bySender','t.pressing = false'),
('不告诉总管马上送到',H,'me.bossy() && !held && len(ids) > 0','len(ids) < 0'),
('旧设备上普通任务照样撤回',F,'!d.Info.Merges && (!me.bossy() || !d.Info.Steers)','me.bossy() && !d.Info.Steers'),
('[[ 里的 && 拆开',P,'return len(words) > 0 && words[0] == "[[" && !slices.Contains(words, "]]")','return false'),
('[[ 之后的都不看',P,' && !slices.Contains(words, "]]")',''),
('sed 只看第一句',P,'	for _, one := range strings.Split(s, ";") {','	for _, one := range strings.Split(s, ";")[:1] {'),
]
part,parts=int(sys.argv[1]),int(sys.argv[2])
bad=0
for k,(name,f,a,b) in enumerate(M):
    if k%parts!=part: continue
    s=open(f).read()
    if s.count(a)<1: print('MISSING',name,flush=True); bad+=1; continue
    if name=='总管写的当成原话':
        b=b+', strings.TrimPrefix(body, quoted(said, ""))\n		}\n	}\n	if false {\n		return said'
    open(f,'w').write(s.replace(a,b,1))
    v=subprocess.run(['go','vet','./internal/tasks','./internal/store','./internal/policy'],capture_output=True,text=True)
    if v.returncode: print('NOBUILD',name,v.stderr[:400],flush=True); bad+=1
    else:
        r=subprocess.run(['go','test','-count=1','./internal/store','./internal/policy','./internal/tasks','-skip','TestTheQueueWaitsForTheNextRiftd','-run','Message|Boss|Talk|Checks|Queue|Touches|Meanwhile|Stands|Words|Replacing|Turn|Taken|Speaking|Wait|Commands|Images|Several|Place'],capture_output=True,text=True)
        hit=[l.strip() for l in r.stdout.splitlines() if l.startswith('--- FAIL')]
        print('CAUGHT' if r.returncode else 'NOTHING',name,hit[:3],flush=True); bad+= not r.returncode
    open(f,'w').write(s)
sys.exit(bad>0)
