import { readFileSync } from 'node:fs';
import { describe, expect, it, vi } from 'vitest';
import { type Boards, columnsOf, things, waitingIn } from '../../shared/board';
import { apart, bossesOf, within } from '../../shared/bosses';
import {
  forgotWorks,
  lostWorks,
  missedWorks,
  packWorks,
  restoredWorks,
  Retry,
  tookWork,
  tookWorks,
  unpackWorks,
  wentAway,
} from '../../shared/lastworks';
import { pageMarks, pageOf, turnTo } from '../../shared/sidepages';
import type { DeviceTask } from '../../shared/state';
import type {
  ArchiveWorkResponse,
  Category,
  Device,
  Task,
  Todo,
  Work,
  WorkList,
  WorkPlace,
} from '../../shared/types';
import {
  archiveText,
  asWorks,
  boardsApart,
  bossOfWork,
  callsIn,
  decidedOf,
  fateRow,
  foldFates,
  foldPieces,
  foldPlaces,
  heldText,
  type HereWork,
  howNote,
  howOf,
  inWorks,
  keepsOthers,
  keepsText,
  markOfWork,
  orderText,
  pieceNote,
  pieceRows,
  placeRows,
  shortOf,
  sidePieces,
  sideWorks,
  standsApart,
  stepsIn,
  talkAway,
  workCard,
  workNote,
  worksHere,
  worksNotes,
  worksOn,
  workSum,
} from '../../shared/workview';

const example = <T>(name: string): T =>
  JSON.parse(
    readFileSync(
      new URL(`../../shared/examples/works/${name}.json`, import.meta.url),
      'utf8',
    ),
  ) as T;
const list = example<WorkList>('list');
const [member, logo, photos] = list.works;
const waiting = example<Todo>('todo-waiting');

const at = '2027-01-01T08:00:00Z';
const task = (id: string, of: Partial<DeviceTask> = {}): DeviceTask =>
  ({
    id,
    key: id,
    device: '',
    title: id,
    status: 'idle',
    agent: 'claude-code',
    updated_at: at,
    created_at: at,
    last_error: '',
    ...of,
  }) as DeviceTask;
const todo = (id: string, of: Partial<Todo> = {}): Todo => ({
  id,
  title: id,
  state: 'doing',
  created_at: at,
  updated_at: at,
  version: 1,
  column: 'now',
  ...of,
});
const online = () => true;
const boss = { name: '小北', off: false };
const facts = { boss, deviceName: (d: string) => d || '书房 Mac' };

// One that the board and the tasks agree about: web-app is being changed with another behind it, shop-api as well.
const tasks = [
  task('t_boss', { role: 'boss', category_id: 'work', title: '小北' }),
  task('t_talk1', {
    role: 'boss_chat',
    category_id: 'work',
    work: { id: member.id, title: member.title, talk: true },
  }),
  task('t_web1', { status: 'running', parent_task_id: 't_talk1' }),
  task('t_shop1', { status: 'running', parent_task_id: 't_talk1' }),
  task('t_web2', { parent_task_id: 't_talk1' }),
  task('t_look1', { parent_task_id: 't_talk1' }),
  task('t_alone', { status: 'running', parent_task_id: 't_boss' }),
];
const inMember = { work: { id: member.id, title: member.title } };
const board: Boards = {
  '': {
    todos: [
      todo('todo_web1', {
        ...inMember,
        task_id: 't_web1',
        title: '会员页加上年付价格',
        category_id: 'work',
        card: { doing: '正在改价格' },
      }),
      todo('todo_shop1', { ...inMember, task_id: 't_shop1' }),
      waiting,
      todo('todo_look1', {
        ...inMember,
        task_id: 't_look1',
        column: 'finished' as Todo['column'],
      }),
      todo('todo_mail1', { ...inMember, state: 'next', column: 'next' }),
      todo('todo_alone', { task_id: 't_alone', category_id: 'work' }),
    ],
  },
};
const seenOf = (...works: Work[]) => ({ '': { list: { works }, live: true } });
const here = (
  w: Work = member,
  boards: Boards = board,
  of: DeviceTask[] = tasks,
): HereWork =>
  worksHere({ seen: seenOf(w), boards, tasks: of, online }).find(
    (x) => x.id === w.id,
  )!;

// A work with tasks that stand as given, each in a project of its own unless it says otherwise.
type Is = {
  column: Todo['column'];
  wait?: Todo['wait'];
  error?: string;
  place?: string;
  more?: Partial<Todo>;
  task?: Partial<Task>;
};
function made(
  parts: Is[],
  of: Partial<Work> = {},
  places?: Partial<WorkPlace>[],
  // How the conversation is, and what else there is.
  more: { talk?: Partial<DeviceTask>; tasks?: DeviceTask[] } = {},
): HereWork {
  const ids = parts.map((p, i) => p.place ?? `p${i + 1}`);
  return worksHere({
    seen: seenOf({
      ...member,
      places: (places ?? [...new Set(ids)].map((id) => ({ id }))).map((p) => ({
        name: `项目${p.id}`,
        how: 'copy',
        project: `/code/${p.id}`,
        dir: `/w/${p.id}`,
        id: '',
        ...p,
      })),
      tasks: parts.map((_, i) => ({
        task_id: `a${i}`,
        todo_id: `b${i}`,
        title: `事${i}`,
        changes: ids[i] ? [ids[i]] : [],
      })),
      ...of,
    }),
    boards: {
      '': {
        todos: parts.map((p, i) =>
          todo(`b${i}`, {
            task_id: `a${i}`,
            title: `事${i}`,
            column: p.column,
            wait: p.wait,
            work: { id: member.id, title: member.title },
            ...(p.error ? { halt: { why: 'error' } } : {}),
            ...p.more,
          }),
        ),
      },
    },
    tasks: [
      task(member.talk.task_id, more.talk),
      ...parts.map((p, i) =>
        task(`a${i}`, {
          status: p.error ? 'error' : p.column === 'now' ? 'running' : 'idle',
          last_error: p.error ?? '',
          active_at: `2027-01-01T0${i}:00:00Z`,
          ...p.task,
        }),
      ),
      ...(more.tasks ?? []),
    ],
    online,
  })[0];
}
const rows = (w: HereWork) => pieceRows(w, online);
const sum = (w: HereWork) => workSum(w, rows(w), facts);

describe('works as a client has them', () => {
  it('says of each task how it stands, by the board and the task', () => {
    expect(
      rows(here()).map((r) => [r.name, r.look, r.place?.name, r.aside]),
    ).toEqual([
      ['会员页加上年付价格', 'goes', 'web-app', undefined],
      ['todo_shop1', 'goes', 'shop-api', undefined],
      ['账单页显示年付', 'lined', 'web-app', '等上一个'],
      ['todo_look1', 'done', undefined, undefined],
      ['todo_mail1', 'lined', 'shop-api', '在排队'],
    ]);
    expect(here().stand).toEqual(member.stand);
  });

  it('adds what waits for room on the device of the boss', () => {
    const without = {
      ...member,
      tasks: member.tasks.filter((t) => t.task_id),
      stand: { ...member.stand, waiting: 1 },
    };
    const w = here(without);
    expect(w.pieces).toHaveLength(5);
    expect(w.stand.waiting).toBe(2);
  });

  it('leaves out what is not to be done any more', () => {
    const w = made([
      { column: 'now' },
      { column: 'done', more: { state: 'dropped' } },
    ]);
    expect(rows(w).map((r) => r.name)).toEqual(['事0']);
    expect(sum(w).title).toBe('1 个任务在做');
  });

  it('goes by what its device says while something of it is not here', () => {
    const w = here(logo, {}, []);
    expect(w.stand).toEqual(logo.stand);
    expect(rows(w).every((r) => r.look === 'done')).toBe(true);
  });

  it('is as it was while its device is away, and nothing can be done', () => {
    const [w] = worksHere({
      seen: { d1: { list: { works: [logo] }, live: false } },
      boards: {},
      tasks: [],
      online: () => false,
    });
    expect(sum(w)).toEqual({
      title: '可以试了',
      sub: '「d1」离线了，这是它离线前的样子',
      acts: [],
    });
    expect(shortOf(w, rows(w))).toBe('离线');
    expect(workCard(w, { online }).acts).toEqual([]);
  });

  it('is only to be looked at once its boss is given up', () => {
    const w = here(logo, {}, []);
    const off = { name: '小北', off: true };
    expect(workSum(w, rows(w), { ...facts, boss: off }).acts).toEqual([
      'archive',
    ]);
    const cat = (off: boolean) =>
      ({
        '': [{ id: 'work', name: '网店', ways: { name: '小北' }, off }],
      }) as unknown as Record<string, Category[]>;
    expect(bossOfWork(logo, cat(true))).toEqual(off);
    expect(bossOfWork(logo, cat(false)).off).toBe(false);
    expect(bossOfWork({ category_id: 'x' }, cat(false)).off).toBe(true);
    // Nothing is known of any yet.
    expect(bossOfWork(logo, {})).toEqual({ name: '总管', off: false });
  });
});

describe('what is listed where', () => {
  const works = [here()];
  const has = inWorks(works);

  it('has the tasks of a work and its conversation with the work alone', () => {
    const bosses = bossesOf({
      tasks,
      categories: {},
      order: [''],
      online,
      now: new Date(at),
    });
    const [b] = bosses;
    expect(b.work).toHaveLength(5);
    const own = apart(b, standsApart(works), online);
    expect(own.work.map((t) => t.id)).toEqual(['t_alone']);
    expect(own.talks).toEqual([]);
    expect(own.running).toBe(1);
    const its = within(b, has, online);
    expect(its.work.map((t) => t.id)).not.toContain('t_alone');
    expect(its.talks).toEqual([]);
    expect(things(boardsApart(board)).map((t) => t.id)).toEqual(['todo_alone']);
    // Without a work nothing is another.
    const none = { '': { todos: [todo('x')] } };
    expect(boardsApart(none)).toBe(none);
    // One of a work that was put away does not turn up below the boss again.
    expect(standsApart([])({ id: 'x', device: '', ...inMember })).toBe(true);
    expect(standsApart([])({ id: 'x', device: '' })).toBe(false);
  });

  it('turns to the page of the bosses, and waits until works were told of', () => {
    const t = tasks[2];
    const its = { ...t, ...inMember };
    expect(pageOf(t, [], works)).toBe('bosses');
    expect(pageOf(t, [], [])).toBe('tasks');
    expect(turnTo(its, [], true, { list: [], read: false })).toBeUndefined();
    expect(turnTo(its, [], true, { list: [], read: true })).toBe('tasks');
    expect(turnTo(its, [], false, { list: works, read: true })).toBe('bosses');
  });

  it('shows five, and always the one on screen with its tasks', () => {
    const many = Array.from({ length: 8 }, (_, i) => ({
      ...here(),
      id: `w${i}`,
      key: `w${i}`,
      pieces: [],
      talkTask: task(`talk${i}`),
    }));
    const side = sideWorks(many, { on: 'talk7', all: false });
    expect(side.rows.map((r) => r.work.id)).toEqual([
      'w0',
      'w1',
      'w2',
      'w3',
      'w4',
      'w7',
    ]);
    expect(side.rows.filter((r) => r.open).map((r) => r.work.id)).toEqual([
      'w7',
    ]);
    expect(side.more).toBe(2);
    const w = made(
      Array.from({ length: 6 }, () => ({ column: 'now' as const })),
    );
    const its = sidePieces(w, { on: 'a0', all: false, online });
    expect(its.rows.map((r) => r.key)).toEqual(['a5', 'a4', 'a3', 'a0']);
    expect(its.more).toBe(2);
    expect(worksOn([w], 'd1')).toEqual([]);
    expect(worksOn([w], '')).toEqual([w]);
  });

  it('names the boss where there are several', () => {
    const p = { boss, online };
    expect(workNote(here(), { ...p, several: false })).toBe(
      '2 个项目 · 2 个任务在做',
    );
    expect(workNote(here(), { ...p, several: true })).toBe(
      '小北 · 2 个任务在做',
    );
    expect(pieceNote(rows(here())[2])).toBe('web-app · 等上一个');
    expect(pieceNote(rows(here())[3])).toBe('不改项目');
  });

  it('says what cannot be read, and which devices are too old, only to who has some', () => {
    const broken = example<WorkList>('list-broken');
    const device = (name: string, keeps: boolean) =>
      ({
        mine: true,
        online: true,
        info: { device_id: name, name, keeps_works: keeps, platform: 'darwin' },
      }) as unknown as Device;
    const p = {
      devices: [device('书房 Mac', true), device('客厅电脑', false)],
      deviceName: (d: string) => d,
    };
    expect(worksNotes({ ...p, seen: {}, works: [] })).toEqual([]);
    expect(
      worksNotes({
        ...p,
        seen: { '': { list: broken, live: true } },
        works: [],
      }),
    ).toEqual([broken.broken]);
    expect(worksNotes({ ...p, seen: {}, works: [here()] })).toEqual([
      '「客厅电脑」上的 Rift 要更新，才能在那里做工作',
    ]);
  });
});

describe('how a work stands', () => {
  it.each<[string, Is[], string, string | undefined]>([
    [
      'at work',
      [{ column: 'now' }, { column: 'now' }],
      '2 个任务在做',
      '都做好了叫你试',
    ],
    [
      'one after the other',
      [
        { column: 'finished' as Todo['column'], place: 'p1' },
        { column: 'now', place: 'p1' },
        { column: 'next', place: 'p1' },
      ],
      '第 2 个任务在做',
      '前一个做完，后一个自动开始',
    ],
    ['only in line', [{ column: 'next' }], '1 个任务在排队', '轮到了自动开始'],
    [
      'one failed',
      [{ column: 'you', wait: 'stopped', error: '连不上' }, { column: 'now' }],
      '1 个出错，1 个在做',
      '别的不受影响，照常在做',
    ],
    ['one asks', [{ column: 'you', wait: 'ask' }], '1 个等你', undefined],
    [
      'many to see to',
      [
        ...Array.from({ length: 5 }, () => ({
          column: 'you' as const,
          wait: 'ask' as const,
        })),
        { column: 'now' as const },
        { column: 'done' as const },
      ],
      '5 件要你管',
      '另外 1 个在做，1 个做好了',
    ],
    [
      'to be checked',
      [{ column: 'finished' as Todo['column'] }],
      '都做好了',
      '小北检查完叫你试',
    ],
    ['nothing yet', [], '刚建好', '小北正在安排任务'],
  ])('%s', (_, parts, title, sub) => {
    expect(sum(made(parts))).toMatchObject({ title, ...(sub ? { sub } : {}) });
  });

  it('can be tried once all are through, and is over after that', () => {
    const w = made([
      { column: 'finished' as Todo['column'] },
      { column: 'you', wait: 'test', more: { ready: '打开首页' } },
    ]);
    expect(sum(w)).toEqual({
      title: '可以试了',
      ready: '打开首页',
      acts: ['fine', 'back'],
    });
    const over = made([{ column: 'done' }], { ended_at: at });
    expect(sum(over)).toMatchObject({ title: '已结束', acts: ['archive'] });
    const [gone] = example<WorkList>('list-archived').works;
    expect(sum(here(gone, {}, []))).toMatchObject({
      title: '已归档',
      sub: '有 1 份没清掉，都还在',
      acts: [],
    });
  });

  it('tells steps from a sentence', () => {
    expect(stepsIn('1. 打开首页\n2. 换成深色')).toEqual([
      '打开首页',
      '换成深色',
    ]);
    expect(stepsIn('打开首页\n换成深色')).toEqual([]);
    expect(stepsIn('1. 打开首页')).toEqual([]);
  });

  it('shows what is to be seen to, and folds the rest by kind', () => {
    const many = made([
      { column: 'done' },
      { column: 'done' },
      ...Array.from({ length: 4 }, () => ({ column: 'now' as const })),
      { column: 'next' },
      { column: 'you', wait: 'stopped', error: '连不上' },
    ]);
    const { shown, folds } = foldPieces(rows(many));
    expect(shown.map((r) => r.look)).toEqual(['bad', 'goes', 'goes']);
    expect(shown[0].note).toBe('连不上');
    // A single one keeps its place among the lines.
    expect(folds.map((f) => [f.look, f.rows.length])).toEqual([
      ['goes', 2],
      ['lined', 1],
      ['done', 2],
    ]);
    expect(folds[0].text).toBe('还有 2 个在做');
    expect(folds[2].text).toBe('2 个做好了');
    // All of what the user has to see to shows, however much that is.
    const see = made(
      Array.from({ length: 5 }, () => ({
        column: 'you' as const,
        wait: 'ask' as const,
      })),
    );
    expect(foldPieces(rows(see)).shown).toHaveLength(5);
    const three = made([{ column: 'done' }, { column: 'done' }]);
    expect(foldPieces(rows(three)).folds.map((f) => f.text)).toEqual([
      '2 个都做好了',
    ]);
  });

  it('says of each folder what is done there and what is wrong with it', () => {
    const note = (w: HereWork) =>
      placeRows(w, rows(w)).map((r) => [r.place.name, r.note, !!r.bad]);
    expect(note(here())).toEqual([
      ['web-app', '1 个任务在改，1 个在等', false],
      ['shop-api', '1 个任务在改，1 个在等', false],
      ['设计文档', '只看', false],
    ]);
    expect(note(here(photos, {}, []))).toEqual([
      ['旅行照片', '磁盘没接上', true],
      ['blog', '文件夹不在了', true],
    ]);
    const merged = made([{ column: 'done' }], {}, [
      { id: 'p1', merged_at: at },
      { id: 'p2' },
    ]);
    expect(note(merged).map((x) => x[1])).toEqual(['合进项目了', '还没开始']);
  });

  it('folds many folders, but none that is wrong', () => {
    const w = made(
      [{ column: 'you', wait: 'stopped', error: 'x' }, { column: 'now' }],
      {},
      [
        { id: 'p1' },
        { id: 'p2' },
        ...Array.from({ length: 5 }, (_, i) => ({ id: `q${i}` })),
        { id: 'l1', how: 'look' as const },
        { id: 'l2', how: 'look' as const },
      ],
    );
    const { shown, folds } = foldPlaces(placeRows(w, rows(w)));
    expect(shown.map((r) => r.place.id)).toEqual(['p1', 'p2', 'q0']);
    expect(folds.map((f) => f.text)).toEqual(['还有 4 个项目，2 个只看的']);
    expect(foldPlaces(placeRows(w, rows(w)), 2).shown).toHaveLength(2);
    // The only one left says more by its name.
    const four = made(
      [{ column: 'now' }],
      {},
      ['p1', 'p2', 'p3', 'p4'].map((id) => ({ id })),
    );
    const all = foldPlaces(placeRows(four, rows(four)));
    expect(all.shown.map((r) => r.place.id)).toEqual(['p1', 'p2', 'p3', 'p4']);
    expect(all.folds).toEqual([]);
  });

  it('offers to let others go first only while some wait for one that stands still', () => {
    const holds = (more: object) =>
      made([
        {
          column: 'you',
          wait: 'ask',
          task: {
            status: 'waiting',
            holds: { work_id: member.id, place: 'web-app', ...more },
          },
        },
      ]);
    const keeps = (more: object) => keepsOthers(holds(more).pieces[0].task);
    expect(keeps({ halfway: true, waiting: 1 })).toBe(1);
    expect(keeps({ halfway: true })).toBe(0);
    expect(keeps({ waiting: 1 })).toBe(0);
    const t = holds({ halfway: true, waiting: 1 }).pieces[0].task!;
    expect(keepsText(t)).toBe(
      '在等你批准，后面有 1 个任务等它。让别的先做会先停下它',
    );
    expect(heldText(waiting.waits_for!)).toBe(
      '在等「会员页加上年付价格」改完 web-app，它一停就发',
    );
    expect(heldText({ ...waiting.waits_for!, halfway: true })).toContain(
      '停在半路',
    );
  });

  it('has the order of merging and the last things that were settled', () => {
    expect(orderText(member)).toBe('先合 shop-api，再合 web-app');
    const decided = Array.from({ length: 5 }, (_, i) => ({ text: `${i}`, at }));
    const w = { ...member, record: { ...member.record, decided } };
    expect(decidedOf(w).last.map((d) => d.text)).toEqual(['2', '3', '4']);
    expect(decidedOf(w).before).toHaveLength(2);
  });
});

describe('works on the board', () => {
  const cols = (w: HereWork, boards: Boards) =>
    columnsOf(asWorks(things(boards), [w]));

  it('are one thing each, which counts once', () => {
    const list = asWorks(things(board), [here()]);
    expect(list.map((t) => t.whole?.id ?? t.id)).toEqual([
      'todo_alone',
      member.id,
    ]);
    expect(columnsOf(list).now.map((t) => t.title)).toContain(member.title);
    expect(waitingIn(list)).toBe(0);
    expect(asWorks(things(board), [])).toHaveLength(6);
  });

  it('leaves what was put aside or dropped, and what is over with the work', () => {
    const todos = [
      todo('b0', { task_id: 'a0', column: 'now', ...inMember }),
      todo('b1', { column: 'later', state: 'later', ...inMember }),
      todo('b2', { column: 'done', state: 'dropped', ...inMember }),
    ];
    const w = made([{ column: 'now' }]);
    expect(cols(w, { '': { todos } }).later.map((t) => t.id)).toEqual(['b1']);
    expect(cols(w, { '': { todos } }).done.map((t) => t.id)).toEqual(['b2']);
    const over = { ...w, stand: { column: 'ended' as const } };
    expect(cols(over, { '': { todos } }).now.map((t) => t.id)).toEqual(['b0']);
  });

  it('has a line for each project, and what one click can do', () => {
    const card = workCard(here(), { online });
    expect(card).toMatchObject({
      text: member.record.goal,
      acts: [],
      foot: '工作 · 5 个任务',
    });
    expect(card.rows.map((r) => [r.name, r.note])).toEqual([
      ['web-app', '正在改价格'],
      ['shop-api', '1 个任务在做'],
    ]);
    const bad = made([
      { column: 'now' },
      { column: 'you', wait: 'stopped', error: '连不上测试环境' },
      ...Array.from({ length: 3 }, () => ({ column: 'done' as const })),
    ]);
    const one = workCard(bad, { online });
    expect(one.text).toBe('一个项目出错停下了，别的不受影响');
    expect(one.rows[0]).toMatchObject({
      name: '项目p2',
      note: '连不上测试环境',
      bad: true,
    });
    expect(one.acts.map((a) => a.label)).toEqual([
      '让 项目p2 接着做',
      '去看看',
      '其他处理',
    ]);
    expect(one.more).toMatchObject({
      text: '还有 2 个',
      rest: '做好了',
      yours: false,
    });
    expect(one.foot).toBe('工作 · 5 个项目，5 个任务');
  });

  it('only leads to the work where there is more than one to see to', () => {
    const w = made(
      Array.from({ length: 5 }, (_, i) => ({
        column: 'you' as const,
        wait: 'stopped' as const,
        error: `错${i}`,
      })),
    );
    const card = workCard(w, { online });
    expect(card.text).toBe('5 个项目要你看一下');
    expect(card.acts).toEqual([{ act: 'open', label: '去看看' }]);
    expect(card.more).toMatchObject({
      text: '还有 2 个',
      bad: '出错',
      rest: '',
      yours: true,
    });
  });

  it('asks once about all of it when it can be tried', () => {
    const w = made([
      { column: 'finished' as Todo['column'] },
      { column: 'you', wait: 'test', more: { ready: '打开首页' } },
    ]);
    const card = workCard(w, { online });
    expect(card.text).toBe('做好了，要你亲手试：打开首页');
    expect(card.acts.map((a) => a.label)).toEqual(['没问题', '还有问题']);
  });
});

describe('putting a work away', () => {
  const { work, fates } = example<ArchiveWorkResponse>('archive-preview');
  const titleOf = (id: string) => (id === 't_r1' ? '网页换标志' : undefined);

  it('says what would stay and why', () => {
    expect(archiveText(work, fates)).toMatchObject({
      title: `归档“${work.title}”？`,
      body: '有 1 份改动没合，会留着不删。对话和记录也留着。',
      confirm: '归档，留下没合的',
    });
    const { shown, folds } = foldFates(fates.map((f) => fateRow(f, titleOf)));
    expect(folds).toEqual([]);
    expect(shown.map((r) => [r.name, r.note])).toEqual([
      ['shop-api', '都合进项目了，会删掉'],
      ['web-app，网页换标志', '有 3 处改动没合，留着不删'],
      ['设计文档', '用的是原来的那份，不会动'],
    ]);
    expect(
      archiveText(
        work,
        fates.filter((f) => f.kind !== 'stays'),
      ).confirm,
    ).toBe('归档');
  });

  it('never folds what stays', () => {
    const many = [
      ...Array.from({ length: 14 }, (_, i) => ({
        ...fates[1],
        place_id: `s${i}`,
      })),
      ...Array.from({ length: 9 }, (_, i) => ({
        ...fates[0],
        place_id: `g${i}`,
      })),
      fates[2],
    ].map((f) => fateRow(f, titleOf));
    const { shown, folds } = foldFates(many);
    expect(shown.filter((r) => r.kind === 'stays')).toHaveLength(14);
    expect(shown.at(-1)?.kind).toBe('link');
    expect(folds.map((f) => f.text)).toEqual(['9 份都合好了，会删掉']);
  });
});

describe('what is kept of works', () => {
  const seen = tookWorks({}, 'd1', list);

  it('is there as it was while a device is away, without what was said', () => {
    const away = wentAway(seen, () => false);
    expect(away.d1).toMatchObject({ live: false, list });
    expect(wentAway(away, () => false)).toBe(away);
    const back = unpackWorks(packWorks('u1', away), 'u1')!;
    expect(back.d1.live).toBe(false);
    expect(back.d1.list.works).toHaveLength(3);
    expect(JSON.stringify(back)).not.toContain('不要分期');
    expect(unpackWorks(packWorks('u1', away), 'u2')).toBeNull();
    expect(unpackWorks('{', 'u1')).toBeNull();
    expect(forgotWorks(seen, ['d1'])).toEqual({});
  });

  it('goes without what riftd leaves out of an empty one', () => {
    const bare = { ...member, places: null, tasks: null, record: {} };
    const got = tookWorks({}, 'd1', {
      works: [bare as unknown as Work],
    });
    const [w] = worksHere({ seen: got, boards: {}, tasks: [], online });
    expect(sum(w).title).toBe('刚建好');
    expect(decidedOf(w).last).toEqual([]);
    expect(
      tookWorks({}, 'd1', { works: null as unknown as Work[] }).d1.list.works,
    ).toEqual([]);
  });

  it('takes in an answer, unless it is older than what is there', () => {
    const named = { ...member, version: 8, title: '新名字' };
    expect(tookWork(seen, 'd1', named).d1.list.works[0].title).toBe('新名字');
    expect(tookWork(seen, 'd1', { ...named, version: 1 })).toBe(seen);
    const put = tookWork(seen, 'd1', { ...named, archived_at: at });
    expect(put.d1.list.works).toHaveLength(2);
  });
});

describe('what came after the user said that it is right', () => {
  const ended = (more: Partial<DeviceTask>) =>
    made([{ column: 'done' }], { ended_at: at }, undefined, {
      tasks: [
        task('t_merge', {
          title: '合进主线',
          work: { id: member.id, title: member.title },
          ...more,
        }),
      ],
    });

  it.each<[string, Partial<DeviceTask>, string, string | undefined]>([
    ['failed', { status: 'error', last_error: '冲突' }, '1 个出错', 'you'],
    ['stopped', { status: 'interrupted' }, '1 个停下了', 'you'],
    ['asks', { status: 'waiting' }, '1 个等你', 'you'],
    ['is at work', { status: 'running' }, '1 个任务在做', 'goes'],
    ['is through', {}, '已结束', undefined],
    ['was put away', { status: 'error', archived: true }, '已结束', undefined],
  ])('is not over while it %s', (_, more, said, mark) => {
    const w = ended(more);
    expect(shortOf(w, rows(w))).toBe(said);
    expect(markOfWork(w)).toBe(mark);
    expect(callsIn(w)).toBe(mark === 'you');
    const marks = pageMarks({
      tasks: [],
      bosses: [],
      works: [w],
      me: 'u',
      online,
      hidden: new Set(),
    });
    expect(marks.bosses).toBe(mark === 'you' ? 'you' : undefined);
  });

  it('can be put away where it is not on the board, so that nothing waits for it', () => {
    const [, row] = rows(ended({ status: 'error' }));
    expect(row).toMatchObject({ look: 'bad', settles: 'archive' });
    expect(rows(ended({ status: 'waiting' }))[1].settles).toBeUndefined();
  });

  it('waits in line for its folder, and is not through', () => {
    const w = ended({
      waits_for: {
        work_id: member.id,
        place: 'web-app',
        task_id: 'a0',
        title: '会员页',
      },
    });
    expect(rows(w)[1]).toMatchObject({ look: 'lined', aside: '等上一个' });
    expect(w.stand).toMatchObject({ column: 'now', waiting: 1 });
  });
});

describe('what the board has no more', () => {
  // Only the last of what is over is read, so the one of t_r1 is not there.
  const old = (stand: Work['stand'], own: Partial<DeviceTask> = {}) =>
    worksHere({
      seen: seenOf({
        ...logo,
        stand,
        tasks: [
          { task_id: 't_r1', todo_id: 'todo_r1', title: '一', changes: [] },
          { task_id: 't_r2', todo_id: 'todo_r2', title: '二', changes: [] },
        ],
      }),
      boards: {
        '': {
          todos: [
            todo('todo_r2', {
              task_id: 't_r2',
              column: 'you',
              wait: 'test',
              work: { id: logo.id, title: logo.title },
            }),
          ],
        },
      },
      tasks: [task('t_r1', own), task('t_r2')],
      online,
    })[0];
  const test = { column: 'you', wait: 'test', done: 2 } as Work['stand'];

  it('goes by what its device says, not by how its task came to rest', () => {
    for (const status of ['error', 'interrupted'] as const) {
      const w = old(test, { status });
      expect(sum(w).title).toBe('可以试了');
      expect(rows(w)[0]).toMatchObject({ look: 'done', aside: '已结束' });
    }
  });

  it.each<[string, Partial<Work['stand']>]>([
    ['what is on the board', { todo_ids: ['todo_r1'] }],
    ['the task', { task_ids: ['t_r1'] }],
  ])('is still to be seen to where its device names %s', (_, named) => {
    const w = old(
      { column: 'you', wait: 'stopped', ...named },
      { status: 'error', last_error: '连不上' },
    );
    expect(rows(w)[0]).toMatchObject({ look: 'bad', note: '连不上' });
    expect(sum(w).title).toBe('1 个出错');
  });

  it('has what waits for room on another device added to that', () => {
    const w = worksHere({
      seen: { d1: { list: { works: [{ ...logo, stand: test }] }, live: true } },
      boards: {
        d1: { todos: [] },
        d2: {
          todos: [
            todo('todo_new', {
              state: 'next',
              column: 'next',
              work: { id: logo.id, title: logo.title, device_id: 'd1' },
            }),
          ],
        },
      },
      tasks: [],
      online,
    })[0];
    expect(w.stand).toEqual({ column: 'now', waiting: 1, done: 2 });
  });
});

describe('what waits for room on the device of the boss', () => {
  // That device does not keep the work, so it has what is to be changed as the boss called it.
  it.each([
    member.places[0].id,
    member.places[0].name,
    `「${member.places[0].name}」`,
    member.places[0].project,
    member.places[0].name.toUpperCase(),
  ])('says which project it is to change: %s', (said) => {
    const w = worksHere({
      seen: { d1: { list: { works: [{ ...member, tasks: [] }] }, live: true } },
      boards: {
        d1: { todos: [] },
        d2: {
          todos: [
            todo('todo_new', {
              state: 'next',
              column: 'next',
              work: {
                id: member.id,
                title: member.title,
                device_id: 'd1',
                changes: [said],
              },
            }),
          ],
        },
      },
      tasks: [],
      online,
    })[0];
    expect(pieceNote(rows(w)[0])).toBe('web-app · 在排队');
    expect(placeRows(w, rows(w))[0].note).toBe('1 个任务在排队');
    expect(workCard(w, { online }).rows.map((r) => r.name)).toEqual([
      'web-app',
    ]);
  });
});

// The boss is on d2, the work on d1.
describe('a device that could not say how its works are', () => {
  const ref = { id: member.id, title: member.title, device_id: 'd1' };
  const two = [
    task('t_boss', { device: 'd2', role: 'boss', category_id: 'work' }),
    task('t_talk1', {
      device: 'd2',
      role: 'boss_chat',
      category_id: 'work',
      parent_task_id: 't_boss',
      work: { ...ref, talk: true },
    }),
    task('t_web1', {
      device: 'd1',
      status: 'waiting',
      parent_task_id: 't_talk1',
      work: { id: member.id, title: member.title },
    }),
  ];
  const boards: Boards = {
    d1: {
      todos: [
        todo('todo_web1', {
          task_id: 't_web1',
          column: 'you',
          wait: 'ask',
          work: { id: member.id, title: member.title },
        }),
      ],
    },
    d2: { todos: [] },
  };
  const talk = { task_id: 't_talk1', device_id: 'd2' };
  const was: Work = {
    ...member,
    talk,
    tasks: [member.tasks[0]],
    stand: { column: 'now', doing: 1 },
  };
  const lostIn = (seen: Parameters<typeof lostWorks>[0]['seen']) =>
    lostWorks({ seen, has: ['d1', 'd2'], self: '' });
  const page = (seen: Parameters<typeof lostWorks>[0]['seen']) => {
    const works = worksHere({ seen, boards, tasks: two, online });
    const aside = standsApart(works, lostIn(seen));
    const bosses = bossesOf({
      tasks: two,
      categories: {},
      order: ['d1', 'd2'],
      online,
      now: new Date(at),
    }).map((b) => apart(b, aside, online));
    return {
      works,
      bosses,
      board: things(boardsApart(boards, aside)),
      mark: pageMarks({
        tasks: two,
        bosses: bosses.map((b) => ({
          ...b,
          shown: { first: [], rest: [] },
        })),
        works,
        me: 'u',
        online,
        hidden: new Set(),
      }).bosses,
    };
  };

  it('says nothing over what the board has by now', () => {
    const { works, mark } = page(
      missedWorks(tookWorks({}, 'd1', { works: [was] }), 'd1'),
    );
    expect(works[0].away).toBe(false);
    expect(rows(works[0]).map((r) => r.look)).toEqual(['asks']);
    expect(sum(works[0]).title).toBe('1 个等你');
    expect(mark).toBe('you');
    const list = asWorks(things(boards), works);
    expect(waitingIn(list)).toBe(1);
  });

  it('adds a task that began since', () => {
    const before = { ...was, tasks: [] };
    const { works } = page(
      missedWorks(tookWorks({}, 'd1', { works: [before] }), 'd1'),
    );
    expect(works[0].pieces.map((p) => p.task_id)).toEqual(['t_web1']);
    expect(markOfWork(works[0])).toBe('you');
  });

  it('has its tasks below the boss where nothing was known of them', () => {
    const got = page(missedWorks({}, 'd1'));
    expect(got.works).toEqual([]);
    expect(got.bosses[0].work.map((t) => t.id)).toEqual(['t_web1']);
    expect(got.bosses[0].talks.map((t) => t.id)).toEqual(['t_talk1']);
    expect(got.bosses[0].waiting).toBe(1);
    expect(got.board.map((t) => t.id)).toEqual(['todo_web1']);
    expect(got.mark).toBe('you');
  });

  it('is waited for before that, and not once it answered', () => {
    expect(page({}).bosses[0].work).toEqual([]);
    const empty = tookWorks({}, 'd1', { works: [] });
    expect(page(empty).bosses[0].work).toEqual([]);
    const t = two[1];
    expect(lostWorks({ seen: {}, has: undefined, self: '' })({ ...t })).toBe(
      false,
    );
    // Its device is away and nothing is kept of it.
    expect(lostWorks({ seen: {}, has: ['d2'], self: '' })(t)).toBe(true);
    // What it keeps of them cannot be read.
    const broken = tookWorks({}, 'd1', { works: [], broken: '读不出来' });
    expect(lostIn(broken)(t)).toBe(true);
    // The id of this device and '' are the same.
    expect(
      lostWorks({
        seen: missedWorks({}, ''),
        has: ['', 'd2'],
        self: 'd1',
      })(t),
    ).toBe(true);
  });

  it('is said to be asked again, only to who has works there', () => {
    const p = { works: [], devices: [], deviceName: () => '书房 Mac' };
    expect(worksNotes({ ...p, seen: missedWorks({}, 'd1') })).toEqual([]);
    const seen = missedWorks(tookWorks({}, 'd1', { works: [was] }), 'd1');
    expect(worksNotes({ ...p, seen })).toEqual([
      '没读到「书房 Mac」上的工作现在怎样，正在重试',
    ]);
  });

  it('keeps what was stored, and drops that it was missed once it is away', () => {
    const kept = { d1: { list: { works: [was] }, live: false } };
    const got = restoredWorks(missedWorks({}, 'd1'), kept);
    expect(got.d1).toMatchObject({ missed: true, list: kept.d1.list });
    expect(wentAway(got, () => false).d1).toEqual(kept.d1);
    expect(tookWorks(got, 'd1', list).d1.missed).toBeUndefined();
  });

  it('is asked again by itself, after longer each time', () => {
    vi.useFakeTimers();
    try {
      const retry = new Retry();
      let n = 0;
      const ask = () => {
        n++;
        retry.failed('d1', ask);
      };
      retry.failed('d1', ask);
      vi.advanceTimersByTime(1_000);
      retry.failed('d1', ask);
      vi.advanceTimersByTime(3_999);
      expect(n).toBe(0);
      vi.advanceTimersByTime(1);
      expect(n).toBe(1);
      vi.advanceTimersByTime(9_999);
      expect(n).toBe(1);
      vi.advanceTimersByTime(1);
      expect(n).toBe(2);
      // No longer than a minute.
      vi.advanceTimersByTime(20_000 + 40_000 + 60_000 + 60_000);
      expect(n).toBe(6);
      retry.came('d1');
      vi.advanceTimersByTime(600_000);
      expect(n).toBe(6);
    } finally {
      vi.useRealTimers();
    }
  });
});

describe('the conversation of a work', () => {
  const talks = (talk: Partial<DeviceTask>, parts: Is[] = []) =>
    made(parts, {}, undefined, { talk });

  it('calls the user when it asks or failed', () => {
    const asks = talks({ status: 'waiting' }, [{ column: 'now' }]);
    expect(markOfWork(asks)).toBe('you');
    expect(shortOf(asks, rows(asks))).toBe('对话里有一步要你批准');
    expect(sum(asks)).toMatchObject({
      title: '对话里有一步要你批准',
      sub: '1 个任务照常在做',
    });
    // The page beside it has nothing more for the user.
    expect(callsIn(asks)).toBe(false);
    const bad = talks({ status: 'error' });
    expect(sum(bad).title).toBe('对话出错停下了');
    expect(sum(bad).sub).toBeUndefined();
    expect(markOfWork(talks({ status: 'error', archived: true }))).toBe(
      undefined,
    );
    expect(markOfWork(talks({ status: 'running' }))).toBeUndefined();
  });

  it('has its card among what waits for the user', () => {
    const w = talks({ status: 'waiting' }, [{ column: 'now' }]);
    const [card] = asWorks(
      [
        {
          ...todo('b0', { work: { id: member.id, title: member.title } }),
          device: '',
          key: 'b0',
        },
      ],
      [w],
    );
    expect(card).toMatchObject({ column: 'you', wait: 'ask' });
    expect(workCard(w, { online })).toMatchObject({
      text: '对话里有一步要你批准',
      acts: [{ act: 'open', label: '去看看' }],
    });
  });

  it('leaves what all of it can be tried for, and how it ended', () => {
    const test = talks({ status: 'error' }, [{ column: 'you', wait: 'test' }]);
    expect(sum(test)).toMatchObject({
      title: '可以试了',
      sub: '对话出错停下了',
      acts: ['fine', 'back'],
    });
    const over = made([{ column: 'done' }], { ended_at: at }, undefined, {
      talk: { status: 'error' },
    });
    expect(sum(over)).toMatchObject({ title: '已结束', acts: ['archive'] });
    expect(sum(over).sub).toContain('对话出错停下了');
  });

  it('calls also while the device of the work is away, not when its own is', () => {
    const on = (away: string) =>
      worksHere({
        seen: {
          d1: {
            list: {
              works: [
                { ...member, talk: { task_id: 't_talk1', device_id: 'd2' } },
              ],
            },
            live: false,
          },
        },
        boards: {},
        tasks: [task('t_talk1', { device: 'd2', status: 'waiting' })],
        online: (d) => d !== away,
      })[0];
    expect(markOfWork(on('d1'))).toBe('you');
    expect(shortOf(on('d1'), [])).toBe('对话里有一步要你批准');
    expect(on('d2').calls).toBeUndefined();
    // Looked at by device it is also on that of its conversation.
    expect(worksOn([on('d1')], 'd2')).toHaveLength(1);
    expect(worksOn([on('d1')], 'd3')).toEqual([]);
  });

  it('is said to be on a device that is away, not to be gone', () => {
    const p = {
      deviceName: () => '客厅电脑',
      online: (d: string) => d !== 'd2',
    };
    const w = {
      ...made([{ column: 'you', wait: 'test' }]),
      talkTask: undefined,
      talk: { task_id: 't_talk1', device_id: 'd2' },
    };
    expect(talkAway(w, p)).toBe('和总管的对话在「客厅电脑」上，它现在离线');
    expect(talkAway(w, { ...p, online })).toBe('没有找到和总管的对话');
    expect(talkAway(made([]), p)).toBe('');
    // What is still wrong would be said there.
    expect(sum(w).acts).toEqual(['fine']);
    expect(workCard(w, { online }).acts.map((a) => a.act)).toEqual(['fine']);
  });
});

describe('what does not get on', () => {
  const blocked = { more: { card: { blocked: '缺测试账号' } } };
  const failed = {
    column: 'next' as const,
    more: {
      queue: { stuck: '「客厅电脑」上没有这个项目' },
    } as unknown as Partial<Todo>,
  };

  it('is said of the work, its tasks and its folders', () => {
    const w = made([
      { column: 'now', ...blocked },
      { column: 'now' },
      { column: 'now' },
      { column: 'now' },
      failed,
    ]);
    expect(shortOf(w, rows(w))).toBe('4 个任务在做，1 个卡住了，1 个没能开始');
    expect(sum(w).sub).toBe('其中 1 个卡住了，1 个没能开始');
    const { shown } = foldPieces(rows(w));
    expect(shown.map((r) => r.note).filter(Boolean)).toEqual([
      '卡住了：缺测试账号',
      '「客厅电脑」上没有这个项目',
    ]);
    expect(
      placeRows(w, rows(w))
        .map((r) => r.note)
        .filter((n) => n.startsWith('有任务')),
    ).toEqual(['有任务卡住了', '有任务没能开始']);
    // It is in the list also where that is long.
    const long = made([
      { column: 'now', ...blocked },
      ...Array.from({ length: 5 }, () => ({ column: 'now' as const })),
    ]);
    expect(
      sidePieces(long, { all: false, online }).rows.map((r) => r.key),
    ).toContain('a0');
  });

  it('is on the card before what goes on, with why', () => {
    const w = made([
      { column: 'now' },
      { column: 'now' },
      { column: 'now' },
      { column: 'now', ...blocked },
      failed,
    ]);
    const { rows: shown, more } = workCard(w, { online });
    expect(shown.map((r) => [r.name, r.note]).slice(0, 2)).toEqual([
      ['项目p4', '卡住了：缺测试账号'],
      ['项目p5', '没能开始：「客厅电脑」上没有这个项目'],
    ]);
    expect(more?.rest).toBe('在做');
  });

  it('is named behind the line with why, or how many', () => {
    const asks = Array.from({ length: 3 }, () => ({
      column: 'you' as const,
      wait: 'ask' as const,
    }));
    const one = workCard(made([...asks, { column: 'now', ...blocked }]), {
      online,
    });
    expect(one.more?.rest).toBe('项目p4 卡住了：缺测试账号，1 个在做');
    const two = workCard(
      made([...asks, { column: 'now', ...blocked }, failed]),
      { online },
    );
    expect(two.more?.rest).toContain('2 个有卡住或没能开始的');
  });

  it('hides none of two in the same project', () => {
    const w = made([
      { column: 'you', wait: 'stopped', error: '连不上', place: 'p1' },
      { column: 'you', wait: 'ask', place: 'p1' },
      { column: 'now', place: 'p1', ...blocked },
    ]);
    expect(workCard(w, { online }).text).toBe(
      '有 2 件要你看一下，别的不受影响',
    );
    expect(workCard(w, { online }).rows).toMatchObject([
      {
        note: '3 件要看一下：连不上；有一步要你批准；卡住了：缺测试账号',
        bad: true,
      },
    ]);
  });
});

describe('a way out of what holds a work up', () => {
  it('leads to the board, where something can be dropped or put off', () => {
    const w = made([
      { column: 'you', wait: 'stopped', error: '连不上' },
      { column: 'now' },
    ]);
    expect(rows(w).map((r) => [r.opens, r.settles])).toEqual([
      ['task', 'board'],
      ['task', undefined],
    ]);
    expect(workCard(w, { online }).acts.at(-1)).toMatchObject({
      act: 'thing',
      piece: { todo_id: 'b0' },
    });
  });

  it.each<[string, Is, string]>([
    [
      'whether something else takes its place',
      {
        column: 'now',
        more: {
          shows: 'you',
          replace_ask: { id: 'todo_x', title: '新做法' },
        },
      },
      '「新做法」接着做了，这件可以结束吗？',
    ],
    [
      'that while it stands still',
      {
        column: 'you',
        wait: 'stopped',
        error: 'x',
        more: { replace_ask: { id: 'todo_x', title: '新做法' } },
      },
      '「新做法」接着做了，这件可以结束吗？',
    ],
    [
      'whether it is time',
      { column: 'you', wait: 'remind', more: { state: 'later' } },
      '到了你说的日子',
    ],
  ])('asks %s in its own words, on the board', (_, part, note) => {
    const w = made([part]);
    expect(rows(w)).toMatchObject([{ look: 'asks', note, opens: 'thing' }]);
    expect(workCard(w, { online }).acts).toMatchObject([
      { act: 'thing', label: '去处理' },
    ]);
  });
});

it('asks whether something takes its place also while all of it can be tried', () => {
  const w = made([
    {
      column: 'you',
      wait: 'test',
      more: { ready: '打开首页', replace_ask: { id: 'x', title: '新做法' } },
    },
  ]);
  expect(rows(w)).toMatchObject([
    {
      look: 'asks',
      note: '「新做法」接着做了，这件可以结束吗？',
      opens: 'thing',
      settles: 'board',
    },
  ]);
  expect(sum(w).title).toBe('可以试了');
});

describe('what a later version may say', () => {
  it('has a word for a way to have a project that is not known here', () => {
    const odd = { how: 'fork' as unknown as WorkPlace['how'] };
    expect(howOf(odd)).toEqual({
      name: '更新 Rift 才看得懂的用法',
      tag: 'fork',
    });
    expect(howNote(odd)).toBe('');
    expect(howNote({ how: 'copy' })).toContain('一次只有一个在改');
    expect(howNote({ how: 'direct' })).toContain('马上生效');
  });

  it('leaves out no folder whose fate is not known here', () => {
    const { work, fates } = example<ArchiveWorkResponse>('archive-preview');
    const odd = [
      ...fates,
      { place_id: 'px', name: '别处的', kind: 'moves' as never },
    ];
    const { shown } = foldFates(odd.map((f) => fateRow(f, () => undefined)));
    expect(shown.find((r) => r.name === '别处的')).toMatchObject({
      kind: 'stays',
      note: '要更新 Rift 才看得懂会怎么处理',
    });
    expect(archiveText(work, odd)).toMatchObject({
      body: '有 1 个文件夹，这个版本的 Rift 看不懂会怎么处理。建议更新后再归档。',
      confirm: '仍然归档',
    });
  });
});
