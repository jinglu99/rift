# plays the conversation of the artboard against the backend: play.py [until]
import http.client,json,os,socket,sys,time
D=os.environ.get('PREVIEW_DATA','/tmp/rift-preview'); W=f'{D}/desk/code/shop'
def call(m,p,b=None):
    c=http.client.HTTPConnection('x'); c.sock=socket.socket(socket.AF_UNIX); c.sock.connect(f'{D}/desk/riftd.sock')
    c.request(m,p,json.dumps(b) if b is not None else None,{'Content-Type':'application/json'}); r=c.getresponse(); t=r.read()
    assert r.status<300,(m,p,r.status,t[:300])
    return json.loads(t) if t[:1] in b'[{' else t
script=[]
def on(has,says='',tools=(),gate='',fails=False):
    script.insert(0,{'Has':has,'Says':says,'Tools':list(tools),'Gate':gate,'Fails':fails})
    open(f'{D}/script.new','w').write(json.dumps(script,ensure_ascii=False)); os.rename(f'{D}/script.new',f'{D}/script.json')
def go(gate): open(f'{D}/gate/{gate}','w').close()
def start(text,title,board=True): return ['start_task',{'text':text,'project':'shop',**({'title':title} if board else {'off_board':True,'title':title})}]
code=['Write',{'file_path':f'{W}/main.js','content':'x'}]
ps=call('GET','/v1/workdirs'); print(ps)
path=(ps[0]['path'] if isinstance(ps,list) and isinstance(ps[0],dict) else ps[0] if isinstance(ps,list) else ps['workdirs'][0]['path'])
call('PUT','/v1/categories/work',{'projects':[path]})
b=call('POST','/v1/categories/work/boss',{})['id']; json.dump(b,open(f'{D}/boss.json','w'))
def say(t): call('POST',f'/v1/tasks/{b}/messages',{'text':t,'client_msg_id':f'm{time.time()}'})
def turns(): return [e for e in call('GET',f'/v1/tasks/{b}/events') if e['type']=='turn_done']
def after(n):
    for _ in range(300):
        t=turns()
        if len(t)>=n and call('GET',f'/v1/tasks/{b}')['status']=='idle': return t[-1].get('word','-')
        time.sleep(.1)
    raise SystemExit(f'only {len(turns())} turns of {n}')
n=0
def step(what,do):
    global n; n+=1; do(); w=after(n); print(n,what,'->',w); time.sleep(.3)
def result(title,says,tools=(),gate=None):
    on(f'「{title}」（t_',says,tools)
    return lambda: go(gate or title)
def work(title,text,says,**k): on('^'+text,says,gate=title,**k)
work('登录页偶尔白屏','找出登录页白屏','原因是图片没加载完就开始画，已经改好。',tools=[code])
work('首页打开得更快一点','首页太慢了','图片压小了一半，打开从 4 秒降到 2 秒。',tools=[code])
work('会员页能买年付','会员页加上年付','年付接好了。',tools=[code])
on('^登录页偶尔白屏修一下','三件都派出去了，好了叫你试。',[start('找出登录页白屏','登录页偶尔白屏'),start('首页太慢了','首页打开得更快一点'),start('会员页加上年付','会员页能买年付')])
step('user',lambda: say('登录页偶尔白屏修一下，首页太慢，会员页加上年付'))
step('login',result('登录页偶尔白屏','登录页白屏的原因找到了，已经改好。是图片没加载完就开始画，换成先占好位置再画。'))
work('合并这两件','合并登录页和首页','合好了，没有冲突。')
step('home',result('首页打开得更快一点','首页图片压小了一半，4 秒降到 2 秒。',[start('合并登录页和首页','合并这两件',False)]))
work('跑检查','把检查全跑一遍','有一项没过，旧测试写得太死。')
step('merge',result('合并这两件','两件合到一起了，没有冲突。',[start('把检查全跑一遍','跑检查',False)]))
work('改旧测试','那条旧测试','改好了，检查全过。')
step('check',result('跑检查','有一项检查没过，正在改。',[start('那条旧测试','改旧测试',False)]))
work('准备试用版','打一份试用版','试用版好了。')
step('fixed',result('改旧测试','检查全过了。',[start('打一份试用版','准备试用版',False)]))
if sys.argv[1:]==['progress']: raise SystemExit
todos=call('GET','/v1/todos'); todos=todos if isinstance(todos,list) else todos['todos']
tid={t['title']:t['id'] for t in todos}
step('ready',result('准备试用版','登录页和首页都好了。登录页多刷新几次，看还白不白；首页看打开快不快。',[['change_todo',{'todo_id':tid[t],'ready':'多刷新几次','result':'好了'}] for t in ('登录页偶尔白屏','首页打开得更快一点')]))
on('^登录页没问题了','好，这两件收走了。',[['settle_todos',{'todo_ids':[tid['登录页偶尔白屏'],tid['首页打开得更快一点']],'state':'done','said':'登录页没问题了，首页也快，都试过了，可以'}],start('接上付款','接付款',False)])
work('接付款','接上付款','付款接了一半。',tools=[code])
step('user2',lambda: say('登录页没问题了，首页也快，都试过了，可以'))
work('问清分期','问清分期怎么算','两种都行。')
step('pay',result('接付款','会员页年付在做，正在接付款。',[start('问清分期怎么算','问清分期',False)]))
if sys.argv[1:]==['pay']: raise SystemExit
work('接开票','接上开票','连不上开票服务。')
step('decide',result('问清分期','会员年付是一次付清，还是能分 3 期？分期要多做两天。',[start('接上开票','接开票',False),['tell_user',{'why':'decide'}]]))
work('重试开票','再试一次开票','x',fails=True)
step('stuck',result('接开票','开票服务连不上，试了 3 次，对方说账号到期了。要你去续一下，续好告诉我。',[start('再试一次开票','重试开票',False),['tell_user',{'why':'stuck'}]]))
step('failed',result('重试开票','再试一次也没成，这件先停下了。'))
step('member',result('会员页能买年付','会员页年付改好了，等开票通了一起合并。'))
