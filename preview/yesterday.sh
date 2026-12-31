#!/bin/bash
# has the first of what many.py played be from the day before, and starts riftd again
H=$(cd "$(dirname "$0")" && pwd); . "$H/env.sh"
kill "$(cat "$D/riftd.pid")"; sleep 3
python3 - "$D" <<'P'
import sqlite3,json,datetime,sys
D=sys.argv[1]; c=sqlite3.connect(D+'/desk/data/riftd.db'); b=json.load(open(D+'/boss.json')); n=0
for r,d in c.execute("select rowid,data from events where task_id=? order by seq",(b,)).fetchall():
    e=json.loads(d)
    if n<5:
        t=datetime.datetime.fromisoformat(e['ts'][:19])-datetime.timedelta(hours=18,minutes=5*(5-n)); e['ts']=t.isoformat()+'Z'; c.execute("update events set data=? where rowid=?",(json.dumps(e,ensure_ascii=False),r))
    n+=e['type']=='turn_done'
c.commit()
P
riftd_up
