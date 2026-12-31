# breaks each rule in turn and wants the tests to notice: mutate.py go|ts|phone
import subprocess,sys
P='internal/tasks/passing.go'; T='internal/tasks/tasks.go'; L='internal/tasks/lostwait.go'
go='go test ./internal/tasks -count=1 -run "TestWhatOfABoss|TestWhatTheUserAsked|TestWhatATaskLeaves|TestATurnNobody|TestWorkThatLost|TestWhatNeverEnded|TestOnlyWhatABoss|TestABossThatTells|TestWhatATurnLeft|TestOneOfSeveral|TestItsOwnCommand|TestWhatComesFrom|TestADeviceSays|TestWhatPasses|TestNothingGetsLost|TestTheToolSaysWhy|TestTheGuide"'
M={'go':(go,[
 ('user words',P,'|| h.users || !h.woken','|| !h.woken'),
 ('not woken',P,'|| h.users || !h.woken','|| h.users'),
 ('turn broke down',P,'ev.IsError || ev.Cut || ',''),
 ('after a broken turn',P,'h.alone || t.t.Status == protocol.TaskError || t.t.Status == protocol.TaskInterrupted','h.alone'),
 ('other senders',P,'!isResult(f) && f.Kind != protocol.MessageGone','false'),
 ('left to the user',P,'h.alone || leavesToThem(ev.Text)','h.alone'),
 ('picture sent',P,'h.alone || ev.Tool == policy.SendImage','h.alone || false && ev.Tool == policy.SendImage'),
 ('question in text',P,'h.word == "" && asksThem(text)','false'),
 ('wants them',P,'case shownImage.MatchString(text), wantsThem','case shownImage.MatchString(text), false && wantsThem'),
 ('picture shown',P,'case shownImage.MatchString(text), ','case '),
 ('last wake',P,', t.wakes >= maxWakes',''),
 ('close style',P,', c.Ways.Style == protocol.StyleClose',', false && c.Ways.Style == protocol.StyleClose'),
 ('own command broke',P,', h.broke && !h.acted',''),
 ('own command for the user',P,'h.users || s == nil || s.users','h.users'),
 ('failed work',P,'				h.has(protocol.WordFailed)','				_ = id'),
 ('stopped work',P,'h.alone = h.alone || !m.takenUp(ctx, h.things[id], id)','_ = id'),
 ('any start takes over',P,'x.TaskID != was && ','' ) if False else ('taken up without a thing',P,'	if thing == "" {\n		return false','	if thing == "" {\n		return true'),
 ('blocked card',P,'c, err := m.opt.Store.Card(ctx, f.TaskID); err != nil || c.Blocked != ""','c, err := m.opt.Store.Card(ctx, f.TaskID); err != nil && c.Blocked != ""'),
 ('lost with riftd',L,'return len(open) > 0 || slices','return false && len(open) > 0 || slices'),
 ('lost with its agent',L,'return len(open) > 0 || slices','return len(open) > 0 || false && slices'),
 ('lost for good',L,'ends, during = nil, ev.Type','during = ev.Type'),
 ('off the board: not looked at',P,'		case !known:\n			h.alone = true','		case !known:'),
 ('off the board: asked for',P,'	if len(h.words[f.TaskID]) > 0 {\n		h.has(protocol.WordRead)\n		return','	if len(h.words[f.TaskID]) > 0 {\n		return'),
 ('off the board: who asked',P,'h.alone || err != nil || !noted','h.alone || err != nil || false && !noted'),
 ('that device says look',P,'		case only:\n			return protocol.NextLook','		case only:\n			return protocol.NextBoss'),
 ('goes on with it',P,'		if only || !known {\n			return words','		if false && (only || !known) {\n			return words'),
 ('checks go on with it',P,'		if only || !known {\n			return words','		if true || only || !known {\n			return words'),
 ('they say you',P,'(用户|你|您)(来|先|自己|亲自)?(定','(用户)(来|先|自己|亲自)?(定'),
 ('board: read',P,'		h.has(protocol.WordRead)\n	case x.Ready != ""','		_ = x\n	case x.Ready != ""'),
 ('board: not looked at',P,'h.alone || !known || only','h.alone || known && false && only'),
 ('older device',P,'		default:\n			h.alone = true','		default:'),
 ('that device says user',P,'	case only:\n		return protocol.NextUser','	case only:\n		return protocol.NextBoss'),
 ('written to one that stands',P,'h.alone = !h.acted',''),
 ('ready',P,'		if set(ch.Ready) {\n			h.has','		if false {\n			h.has'),
 ('decide',P,'		case set(ch.Decide):','		case false:'),
 ('major',P,'case set(ch.Major), strings.Contains(out, "等用户批准"), ','case '),
 ('tool',P,'	t.wakeTurn.has(why)\n','' ),
 ('answer in the turn',P,'case protocol.EventAnswer, protocol.EventSettled:','case protocol.EventSettled:'),
 ('settled in the turn',P,'case protocol.EventAnswer, protocol.EventSettled:','case protocol.EventAnswer:'),
 ('notice in the turn',P,'h.alone || during && !itsTurn.MatchString(ev.Text)','h.alone'),
 ('hushed',P,'	t.Hushed = cmp.Or(t.Hushed, t.Passing)\n','	_ = cmp.Or(0)\n'),
 ('after a restart',T,'		m.recallPassing(ctx, pt)\n',''),
 ('unread','internal/store/unread.go','protocol.TurnWord(word) == protocol.WordProgress','false && protocol.TurnWord(word) == protocol.WordProgress'),
]),
'watch':('go test ./internal/mobilenode -count=1 -run TestWatch',[
 ('phone: missed','internal/mobilenode/watch.go','t.Hushed && !missed','t.Hushed && !(missed && false)'),
 ('phone: baseline','internal/mobilenode/watch.go','next.Unread = min(old.Unread, t.Unread)',''),
]),
'ts':('cd desktop && npx vitest run src/progress.test.tsx src/notify.test.ts src/seen.test.ts',[
 ('hides the user','shared/progress.ts',"return !!b.from?.length && b.from.every((f) => results.has(f.kind));",'return true;'),
 ('hides questions','shared/progress.ts','return !b.steps.some((s) => standalone(s.tool));','return true;'),
 ('hides anything','shared/progress.ts','    default:\n      return false;','    default:\n      return true;'),
 ('hides lines','shared/progress.ts','return itsTurn({ text: b.text, from: b.from });','return true;'),
 ('checks nothing','shared/progress.ts',' || !turn.slice(from).every(passes)',''),
 ('ignores the word','shared/progress.ts',"e.word !== 'progress' || ",''),
 ('merges over messages','shared/progress.ts',"if (last?.kind === 'progress') last.turns.push(p);","const l = out.find((x) => x.kind === 'progress');\n    if (l?.kind === 'progress') l.turns.push(p);"),
 ('news','shared/progress.ts','return !(i < turns.length && turns[i].from <= e.seq);','return true;'),
 ('missed','shared/notify.ts','next.hushed && !(next.passing && missed)','next.hushed'),
 ('baseline','shared/notify.ts','? Math.min(old.unread, unread)','? unread'),
 ('few','shared/bossreply.ts','new Set(order.slice(FEW))','new Set<number>()'),
 ('asks first','shared/bossreply.ts','Number(asksIn(parts[b])) - Number(asksIn(parts[a])) || a - b','a - b'),
 ('says that it asks','shared/bossreply.ts',"${rest.some(asksIn) ? '，要你定' : ''}",''),
 ('seen though behind','shared/bossreply.ts','      !o.replies.has(b.key) &&\n      (replyParts(b.text)','      false &&\n      (replyParts(b.text)'),
 ('answers in full','shared/bossreply.ts','      marks.has(b.key) &&\n      !o.replies','      !o.replies'),
 ('latest','shared/progress.ts','open ? b.turns : b.turns.slice(before)','b.turns'),
 ('count of earlier','shared/progress.ts','Math.max(0, b.turns.length - RECENT)','Math.max(0, b.turns.length - 4)'),
 ('days','shared/progress.ts','if (last?.day === day)','if (last)'),
 ('led to earlier','shared/progress.ts','...(early ? { earlier','...(false ? { earlier'),
 ('further','shared/progress.ts','!complete && rows[0]','rows[0]'),
 ('dot','shared/seen.ts',"  if (bossy(t) && t.status === 'idle' && t.hushed && !t.unread) return false;\n",''),
])}
import os
if os.environ.get('ONLY'): M={k:(c,[m for m in ms if m[0] in os.environ['ONLY'].split(',')]) for k,(c,ms) in M.items()}
bad=0
for part in sys.argv[1:]:
    cmd,ms=M[part]
    if subprocess.run(cmd,shell=True,capture_output=True).returncode: print('RED BEFORE',part); bad=1; continue
    for name,f,a,b in ms:
        s=open(f).read()
        if s.count(a)!=1: print('NO MATCH',name,s.count(a)); bad=1; continue
        open(f,'w').write(s.replace(a,b)); r=subprocess.run(cmd,shell=True,capture_output=True,text=True); open(f,'w').write(s)
        o=r.stdout+r.stderr; broke='build failed' in o or 'declared and not used' in o
        print('noticed ' if r.returncode and not broke else 'DOES NOT BUILD' if broke else 'MISSED  ',name,flush=True); bad|=(not r.returncode) or broke
sys.exit(bad)
