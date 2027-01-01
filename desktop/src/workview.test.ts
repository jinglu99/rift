import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { type Boards, columnsOf, things, waitingIn } from '../../shared/board';
import { apart, bossesOf, within } from '../../shared/bosses';
import {
  forgotWorks,
  packWorks,
  tookWork,
  tookWorks,
  unpackWorks,
  wentAway,
} from '../../shared/lastworks';
import { pageOf, turnTo } from '../../shared/sidepages';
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
  decidedOf,
  fateRow,
  foldFates,
  foldPieces,
  foldPlaces,
  heldText,
  type HereWork,
  inWorks,
  keepsOthers,
  keepsText,
  orderText,
  pieceNote,
  pieceRows,
  placeRows,
  shortOf,
  sidePieces,
  sideWorks,
  standsApart,
  stepsIn,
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
  worksHere({ seen: seenOf(w), boards, tasks: of }).find((x) => x.id === w.id)!;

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
    tasks: parts.map((p, i) =>
      task(`a${i}`, {
        status: p.error ? 'error' : p.column === 'now' ? 'running' : 'idle',
        last_error: p.error ?? '',
        active_at: `2027-01-01T0${i}:00:00Z`,
        ...p.task,
      }),
    ),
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
    expect(standsApart([])({ id: 'x', ...inMember })).toBe(true);
    expect(standsApart([])({ id: 'x' })).toBe(false);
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
    const [w] = worksHere({ seen: got, boards: {}, tasks: [] });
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
