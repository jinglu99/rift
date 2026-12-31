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
names=['首页换好了','会员页换好了','登录页换好了','文章页换好了','商品页换好了','购物车换好了','结算页换好了','博客页头换好了','后台换好了','有一项检查没过：深色页面上的标志看不清，正在改。记录在 https://ci.example.com/shop/web-app/actions/runs/52924338898/jobs/163851659711/steps/12/logs/deep-dark-theme-contrast','检查全过了','邮件里的换好了']
on('^全站换新标志','派出去了，好了叫你试。',[start('第 0 步','第 0 步')])
work('第 0 步','第 0 步','好了。',tools=[code]); step('user',lambda: say('全站换新标志'))
for i,x in enumerate(names):
    work(f'第 {i+1} 步',f'第 {i+1} 步','好了。')
    step(x[:8],result(f'第 {i} 步',x+('' if x.startswith('有一项') else '。'),[start(f'第 {i+1} 步',f'第 {i+1} 步',False)]))
todos=call('GET','/v1/todos'); todos=todos if isinstance(todos,list) else todos['todos']; first=next(t for t in todos if t['title']=='第 0 步')
seven=[('会员能买年付','买一次年付，看账单对不对。'),('登录页白屏修好了','多刷新几次，看还白不白。'),('首页打开快了','打开首页，看快不快。'),('博客页头换了','看一眼页头。'),('邮件换了标志','给自己发一封测试邮件。'),('购物车能改数量','改一下数量，看合计变不变。'),('结算页少填两项','走一遍结算。')]
step('seven',result(f'第 {len(names)} 步','有 7 件可以试了：\n\n'+'\n\n'.join(f'## {a}\n{b}' for a,b in seven),[['change_todo',{'todo_id':first['id'],'ready':'看看标志','result':'都换好了'}]]))
