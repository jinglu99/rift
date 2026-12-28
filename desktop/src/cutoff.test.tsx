import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import { bossesOf, bossNote } from '../../shared/bosses';
import { cutDock, CutNews } from '../../shared/cutoff';
import { type Context, StatusWatcher } from '../../shared/notify';
import { routes } from '../../shared/routes';
import {
  asksToGoOn,
  defaultView,
  type Row,
  rowNote,
  sessionList,
} from '../../shared/sessionlist';
import { conversation, type DeviceTask } from '../../shared/state';
import type { CutOff, Event, Task } from '../../shared/types';
import { turnTimes } from '../../shared/turns';
import { Handed, OtherTasks } from './Bosses';
import { CutOffCard, CutOffDock } from './CutOff';
import type { RowContext } from './SessionList';
import { aTask } from './testtask';

const cut = (over: Partial<CutOff> = {}): CutOff => ({
  id: 'cut_1',
  cause: 'sleep',
  at: '2026-12-28T20:00:00Z',
  break: 'night',
  ...over,
});
const task = (
  id: string,
  over: Partial<Task> = {},
  c: Partial<CutOff> | null = {},
): DeviceTask => ({
  ...aTask({
    id,
    title: `任务 ${id}`,
    workdir: '/w/site',
    status: 'interrupted',
    ...(c ? { cut_off: cut(c) } : {}),
    ...over,
  }),
  device: '',
  key: id,
});
const none = () => {};
const c: RowContext = {
  me: 'u_me',
  now: new Date('2026-12-29T08:00:00Z'),
  selected: null,
  editing: null,
  deviceName: (d) => d || '本机',
  deviceOnline: () => true,
  deleting: new Set(),
  forkedFrom: () => undefined,
  unseen: () => false,
  onSelect: none,
  onMenu: none,
  onRename: none,
  onEdited: none,
};
const row = (t: DeviceTask, over: Partial<Row> = {}): Row => ({
  task: t,
  project: 'site',
  offline: false,
  time: t.updated_at,
  ...over,
});
const words = (html: string) => html.replace(/<[^>]+>/g, '|');
const card = (...rows: Row[]) =>
  renderToStaticMarkup(
    <CutOffCard
      rows={rows}
      c={c}
      actions={{ goOn: async () => null, later: async () => null }}
    />,
  );
const count = (out: string, what: string) => out.split(what).length - 1;

const list = (tasks: DeviceTask[], over = {}) =>
  sessionList({
    tasks,
    archived: false,
    view: defaultView,
    me: 'u_me',
    online: (d) => d !== 'away',
    same: new Map(),
    hidden: new Set(),
    order: ['', 'away'],
    deviceName: (d) => d,
    expanded: new Set(),
    limit: 5,
    recentHours: 4,
    now: c.now,
    ...over,
  });

describe('what the lists bring up', () => {
  it('has only what was cut off, may be gone on with and was not put off', () => {
    const tasks = [
      task('old'),
      task('new', {}, { at: '2026-12-28T21:00:00Z' }),
      task('later', {}, { later: true }),
      task('stopped', {}, null),
      task('archived', { archived: true }),
      task('amys', { created_by: 'u_amy' }),
      { ...task('off'), device: 'away' },
      task('waits', { status: 'waiting' }, null),
      // An older riftd or one that has it go on already.
      task('runs', { status: 'running' }),
    ];
    expect(list(tasks).cut.map((r) => r.task.id)).toEqual(['new', 'old']);
    expect(list(tasks, { archived: true }).cut).toEqual([]);
    // It stays in its group as well.
    const [group] = list([task('old')]).sections;
    expect(group.rows.map((r) => r.task.id)).toEqual(['old']);
    expect(asksToGoOn(tasks[2], 'u_me', () => true)).toBe(false);
  });

  it('says so in the rows, and that others were stopped', () => {
    expect(rowNote(task('a'), '', false)).toBe('上次没做完');
    expect(rowNote(task('a', {}, { later: true }), '', false)).toBe(
      '上次没做完',
    );
    expect(rowNote(task('a', {}, null), '', false)).toBe('已中断');
  });
});

describe('CutOffCard', () => {
  it('is not there without anything to go on with', () => {
    expect(card()).toBe('');
  });

  it('has one button for one task', () => {
    const out = card(row(task('a')));
    expect(words(out)).toContain('1 个任务上次没做完');
    expect(words(out)).toContain('site · 电脑睡眠时断开');
    expect(count(out, '>继续<')).toBe(1);
    expect(out).toContain('>先不管<');
    expect(out).not.toContain('全部继续');
  });

  it('has one for each and one for all of several', () => {
    const out = card(
      row(task('a')),
      row(task('b', {}, { cause: 'restart' })),
      row(task('c', {}, { cause: '' })),
      row(task('d'), { boss: '小北' }),
    );
    expect(words(out)).toContain('4 个任务上次没做完');
    expect(count(out, '>继续<')).toBe(4);
    expect(count(out, '>全部继续<')).toBe(1);
    expect(words(out)).toContain('重启时断开');
    // Nobody knows why: it must not say that it was the sleep.
    expect(words(out)).toContain('site · 没做完就断开了');
    expect(words(out)).toContain('site · 小北派出的');
  });

  it('folds away what is too much', () => {
    const rows = ['a', 'b', 'c', 'd', 'e', 'f'].map((id) => row(task(id)));
    expect(count(card(...rows), 'cut-open')).toBe(4);
    expect(words(card(...rows))).toContain('还有 2 个');
    expect(count(card(...rows.slice(0, 5)), 'cut-open')).toBe(5);
  });

  it('shows that one waits for the network and why another failed', () => {
    const out = card(
      row(task('a', {}, { failed: '还连不上网络' })),
      row(task('b', {}, { going: true })),
    );
    expect(out).toContain('role="alert">还连不上网络');
    expect(count(out, '>再试一次<')).toBe(1);
    expect(words(out)).toContain('正在等网络恢复…');
    expect(count(out, '>继续<')).toBe(0);
    // Nothing is left to have go on while the only one waits.
    expect(card(row(task('b', {}, { going: true })))).toContain('disabled');
  });
});

describe('CutOffDock', () => {
  const dock = (t: DeviceTask) =>
    renderToStaticMarkup(
      <CutOffDock task={t} disabled={false} onContinue={none} />,
    );
  it('is there also after the user put it off, and only then', () => {
    expect(dock(task('a', {}, { later: true }))).toContain('>继续<');
    expect(dock(task('a', {}, null))).toBe('');
    expect(dock(task('a', { status: 'running' }))).toBe('');
  });
  it('says what happened and what will', () => {
    expect(cutDock(cut()).text).toBe(
      '电脑睡眠时断开了。继续后会先核对做到哪了，再接着做',
    );
    expect(cutDock(cut({ cause: '' })).text).not.toContain('睡眠');
    // From a newer riftd.
    expect(cutDock(cut({ cause: 'fire' as never })).text).toContain(
      '没做完就断开了',
    );
    expect(cutDock(cut({ failed: '还连不上网络' }))).toMatchObject({
      title: '没能继续',
      button: '再试一次',
      bad: true,
    });
  });
});

describe('a boss', () => {
  const boss = task('b', { role: 'boss', status: 'idle', title: '小北' }, null);
  const work = task('t', { parent_task_id: 'b' });
  it('has work that waits for the user', () => {
    const of = (t: DeviceTask) =>
      bossesOf({
        tasks: [boss, t],
        categories: {},
        order: [''],
        online: () => true,
        now: c.now,
      })[0];
    expect(bossNote(of(work))).toBe('1 件等你');
    expect(
      bossNote(of(task('t', { parent_task_id: 'b' }, { later: true }))),
    ).toBe('没有在做的事');
  });
  it('lets it go on from its own conversation', () => {
    const draw = (t: DeviceTask) =>
      renderToStaticMarkup(
        <OtherTasks.Provider
          value={{
            find: () => t,
            deviceName: () => '本机',
            online: () => true,
            open: none,
            goOn: async () => {},
          }}
        >
          <Handed ids={['t']} device="" />
        </OtherTasks.Provider>,
      );
    expect(words(draw(work))).toContain('上次没做完，等你决定');
    expect(draw(work)).toContain('>继续<');
    expect(draw(task('t', {}, null))).not.toContain('>继续<');
  });
});

describe('the conversation', () => {
  const ev = (seq: number, e: Partial<Event>) =>
    ({ task_id: 't', seq, ts: `2026-12-28T08:0${seq}:00Z`, ...e }) as Event;
  const events = [
    ev(1, { type: 'user_message', text: '做' }),
    ev(2, {
      type: 'status',
      status: 'interrupted',
      cut: true,
      text: '电脑睡眠时断开了，这一轮没做完',
    }),
    ev(3, { type: 'user_message', text: '接着做上次没做完的', resumed: true }),
    ev(4, { type: 'assistant_text', text: '先核对' }),
  ];
  it('tells both apart from what the user did', () => {
    const items = conversation(events);
    expect(items.map((i) => [i.kind, 'text' in i ? i.text : ''])).toEqual([
      ['user', '做'],
      ['note', '电脑睡眠时断开了，这一轮没做完'],
      ['note', '接着做上次没做完的'],
      ['say', '先核对'],
    ]);
    expect(turnTimes(events).running).toBe('2026-12-28T08:03:00Z');
  });
});

describe('notifications', () => {
  const memory = (init: Record<string, string> = {}) => ({
    getItem: (k: string) => init[k] ?? null,
    setItem: (k: string, v: string) => {
      init[k] = v;
    },
  });
  const ctx = (over: Partial<Context> = {}): Context => ({
    enabled: true,
    muted: new Set(),
    viewing: null,
    focused: true,
    ...over,
  });
  const see = (
    w: StatusWatcher,
    news: CutNews,
    t: DeviceTask,
    over: Partial<Context> = {},
  ) => w.see({ kind: 'task', task: t, device: t.device }, ctx(over), news);

  it('tells of one sleep once, whatever it cut off', () => {
    const store = memory();
    const w = new StatusWatcher(0);
    const news = new CutNews(store);
    expect(see(w, news, task('a'))).toEqual({
      key: 'a',
      title: '有任务上次没做完',
      body: '电脑睡眠时断开：任务 a。打开 Rift 可以继续',
    });
    expect(see(w, news, task('b'))).toBeNull();
    // Going on failed: that is no other sleep.
    expect(
      see(w, news, task('a', {}, { id: 'cut_2', failed: 'x' })),
    ).toBeNull();
    // The app was started anew.
    const again = new CutNews(store);
    expect(see(new StatusWatcher(0), again, task('c'))).toBeNull();
    expect(see(w, again, task('c', {}, { break: 'another' }))).not.toBeNull();
    // On another device it is another sleep.
    expect(see(w, again, { ...task('d'), device: 'nB' })).not.toBeNull();
  });

  it('leaves alone who put it off, muted it or looks at it', () => {
    const w = new StatusWatcher(0);
    const news = new CutNews(memory());
    expect(see(w, news, task('a', {}, { later: true }))).toBeNull();
    expect(see(w, news, task('a'), { enabled: false })).toBeNull();
    expect(see(w, news, task('a'), { viewing: 'a' })).toBeNull();
    // Looking at it counts as being told.
    expect(see(w, news, task('b'))).toBeNull();
  });

  it('says nothing of a task the user stopped', () => {
    const news = new CutNews(memory());
    expect(see(new StatusWatcher(0), news, task('a', {}, null))).toBeNull();
  });
});

it('names what the user saw', () => {
  expect(routes.continueTask('nB', 't/1', 'cut_1')).toEqual({
    method: 'POST',
    path: '/v1/devices/nB/v1/tasks/t%2F1/continue',
    body: { cut_off_id: 'cut_1' },
  });
  expect(routes.continueLater('', 't1', 'cut_1').path).toBe(
    '/v1/tasks/t1/continue/later',
  );
});
