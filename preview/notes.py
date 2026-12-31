# the app is in the background: one that asks nothing, then one for the user, then one that asks nothing
import os,sys,json,time
sys.argv=['x']; src=open(os.path.join(os.path.dirname(os.path.abspath(__file__)),'play.py')).read()
exec(src.split("ps=call(")[0]); b=json.load(open(f'{D}/boss.json')); script=json.load(open(f'{D}/script.json'))
exec(src[src.index('def say(t)'):src.index("work('登录页偶尔白屏'")]); n=len(turns())
def unread(): return [(t['status'],t.get('unread',0),t.get('hushed'),t.get('passing')) for t in call('GET','/v1/tasks') if t['id']==b]
work('整理旧图','把旧图整理一遍','理好了。'); on('^开始整理','好。',[start('把旧图整理一遍','整理旧图',False)])
if os.environ.get('PART')=='1':
    step('user',lambda: say('开始整理')); print(unread())
if os.environ.get('PART')=='2':
    work('换字体','把字体换掉','换好了。'); step('quiet',result('整理旧图','旧图理好了。',[start('把字体换掉','换字体',False)])); print(unread())
if os.environ.get('PART')=='3':
    on('「换字体」（t_','新字体要花钱买，买不买？',[['tell_user',{'why':'decide'}]]); step('decide',lambda: go('换字体')); print(unread())
