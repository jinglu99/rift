import AsyncStorage from '@react-native-async-storage/async-storage';
import type {
  ArchiveWorkResponse,
  Category,
  Task,
  Todo,
  Work,
  WorkList,
} from '@shared/types';
import type { Route } from '@shared/routes';
import { act, fireEvent, screen, within } from 'expo-router/testing-library';
import { StyleSheet } from 'react-native';

import listed from '../../../shared/examples/works/list.json';
import preview from '../../../shared/examples/works/archive-preview.json';
import { RiftError } from '@/rift/client';
import { dev, task } from '@/test-utils/fixtures';
import { openApp, wait } from '@/test-utils/open-app';
import { phone, resize } from '@/test-utils/pages';

beforeEach(() => void jest.useFakeTimers());
afterEach(() => void jest.useRealTimers());

const [member, logo] = (listed as WorkList).works;
const fates = (preview as ArchiveWorkResponse).fates;
const AT = '/v1/devices/nA/v1';
const ref = (w: Work, over = {}) => ({
  work: { id: w.id, title: w.title, ...over },
});
const keeps = (id: string, name: string, on = true) => {
  const d = dev(id, name, on);
  return { ...d, info: { ...d.info, keeps_works: true } };
};
const category = (over: Partial<Category> = {}) =>
  ({
    id: 'work',
    name: '网店',
    projects: [],
    ways: { name: '小北' },
    ...over,
  }) as unknown as Category;
const todo = (id: string, over: Partial<Todo>): Todo => ({
  id,
  title: id,
  state: 'doing',
  created_at: '2027-01-01T07:00:00Z',
  updated_at: '2027-01-01T07:00:00Z',
  version: 1,
  column: 'now',
  category_id: 'work',
  ...over,
});
const boss = task('t_boss', 'idle', {
  title: '小北',
  role: 'boss',
  category_id: 'work',
});
const talk = (id: string, w: Work) =>
  task(id, 'idle', {
    title: w.title,
    role: 'boss_chat',
    chat: true,
    category_id: 'work',
    ...ref(w, { talk: true }),
  });
const given = (id: string, status: Task['status'], w: Work, over = {}) =>
  task(id, status, { parent_task_id: w.talk.task_id, ...ref(w), ...over });
const tasks = [
  boss,
  talk('t_talk1', member),
  talk('t_talk2', logo),
  given('t_web1', 'running', member, { title: '会员页加上年付价格' }),
  given('t_shop1', 'running', member),
  given('t_web2', 'idle', member),
  given('t_look1', 'idle', member),
  given('t_r1', 'idle', logo),
  given('t_r2', 'idle', logo),
];
const todos = [
  todo('todo_web1', { ...ref(member), task_id: 't_web1' }),
  todo('todo_shop1', { ...ref(member), task_id: 't_shop1' }),
  todo('todo_web2', {
    ...ref(member),
    task_id: 't_web2',
    title: '账单页显示年付',
    shows: 'next',
    waits_for: {
      work_id: member.id,
      place: 'web-app',
      task_id: 't_web1',
      title: '会员页加上年付价格',
    },
  }),
  todo('todo_look1', { ...ref(member), task_id: 't_look1', shows: 'finished' }),
  todo('todo_mail1', { ...ref(member), state: 'next', column: 'next' }),
  todo('todo_r1', { ...ref(logo), task_id: 't_r1', shows: 'finished' }),
  todo('todo_r2', {
    ...ref(logo),
    task_id: 't_r2',
    column: 'you',
    wait: 'test',
    ready: '打开首页和最近一封通知邮件',
  }),
];

type Begin = {
  works?: WorkList;
  devices?: ReturnType<typeof keeps>[];
  url?: string;
  list?: Category[];
  more?: Task[];
  prep?: (f: Parameters<NonNullable<Opts['prep']>>[0]) => void;
};
type Opts = NonNullable<Parameters<typeof openApp>[0]>;
async function begin(p: Begin = {}) {
  await AsyncStorage.setItem('rift.tasklist.page', JSON.stringify('bosses'));
  const f = await openApp({
    size: phone,
    devices: p.devices ?? [keeps('nA', '书房 Mac')],
    url: p.url,
    prep: (f) => {
      f.reply('GET', `${AT}/categories`, p.list ?? [category()]);
      f.reply('GET', `${AT}/works`, p.works ?? { works: [member, logo] });
      f.reply('GET', `${AT}/todos?q=&ended=1`, { todos });
      p.prep?.(f);
    },
  });
  await act(async () => {
    for (const t of [...tasks, ...(p.more ?? [])])
      f.emit('nA', { kind: 'task', task: t });
    f.emit('nA', {
      kind: 'synced',
      task_ids: [...tasks, ...(p.more ?? [])].map((t) => t.id),
    });
  });
  await wait();
  return f;
}
const asked = (f: Awaited<ReturnType<typeof begin>>, method: string) =>
  (f.client.run.mock.calls as [Route][])
    .map(([r]) => r)
    .filter((r) => r.method === method)
    .map((r) => [r.path.replace(AT, ''), r.body]);

describe('works on the phone', () => {
  it('stand below the bosses, with what is done in them nowhere else', async () => {
    await begin();
    const part = within(screen.getByLabelText('工作'));
    expect(
      part.getByRole('button', {
        name: /^会员能买年付，2 个项目 · 2 个任务在做/,
      }),
    ).toBeTruthy();
    expect(
      part.getByRole('button', { name: /^首页换新标志，有等你的，.*可以试了/ }),
    ).toBeTruthy();
    expect(
      screen.getByRole('button', { name: /^小北，网店，没有在做的事/ }),
    ).toBeTruthy();
    expect(screen.queryByText('会员页加上年付价格')).toBeNull();
    // On the board one counts once.
    expect(
      screen.getByRole('button', { name: /^任务板，1 件等你，1 件在做/ }),
    ).toBeTruthy();
  });

  it('ask nothing of a device that keeps none, and then show nothing', async () => {
    const f = await begin({ devices: [dev('nA', '书房 Mac', true) as never] });
    expect(asked(f, 'GET').map(([p]) => p)).not.toContain('/works');
    expect(screen.queryByLabelText('工作')).toBeNull();
  });

  it('say why they cannot be read', async () => {
    await begin({ works: { works: [], broken: '工作的登记读不出来' } });
    expect(screen.getByText('工作的登记读不出来')).toBeTruthy();
  });

  it('show their tasks, projects and what was settled in one sheet', async () => {
    await begin();
    await fireEvent.press(
      screen.getByRole('button', { name: /^会员能买年付/ }),
    );
    await wait();
    expect(screen).toHavePathname('/task/nA/t_talk1');
    expect(screen.getByText(/^小北在管 · 2 个任务在做/)).toBeTruthy();
    expect(
      screen.getByPlaceholderText('只聊这个工作：要改什么、先做哪个'),
    ).toBeTruthy();
    await fireEvent.press(screen.getByRole('button', { name: '工作区' }));
    expect(screen.getByRole('header', { name: '2 个任务在做' })).toBeTruthy();
    expect(screen.getByText('先合 shop-api，再合 web-app')).toBeTruthy();
    // Two projects show, the one that is left by its name.
    expect(screen.getByRole('button', { name: '设计文档，只看' })).toBeTruthy();
    await fireEvent.press(
      screen.getByRole('button', { name: 'web-app，1 个任务在改，1 个在等' }),
    );
    expect(screen.getByText(member.places[0].dir)).toBeTruthy();
    await fireEvent.press(screen.getByText('一次付清，不做分期'));
    expect(screen.getByText(/你说“一次付清就行，不要分期”/)).toBeTruthy();
  });

  it('are ended as a whole by one tap', async () => {
    const f = await begin({ url: '/task/nA/t_talk2' });
    f.reply('POST', `${AT}/works/${logo.id}/end`, {
      ...logo,
      version: 13,
      ended_at: '2027-01-01T09:00:00Z',
      stand: { column: 'ended', done: 2 },
    });
    await fireEvent.press(
      screen.getByRole('button', { name: '工作区，可以试了' }),
    );
    await fireEvent.press(screen.getByRole('button', { name: '没问题' }));
    await wait();
    expect(asked(f, 'POST')).toContainEqual([
      `/works/${logo.id}/end`,
      { version: 12 },
    ]);
  });

  it('are put away only after what would stay was shown', async () => {
    const f = await begin({ url: '/task/nA/t_talk2' });
    f.reply('POST', `${AT}/works/${logo.id}/archive`, { work: logo, fates });
    await fireEvent.press(screen.getByRole('button', { name: '更多操作' }));
    await fireEvent.press(screen.getByRole('button', { name: /^归档/ }));
    await wait();
    expect(asked(f, 'POST')).toEqual([
      [`/works/${logo.id}/archive`, { version: 12 }],
    ]);
    expect(screen.getByText('有 3 处改动没合，留着不删')).toBeTruthy();
    // Its conversation is told of it later.
    const gone = { ...logo, archived_at: '2027-01-01T10:00:00Z' };
    f.reply('GET', `${AT}/works?archived=1`, { works: [member, gone] });
    f.reply('GET', `${AT}/works`, { works: [member] });
    f.reply('POST', `${AT}/works/${logo.id}/archive`, { work: gone, fates });
    await fireEvent.press(
      screen.getByRole('button', { name: '归档，留下没合的' }),
    );
    await wait();
    expect(screen.getByText('这个工作已归档，只能查看')).toBeTruthy();
    expect(asked(f, 'POST').at(-1)).toEqual([
      `/works/${logo.id}/archive`,
      { version: 12, confirm: true },
    ]);
  });

  it('are given another name as works, not as conversations', async () => {
    const f = await begin({ url: '/task/nA/t_talk1' });
    f.reply('PATCH', `${AT}/works/${member.id}`, {
      ...member,
      version: 8,
      title: '按年买会员',
    });
    await fireEvent.press(screen.getByRole('button', { name: '更多操作' }));
    await fireEvent.press(screen.getByRole('button', { name: '重命名' }));
    await fireEvent.changeText(screen.getByLabelText('工作名称'), '按年买会员');
    await fireEvent.press(screen.getByRole('button', { name: '保存' }));
    await wait();
    expect(asked(f, 'PATCH')).toEqual([
      [`/works/${member.id}`, { version: 7, title: '按年买会员' }],
    ]);
  });

  it('can only be looked at once their boss is given up', async () => {
    await begin({
      url: '/task/nA/t_talk2',
      list: [category({ off: true })],
    });
    await fireEvent.press(
      screen.getByRole('button', { name: '工作区，可以试了' }),
    );
    expect(screen.queryByRole('button', { name: '没问题' })).toBeNull();
    expect(screen.getByRole('button', { name: '归档' })).toBeTruthy();
  });

  it('are as they were while their device is away', async () => {
    const f = await begin({ url: '/task/nA/t_talk2' });
    await f.setDevices([keeps('nA', '书房 Mac', false)]);
    await fireEvent.press(screen.getByRole('button', { name: '工作区' }));
    expect(screen.getByText(/离线了，这是它离线前的样子/)).toBeTruthy();
    expect(screen.queryByRole('button', { name: '没问题' })).toBeNull();
  });
});

describe('a folder one task at a time changes', () => {
  const held = {
    work_id: member.id,
    place: 'web-app',
    waiting: 1,
    halfway: true,
  };

  it('is given to the others when the user says so', async () => {
    const f = await begin({
      url: '/task/nA/t_web1',
      more: [
        given('t_web1', 'interrupted', member, { holds: held, last_seq: 2 }),
      ],
    });
    f.reply('POST', `${AT}/tasks/t_web1/let-others`, tasks[3]);
    expect(screen.getByText(/后面有 1 个任务等它/)).toBeTruthy();
    await fireEvent.press(screen.getByRole('button', { name: '让别的先做' }));
    await wait();
    expect(asked(f, 'POST')).toContainEqual([
      '/tasks/t_web1/let-others',
      undefined,
    ]);
  });

  it('is what a message waits for', async () => {
    await begin({
      url: '/task/nA/t_web2',
      more: [
        given('t_web2', 'idle', member, {
          last_seq: 2,
          waits_for: {
            work_id: member.id,
            place: 'web-app',
            task_id: 't_web1',
            title: '会员页加上年付价格',
          },
        }),
      ],
    });
    expect(
      screen.getByText('在等「会员页加上年付价格」改完 web-app，它一停就发。'),
    ).toBeTruthy();
    expect(screen.queryByText(/后面有/)).toBeNull();
  });
});

const BT = '/v1/devices/nB/v1';
// The boss and the conversation are on nB, the work and its tasks on nA.
const split: Work = {
  ...logo,
  talk: { task_id: 't_talk2', device_id: 'nB' },
};
const inSplit = [given('t_r1', 'idle', logo), given('t_r2', 'waiting', logo)];
const splitTodos = [
  todos[5],
  todo('todo_r2', {
    ...ref(logo),
    task_id: 't_r2',
    title: '邮件换标志',
    column: 'you',
    wait: 'ask',
  }),
];
async function beginSplit(
  p: {
    prep?: Begin['prep'];
    there?: boolean;
    talk?: Partial<Task>;
  } = {},
) {
  const { there = true } = p;
  await AsyncStorage.setItem('rift.tasklist.page', JSON.stringify('bosses'));
  const f = await openApp({
    size: phone,
    devices: [keeps('nA', '书房 Mac'), keeps('nB', '客厅电脑', there)],
    prep: (f) => {
      for (const at of [AT, BT])
        f.reply('GET', `${at}/categories`, [category()]);
      f.reply('GET', `${AT}/works`, { works: [split] });
      f.reply('GET', `${BT}/works`, { works: [] });
      f.reply('GET', `${AT}/todos?q=&ended=1`, { todos: splitTodos });
      f.reply('GET', `${BT}/todos?q=&ended=1`, { todos: [] });
      p.prep?.(f);
    },
  });
  await act(async () => {
    for (const t of inSplit) f.emit('nA', { kind: 'task', task: t });
    f.emit('nA', { kind: 'synced', task_ids: inSplit.map((t) => t.id) });
    if (!there) return;
    const own = [
      boss,
      {
        ...talk('t_talk2', logo),
        ...ref(logo, { talk: true, device_id: 'nA' }),
        ...p.talk,
      },
    ];
    for (const t of own) f.emit('nB', { kind: 'task', task: t });
    f.emit('nB', { kind: 'synced', task_ids: own.map((t) => t.id) });
  });
  await wait();
  return f;
}
// The page that is not on screen says by its name that something waits there.
const marked = async () => {
  await fireEvent.press(screen.getByRole('tab', { name: '任务' }));
  await fireEvent.press(screen.getByRole('tab', { name: '总管，有等你的' }));
  await wait();
};
const reads = (f: Awaited<ReturnType<typeof beginSplit>>, at: string) =>
  f.sent(`GET ${at}/works`).length;
const fails = new RiftError(502, '连不上这台设备');

describe('a work on another device than its boss', () => {
  it('is read again by itself, and hides nobody who waits until then', async () => {
    const f = await beginSplit({
      prep: (f) => f.reply('GET', `${AT}/works`, fails),
    });
    // Nothing is known of it: its tasks are below the boss, and the page says that one waits.
    expect(screen.queryByLabelText('工作')).toBeNull();
    expect(
      screen.getByRole('button', { name: /^小北，网店，1 件等你/ }),
    ).toBeTruthy();
    await marked();
    const before = reads(f, AT);
    f.reply('GET', `${AT}/works`, { works: [split] });
    await wait(6_000);
    expect(reads(f, AT)).toBe(before + 1);
    expect(
      screen.getByRole('button', {
        name: /^首页换新标志，有等你的，.*1 个等你/,
      }),
    ).toBeTruthy();
    expect(
      screen.getByRole('button', { name: /^小北，网店，没有在做的事/ }),
    ).toBeTruthy();
    // Once it answered it is left alone.
    await wait(120_000);
    expect(reads(f, AT)).toBe(before + 1);
    // The next time it is asked again as soon as the first.
    f.reply('GET', `${AT}/works`, fails);
    await act(async () => f.emit('nA', { kind: 'works' }));
    await wait(6_000);
    expect(reads(f, AT)).toBe(before + 3);
  });

  it('goes by the board where what was read is old', async () => {
    const f = await beginSplit();
    f.reply('GET', `${AT}/works`, fails);
    f.reply('GET', `${AT}/todos?q=&ended=1`, {
      todos: [
        splitTodos[0],
        {
          ...splitTodos[1],
          wait: 'stopped',
          halt: { why: 'error' },
        },
      ],
    });
    await act(async () => {
      f.emit('nA', {
        kind: 'task',
        task: { ...inSplit[1], status: 'error', last_error: '冲突' },
      });
      f.emit('nA', { kind: 'works' });
      f.emit('nA', { kind: 'todos' });
    });
    await wait();
    expect(
      screen.getByRole('button', {
        name: /^首页换新标志，有等你的，.*1 个出错/,
      }),
    ).toBeTruthy();
    expect(screen.getByText(/没读到「书房 Mac」上的工作现在怎样/)).toBeTruthy();
  });

  it('calls the user for what its conversation asks', async () => {
    await beginSplit({
      talk: { status: 'waiting' },
      prep: (f) =>
        f.reply('GET', `${AT}/todos?q=&ended=1`, {
          todos: [
            splitTodos[0],
            { ...splitTodos[1], column: 'now', wait: undefined },
          ],
        }),
    });
    expect(
      screen.getByRole('button', {
        name: /^首页换新标志，有等你的，.*对话里有一步要你批准/,
      }),
    ).toBeTruthy();
    await marked();
  });

  it('can be looked at while its conversation is out of reach', async () => {
    await beginSplit({ there: false });
    await fireEvent.press(
      screen.getByRole('button', { name: /^首页换新标志/ }),
    );
    expect(
      screen.getByText('和总管的对话在「客厅电脑」上，它现在离线'),
    ).toBeTruthy();
    expect(screen.getByRole('header', { name: '1 个等你' })).toBeTruthy();
    // What the user says to it has nowhere to go.
    expect(screen.queryByRole('button', { name: '还有问题' })).toBeNull();
    await fireEvent.press(screen.getByRole('button', { name: '去任务板处理' }));
    await wait();
    expect(screen).toHavePathname('/thing/nA/todo_r2');
  });

  it('goes with its device, and is nobody else’s', async () => {
    const f = await beginSplit();
    f.client.accessibleDevices.mockResolvedValue([
      { device_id: 'nB', name: '客厅电脑' },
    ] as never);
    await f.setDevices([keeps('nB', '客厅电脑')]);
    await wait();
    expect(screen.queryByRole('button', { name: /^首页换新标志/ })).toBeNull();
  });
});

describe('a work that changed since it was read', () => {
  const stale = new RiftError(409, '工作刚刚被改过，请再看一下');

  it('is renamed by the second try, from the same dialog', async () => {
    const f = await begin();
    await fireEvent(
      screen.getByRole('button', { name: /^会员能买年付/ }),
      'longPress',
    );
    await fireEvent.press(screen.getByRole('button', { name: '重命名' }));
    f.reply('PATCH', `${AT}/works/${member.id}`, stale);
    const now = { ...member, version: 9 };
    f.reply('GET', `${AT}/works`, { works: [now, logo] });
    await fireEvent.changeText(screen.getByLabelText('工作名称'), '按年买会员');
    await fireEvent.press(screen.getByRole('button', { name: '保存' }));
    await wait();
    expect(screen.getByText(stale.message)).toBeTruthy();
    f.reply('PATCH', `${AT}/works/${member.id}`, { ...now, version: 10 });
    await fireEvent.press(screen.getByRole('button', { name: '保存' }));
    await wait();
    expect(asked(f, 'PATCH').map(([, b]) => b)).toEqual([
      { version: 7, title: '按年买会员' },
      { version: 9, title: '按年买会员' },
    ]);
  });

  it('says why it was not ended also when there is nothing to end any more', async () => {
    const f = await begin({ url: '/task/nA/t_talk2' });
    f.reply('POST', `${AT}/works/${logo.id}/end`, stale);
    f.reply('GET', `${AT}/todos?q=&ended=1`, {
      todos: [
        ...todos.slice(0, 6),
        todo('todo_r2', { ...ref(logo), task_id: 't_r2' }),
      ],
    });
    await fireEvent.press(
      screen.getByRole('button', { name: '工作区，可以试了' }),
    );
    await fireEvent.press(screen.getByRole('button', { name: '没问题' }));
    await act(async () => f.emit('nA', { kind: 'todos' }));
    await wait();
    expect(screen.queryByRole('button', { name: '没问题' })).toBeNull();
    expect(screen.getByText(stale.message)).toBeTruthy();
  });
});

it('puts away what is not on the board and holds its work up', async () => {
  const f = await begin({
    url: '/task/nA/t_talk2',
    more: [
      given('t_merge', 'error', logo, {
        title: '合进主线',
        last_error: '冲突',
      }),
    ],
  });
  f.reply('POST', `${AT}/tasks/t_merge/archive`, {});
  await fireEvent.press(
    screen.getByRole('button', { name: '工作区，1 个出错' }),
  );
  await fireEvent.press(screen.getByRole('button', { name: '不要它了' }));
  await wait();
  expect(asked(f, 'POST')).toContainEqual([
    '/tasks/t_merge/archive',
    { delete_chat_folder: true },
  ]);
});

it('has the works of another account nowhere', async () => {
  const f = await begin();
  f.reply('GET', `${AT}/works`, fails);
  await f.login('u2');
  await wait();
  expect(screen.queryByRole('button', { name: /^会员能买年付/ })).toBeNull();
});

it('leaves room for large text', async () => {
  const held = {
    work_id: logo.id,
    place: 'web-app',
    waiting: 1,
    halfway: true,
  };
  await begin({
    url: '/task/nA/t_talk2',
    more: [given('t_r1', 'waiting', logo, { holds: held })],
  });
  const flow = () =>
    StyleSheet.flatten(screen.getByTestId('held-acts').props.style)
      .flexDirection;
  expect(flow()).toBe('row');
  await resize(phone, 2);
  expect(flow()).toBe('column');
  await fireEvent.press(screen.getByRole('button', { name: /^工作区/ }));
  const name = screen.getByText('要做成');
  expect(StyleSheet.flatten(name.props.style).width).toBe(100);
});
