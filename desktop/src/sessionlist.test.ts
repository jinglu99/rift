import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  givenKey,
  type ListInput,
  type ListView,
  needsYou,
  type Row,
  sessionList,
  type SessionList,
} from '../../shared/sessionlist';
import { placeKey, placesOf, sameProjects } from '../../shared/sameproject';
import type { DeviceTask } from '../../shared/state';
import type { Project, Task } from '../../shared/types';
import { aTask } from './testtask';

const now = new Date(2026, 11, 22, 17, 0);
// at is a local time: day of December, hour.
const at = (day: number, hour = 12) =>
  new Date(2026, 11, day, hour).toISOString();

type Over = Partial<Task> & { on?: string };
// t is a task named by its id; on is its device, this one unless given.
const t = (id: string, { on = '', ...over }: Over = {}): DeviceTask => ({
  ...aTask({ id, title: id, workdir: '/rift', ...over }),
  device: on,
  key: on ? `${on}/${id}` : id,
});
const chat = (id: string, over: Over = {}) =>
  t(id, { chat: true, workdir: `/chats/${id}`, ...over });
const project = (path: string, name: string, repo = ''): Project => ({
  path,
  name,
  default_name: false,
  init_script: '',
  ...(repo ? { repo } : {}),
  group: { mode: 'auto' },
});
const projects = {
  '': [project('/rift', 'rift', 'x/rift'), project('/dev', 'dev')],
  d1: [project('/srv/rift', 'rift-srv', 'x/rift')],
};

const names: Record<string, string> = { '': '本机', d1: 'Astra', d2: 'Air' };
function list(
  tasks: DeviceTask[],
  over: Partial<ListInput<DeviceTask>> & { view?: ListView } = {},
): SessionList<DeviceTask> {
  return sessionList({
    tasks,
    archived: false,
    view: { group: 'project', sort: 'activity' },
    me: 'u_me',
    online: (d) => d !== 'd2',
    same: sameProjects(placesOf(tasks, projects), ['', 'd1', 'd2'], 'me'),
    hidden: new Set(),
    order: ['', 'd1', 'd2'],
    deviceName: (d) => names[d],
    expanded: new Set(),
    limit: 5,
    recentHours: 2,
    now,
    ...over,
  });
}
const ids = (rows: Row<DeviceTask>[]) => rows.map((r) => r.task.key);
const shape = (l: SessionList<DeviceTask>) =>
  l.sections.map((s) => [s.name, ...ids(s.rows)]);
// marks is what a row says besides its title.
const marks = (l: SessionList<DeviceTask>) =>
  Object.fromEntries(
    [...l.sections.flatMap((s) => s.rows), ...l.waiting, ...l.pinned].map(
      (r) => [r.task.key, [r.project, r.device].filter((x) => x !== undefined)],
    ),
  );

describe('the two parts on top', () => {
  it('hold what waits for you and what you pinned; only what waits is missing from its group', () => {
    const tasks = [
      t('waits', { status: 'waiting', updated_at: at(20), pinned_at: at(1) }),
      chat('waits too', { status: 'waiting', updated_at: at(21), on: 'd1' }),
      t('pinned early', { pinned_at: at(10), updated_at: at(22) }),
      t('pinned late', { pinned_at: at(11), updated_at: at(2), on: 'd1' }),
      t('plain', { updated_at: at(3) }),
    ];
    const l = list(tasks);
    expect(ids(l.waiting)).toEqual(['d1/waits too', 'waits']);
    expect(ids(l.pinned)).toEqual(['d1/pinned late', 'pinned early']);
    const byName = list(tasks, { view: { group: 'none', sort: 'name' } });
    expect(ids(byName.waiting)).toEqual(ids(l.waiting));
    expect(ids(byName.pinned)).toEqual(ids(l.pinned));
    expect(shape(l)).toEqual([
      ['rift', 'pinned early', 'plain', 'd1/pinned late'],
    ]);
    expect(marks(l)['d1/waits too']).toEqual(['对话', 'd1']);
    expect(marks(l)['pinned early']).toEqual(['rift', '']);
  });

  it('leave out what waits for somebody else or on a device that is offline', () => {
    const l = list([
      t('hers', { status: 'waiting', created_by: 'u_amy' }),
      t('mine elsewhere', { status: 'waiting', created_by: 'u_me', on: 'd1' }),
      t('gone', { status: 'waiting', on: 'd2' }),
      t('her pin', { pinned_at: at(1), created_by: 'u_amy' }),
      t('pin on it', { pinned_at: at(1), on: 'd2' }),
    ]);
    expect(ids(l.waiting)).toEqual(['d1/mine elsewhere']);
    expect(ids(l.pinned)).toEqual(['d2/pin on it']);
    expect(l.pinned[0].offline).toBe(true);
    expect(l.sections.flatMap((s) => ids(s.rows)).sort()).toEqual([
      'd2/gone',
      'd2/pin on it',
      'her pin',
      'hers',
    ]);
  });

  it('show what is in a hidden project; the rest of it stays hidden', () => {
    const l = list(
      [
        t('waits', { status: 'waiting' }),
        t('pinned', { pinned_at: at(1) }),
        t('hidden'),
        t('there', { on: 'd1', workdir: '/srv/rift' }),
      ],
      { hidden: new Set([placeKey('', '/rift')]) },
    );
    expect(ids(l.waiting)).toEqual(['waits']);
    expect(ids(l.pinned)).toEqual(['pinned']);
    expect(shape(l)).toEqual([['rift', 'd1/there']]);
    expect(l.sections[0].places?.map((p) => p.device)).toEqual(['d1']);
    // Hiding is about projects: a chat’s folder that is one does not hide the chat.
    const c = list([chat('c')], {
      hidden: new Set([placeKey('', '/chats/c')]),
    });
    expect(shape(c)).toEqual([['对话', 'c']]);
  });

  it('leave a project or device its head when all of its tasks wait for you', () => {
    const tasks = [
      t('waits', { workdir: '/dev', status: 'waiting', updated_at: at(21) }),
      chat('c', { status: 'waiting', updated_at: at(20) }),
      t('old', { workdir: '/srv/rift', on: 'd1', updated_at: at(3) }),
      t('too', { workdir: '/notes', status: 'waiting', updated_at: at(2) }),
    ];
    const l = list(tasks);
    // Each where its latest task puts it; the chats have nothing to do in their head.
    expect(shape(l)).toEqual([['dev'], ['rift', 'd1/old'], ['notes']]);
    expect(l.sections[0]).toMatchObject({ devices: [''], more: 0, total: 0 });
    expect(l.sections[0].places?.map((p) => p.path)).toEqual(['/dev']);
    expect(
      shape(list(tasks, { hidden: new Set([placeKey('', '/dev')]) })),
    ).toEqual([['rift', 'd1/old'], ['notes']]);
    const view = (group: ListView['group']) =>
      shape(list(tasks, { view: { group, sort: 'activity' } }));
    expect(view('device')).toEqual([['本机'], ['Astra', 'd1/old']]);
    expect(view('none')).toEqual([['更早', 'd1/old']]);
  });

  it('do not count for the head or the place of a group that shows others', () => {
    const l = list([
      t('waits', {
        workdir: '/srv/rift',
        on: 'd1',
        status: 'waiting',
        updated_at: at(21),
      }),
      t('old', { updated_at: at(3) }),
      t('newer', { workdir: '/dev', updated_at: at(10) }),
    ]);
    expect(l.sections.map((s) => [s.name, s.devices])).toEqual([
      ['dev', ['']],
      ['rift', ['']],
    ]);
  });

  it('are left out of the archive', () => {
    const l = list(
      [
        t('was pinned', { pinned_at: at(1), archived: true }),
        t('stuck', { status: 'waiting', archived: true, updated_at: at(1) }),
        t('current'),
        chat('old chat', { archived: true }),
      ],
      { archived: true },
    );
    expect(l.waiting).toEqual([]);
    expect(l.pinned).toEqual([]);
    expect(shape(l)).toEqual([
      ['对话', 'old chat'],
      ['rift', 'was pinned', 'stuck'],
    ]);
  });
});

// One of everything, to put in every order. By name, Chinese comes first and by pinyin, as the system sorts it.
const all = [
  chat('聊天', { created_at: at(1), updated_at: at(22, 9) }),
  chat('book', { created_at: at(9), updated_at: at(19), on: 'd1' }),
  t('banana', { created_at: at(2), updated_at: at(22, 10) }),
  t('安装', {
    created_at: at(8),
    updated_at: at(21),
    on: 'd1',
    workdir: '/srv/rift',
  }),
  t('Apple', { created_at: at(5), updated_at: at(18) }),
  t('测试', { created_at: at(7), updated_at: at(22, 16), workdir: '/dev' }),
  t('zero', {
    created_at: at(6),
    updated_at: at(20),
    workdir: '/home/x',
    on: 'd1',
  }),
];

describe('groups and orders', () => {
  it.each<[ListView, string[][]]>([
    [
      { group: 'project', sort: 'activity' },
      [
        ['对话', '聊天', 'd1/book'],
        ['dev', '测试'],
        ['rift', 'banana', 'd1/安装', 'Apple'],
        ['x', 'd1/zero'],
      ],
    ],
    [
      { group: 'project', sort: 'created' },
      [
        ['对话', 'd1/book', '聊天'],
        ['rift', 'd1/安装', 'Apple', 'banana'],
        ['dev', '测试'],
        ['x', 'd1/zero'],
      ],
    ],
    [
      { group: 'project', sort: 'name' },
      [
        ['对话', '聊天', 'd1/book'],
        ['dev', '测试'],
        ['rift', 'd1/安装', 'Apple', 'banana'],
        ['x', 'd1/zero'],
      ],
    ],
    [
      { group: 'device', sort: 'activity' },
      [
        ['本机', '测试', 'banana', '聊天', 'Apple'],
        ['Astra', 'd1/安装', 'd1/zero', 'd1/book'],
      ],
    ],
    [
      { group: 'device', sort: 'created' },
      [
        ['本机', '测试', 'Apple', 'banana', '聊天'],
        ['Astra', 'd1/book', 'd1/安装', 'd1/zero'],
      ],
    ],
    [
      { group: 'device', sort: 'name' },
      [
        ['本机', '测试', '聊天', 'Apple', 'banana'],
        ['Astra', 'd1/安装', 'd1/book', 'd1/zero'],
      ],
    ],
    [
      { group: 'none', sort: 'activity' },
      [
        ['今天', '测试', 'banana', '聊天'],
        ['昨天', 'd1/安装'],
        ['更早', 'd1/zero', 'd1/book', 'Apple'],
      ],
    ],
    [
      { group: 'none', sort: 'created' },
      [
        [
          '更早',
          'd1/book',
          'd1/安装',
          '测试',
          'd1/zero',
          'Apple',
          'banana',
          '聊天',
        ],
      ],
    ],
    [
      { group: 'none', sort: 'name' },
      [
        [
          '',
          'd1/安装',
          '测试',
          '聊天',
          'Apple',
          'banana',
          'd1/book',
          'd1/zero',
        ],
      ],
    ],
  ])('%o', (view, want) => {
    expect(shape(list(all, { view }))).toEqual(want);
    expect(shape(list([...all].reverse(), { view }))).toEqual(want);
  });

  it('puts 2 before 10 in names', () => {
    const l = list([t('第10轮'), t('第2轮')], {
      view: { group: 'none', sort: 'name' },
    });
    expect(shape(l)).toEqual([['', '第2轮', '第10轮']]);
  });

  it('shows the time it goes by', () => {
    const task = t('a', { created_at: at(1), updated_at: at(2) });
    const time = (sort: ListView['sort']) =>
      list([task], { view: { group: 'project', sort } }).sections[0].rows[0]
        .time;
    expect(time('activity')).toBe(at(2));
    expect(time('created')).toBe(at(1));
    expect(time('name')).toBe(at(2));
  });

  it('counts the last minutes of a day by the clock on the wall', () => {
    const l = list(
      [
        t('just after midnight', {
          updated_at: new Date(2026, 11, 22, 0, 1).toISOString(),
        }),
        t('just before', {
          updated_at: new Date(2026, 11, 21, 23, 59).toISOString(),
        }),
        t('a clock ahead', { updated_at: at(23) }),
      ],
      { view: { group: 'none', sort: 'activity' } },
    );
    expect(shape(l)).toEqual([
      ['今天', 'a clock ahead', 'just after midnight'],
      ['昨天', 'just before'],
    ]);
  });
});

describe('what a row says about where it is', () => {
  const mixed = [
    chat('c'),
    t('here'),
    t('there', { on: 'd1', workdir: '/srv/rift' }),
    t('dev one', { workdir: '/dev' }),
  ];

  it('by project: the device, unless the whole group is on one', () => {
    const l = list(mixed);
    expect(marks(l)).toEqual({
      c: [],
      here: [''],
      'd1/there': ['d1'],
      'dev one': [],
    });
    expect(l.sections.map((s) => [s.name, s.devices])).toEqual([
      ['对话', ['']],
      ['rift', ['', 'd1']],
      ['dev', ['']],
    ]);
  });

  it('by device: the project', () => {
    const l = list(mixed, { view: { group: 'device', sort: 'activity' } });
    expect(marks(l)).toEqual({
      c: ['对话'],
      here: ['rift'],
      'd1/there': ['rift'],
      'dev one': ['dev'],
    });
  });

  it('without groups: both', () => {
    const l = list(mixed, { view: { group: 'none', sort: 'activity' } });
    expect(marks(l)).toEqual({
      c: ['对话', ''],
      here: ['rift', ''],
      'd1/there': ['rift', 'd1'],
      'dev one': ['dev', ''],
    });
  });

  it('says no device when only one is shown, or there is only one', () => {
    const waits = t('waits', { status: 'waiting', on: 'd1' });
    const one = list([...mixed, waits], { device: 'd1' });
    expect(ids(one.waiting)).toEqual(['d1/waits']);
    expect(shape(one)).toEqual([['rift', 'd1/there']]);
    expect(marks(one)).toEqual({ 'd1/waits': ['rift'], 'd1/there': [] });
    expect(one.sections[0].devices).toEqual([]);
    expect(one.sections[0].places?.map((p) => p.device)).toEqual(['d1', 'd1']);
    const single = list([t('waits', { status: 'waiting' }), t('here')], {
      order: [''],
    });
    expect(marks(single)).toEqual({ waits: ['rift'], here: [] });
    expect(single.sections[0].devices).toEqual([]);
  });
});

describe('a long group', () => {
  const many = Array.from({ length: 9 }, (_, i) =>
    t(`t${i}`, { updated_at: at(20 - i) }),
  );

  it('shows five, and says how many more there are', () => {
    const [s] = list(many).sections;
    expect(ids(s.rows)).toEqual(['t0', 't1', 't2', 't3', 't4']);
    expect([s.more, s.total]).toEqual([4, 9]);
    const [three] = list(many, { limit: 3 }).sections;
    expect([three.rows.length, three.more]).toEqual([3, 6]);
  });

  it('always shows what runs and what is open', () => {
    const tasks = [
      ...many.slice(0, 6),
      { ...many[6], status: 'running' as const },
      many[7],
      { ...many[8], status: 'running' as const, device: 'd2', key: 'd2/t8' },
    ];
    const [s] = list(tasks, { open: 't7' }).sections;
    expect(ids(s.rows)).toEqual(['t0', 't1', 't2', 't3', 't4', 't6', 't7']);
    expect(s.more).toBe(2);
  });

  it('shows all once asked to, and never cuts the list without groups', () => {
    const [closed] = list(many).sections;
    const [s] = list(many, { expanded: new Set([closed.key]) }).sections;
    expect([s.rows.length, s.more, s.total]).toEqual([9, 0, 9]);
    const none = list(many, { view: { group: 'none', sort: 'activity' } });
    expect(none.sections.map((x) => [x.rows.length, x.more])).toEqual([[9, 0]]);
  });
});

describe('needsYou', () => {
  it('is about your own tasks on devices that can be reached', () => {
    const waits: Over = { status: 'waiting' };
    const on = (d: string) => d !== 'd2';
    const yes = (x: DeviceTask) => needsYou(x, 'u_me', on);
    expect(yes(t('a', waits))).toBe(true);
    expect(yes(t('a', { ...waits, created_by: 'u_me' }))).toBe(true);
    expect(yes(t('a', { ...waits, created_by: 'u_amy' }))).toBe(false);
    expect(yes(t('a', { ...waits, on: 'd2' }))).toBe(false);
    expect(yes(t('a', { status: 'running' }))).toBe(false);
  });
});

describe('byName', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.resetModules();
  });
  const sorted = async () => {
    vi.resetModules();
    const { byName } = await import('../../shared/sessionlist');
    return ['b10', '周', 'b2', '安'].sort(byName);
  };

  it('goes by pinyin and by number', async () => {
    expect(await sorted()).toEqual(['安', '周', 'b2', 'b10']);
  });

  it('goes by character where the platform cannot, as on some phones', async () => {
    vi.stubGlobal('Intl', {});
    expect(await sorted()).toEqual(['b10', 'b2', '周', '安']);
  });
});

describe('what bosses gave away in a project', () => {
  const lead = t('b', {
    role: 'boss',
    category_id: 'work',
    title: '小北',
    workdir: '/data',
  });
  const given = (id: string, day: number, over: Over = {}) =>
    t(id, { parent_task_id: 'b', updated_at: at(day), ...over });
  const many = Array.from({ length: 7 }, (_, i) => given(`g${i}`, 22 - i));
  const mine = [t('m1', { updated_at: at(3) }), t('m2', { updated_at: at(2) })];
  const rift = (l: SessionList<DeviceTask>) =>
    l.sections.find((s) => s.name === 'rift')!;

  it('is behind a line of its own, and takes no place from what the user began', () => {
    const s = rift(list([lead, ...many, ...mine]));
    expect(ids(s.rows)).toEqual(['m1', 'm2']);
    expect(s).toMatchObject({ total: 2, more: 0 });
    expect(s.given?.tasks).toHaveLength(7);
    expect(ids(s.given!.rows)).toEqual(['g0', 'g1', 'g2', 'g3', 'g4']);
    expect(s.given?.more).toBe(2);
    expect(s.given?.rows.every((r) => r.brief)).toBe(true);
  });

  it('shows all of it when asked for, and always the one on screen', () => {
    const all = rift(
      list([lead, ...many], { expanded: new Set([givenKey('repo:x/rift#')]) }),
    );
    expect(all.given).toMatchObject({ more: 0 });
    expect(all.given?.rows).toHaveLength(7);
    expect(
      ids(rift(list([lead, ...many], { open: 'g6' })).given!.rows),
    ).toContain('g6');
  });

  it('keeps a project that has nothing else, and one that waits in the number', () => {
    const s = rift(list([lead, given('a', 22, { status: 'waiting' })]));
    expect(s).toMatchObject({ rows: [], total: 0 });
    expect(s.given?.tasks).toHaveLength(1);
  });

  it('takes along what such a task gave away in turn', () => {
    const s = rift(
      list([lead, given('a', 22), t('h', { parent_task_id: 'a' })]),
    );
    expect(s.given?.tasks.map((x) => x.id)).toEqual(['a', 'h']);
  });

  it('is as any other task once the boss is gone, in the archive and by time alone', () => {
    const gone = rift(list([{ ...lead, archived: true }, ...many.slice(0, 2)]));
    expect(ids(gone.rows)).toEqual(['g0', 'g1']);
    expect(gone.given).toBe(undefined);
    const put = many.slice(0, 2).map((x) => ({ ...x, archived: true }));
    expect(
      ids(rift(list([lead, ...put], { archived: true })).rows),
    ).toHaveLength(2);
    const days = list([lead, ...many.slice(0, 2)], {
      view: { group: 'none', sort: 'activity' },
    });
    expect(days.sections.flatMap((s) => ids(s.rows))).toEqual(['g0', 'g1']);
  });

  it('is behind a line by device too, with its project named', () => {
    const [s] = list([lead, many[0], mine[0]], {
      view: { group: 'device', sort: 'activity' },
    }).sections;
    expect(ids(s.rows)).toEqual(['m1']);
    expect(s.given?.rows[0]).toMatchObject({ project: 'rift' });
  });

  it('tells the heading that there is something new in it', () => {
    const seen = { user: 'u_me', since: Date.parse(at(1)), at: {} };
    const s = rift(list([lead, many[0]], { seen }));
    expect(s).toMatchObject({ unseen: true, given: { unseen: true } });
  });
});
