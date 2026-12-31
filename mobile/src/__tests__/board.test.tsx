import type {
  BossHands,
  Category,
  QueueStop,
  Todo,
  TodoList,
  TodoTalk,
} from '@shared/types';
import { act, fireEvent, screen, within } from 'expo-router/testing-library';

import { local } from '@/rift/local';
import { RiftError } from '@/rift/client';
import { dev, task } from '@/test-utils/fixtures';
import { enter, openApp, wait } from '@/test-utils/open-app';
import { foldable, phone, tablet } from '@/test-utils/pages';

beforeEach(() => {
  jest.useFakeTimers();
  local.setItem('rift.board.view', 'list');
  local.setItem('rift.board.tab', '');
});
afterEach(() => void jest.useRealTimers());

type App = Awaited<ReturnType<typeof openApp>>;

const TODOS = '/v1/devices/nA/v1/todos';
const todo = (id: string, title: string, over: Partial<Todo> = {}): Todo => ({
  id,
  title,
  state: 'next',
  created_at: '2026-12-26T08:00:00Z',
  updated_at: '2026-12-26T08:00:00Z',
  version: 2,
  column: 'next',
  ...over,
});
const release = todo('r', '新版本要发给用户吗？', {
  column: 'you',
  wait: 'major',
  major: '发出去收不回来',
  category_id: 'work',
});
const login = todo('l', '登录不再掉线', {
  column: 'now',
  state: 'doing',
  task_id: 't1',
  card: { did: ['找到原因'], doing: '正在改', next: '跑一遍检查' },
});
const hint = todo('h', '注册页加提示', {
  column: 'you',
  wait: 'test',
  state: 'doing',
  ready: '打开注册页，填错一次',
});

// A riftd from before says 'now' of it.
const code = todo('c', '上传大图不再卡住', {
  column: 'now',
  shows: 'finished',
  state: 'doing',
  task_id: 't2',
  result: '提交 a1b2c3，没合并',
  card: { did: ['断了能接着传'], doing: '在改' },
});

const begin = async (
  todos: Todo[],
  p: Parameters<typeof openApp>[0] = {},
): Promise<App> => {
  const f = await openApp({
    devices: [dev('nA', 'mbp', true)],
    url: '/board',
    ...p,
    prep: (f) => {
      f.reply('GET', `${TODOS}?q=&ended=1`, { todos } satisfies TodoList);
      f.reply('GET', '/v1/devices/nA/v1/categories', [
        { id: 'work', name: '工作', ways: { name: '小北' } } as Category,
      ]);
      p.prep?.(f);
    },
  });
  await act(async () => {});
  return f;
};
const sent = (f: App, method: string) =>
  f.client.run.mock.calls
    .map(([r]) => r)
    .filter((r) => r.method === method)
    .map((r) => [r.path.replace(TODOS, ''), r.body]);
const press = (name: string | RegExp) =>
  fireEvent.press(screen.getByRole('button', { name }));

describe('the way to the board', () => {
  it.each([
    ['a phone', phone],
    ['an unfolded phone', foldable],
    ['a tablet', tablet],
  ])('says on %s how much waits', async (_, size) => {
    await begin([release, hint, login], { url: '/', size });
    await press('任务板，2 件等你，1 件在做');
    expect(screen).toHavePathname('/board');
  });

  it('does not take what is finished for what goes on', async () => {
    await begin([release, login, code], { url: '/' });
    expect(
      screen.getByRole('button', { name: '任务板，1 件等你，1 件在做' }),
    ).toBeTruthy();
  });

  it('says that something is to be checked when there is nothing else', async () => {
    await begin([code], { url: '/' });
    expect(
      screen.getByRole('button', { name: '任务板，1 件已完成，等检查' }),
    ).toBeTruthy();
  });

  it('is not there for devices without one', async () => {
    await openApp({ devices: [dev('nA', 'mbp', true)] });
    expect(screen.queryByRole('button', { name: /^任务板/ })).toBeNull();
  });
});

describe('a device that cannot be asked', () => {
  const box = (online: boolean) => dev('nB', 'box', online);
  const mbp = dev('nA', 'mbp', true);

  it('is named with the reason, and what is not seen is not said to be nothing', async () => {
    await begin([], {
      devices: [mbp, box(false), dev('nC', 'nas', true)],
      prep: (f) =>
        f.reply('GET', '/v1/devices/nC/v1/todos?q=&ended=1', () =>
          Promise.reject(new RiftError(502, '设备暂时连不上')),
        ),
    });
    expect(screen.getByText('看得到的设备上还没有事')).toBeTruthy();
    expect(screen.getByText('看不到「box」上的事：现在离线')).toBeTruthy();
    expect(
      screen.getByText('看不到「nas」上的事：设备暂时连不上'),
    ).toBeTruthy();
  });

  it('is not named while it answers', async () => {
    await begin([release], {
      devices: [mbp, box(true)],
      prep: (f) =>
        f.reply('GET', '/v1/devices/nB/v1/todos?q=&ended=1', { todos: [] }),
    });
    expect(screen.queryByText(/box/)).toBeNull();
  });
});

describe('what begins by itself', () => {
  const work = (on: boolean) =>
    ({
      id: 'work',
      name: '工作',
      projects: [],
      ways: { name: '小北', style: 'steady', worker_mode: 'auto', wishes: [] },
      auto: { on, per_day: 5, today: 2 },
    }) as unknown as Category;

  it('is said on the board, and ends with one tap', async () => {
    const f = await begin([todo('n', '整理相册')], {
      prep: (f) => f.reply('GET', '/v1/devices/nA/v1/categories', [work(true)]),
    });
    expect(screen.getByText(/今天做了 2 件，最多 5 件/)).toBeTruthy();
    f.reply('PUT', '/v1/devices/nA/v1/categories/work', work(false));
    f.reply('GET', '/v1/devices/nA/v1/categories', [work(false)]);
    await press('暂停');
    expect(sent(f, 'PUT')).toEqual([
      [
        '/v1/devices/nA/v1/categories/work',
        { auto: { on: false, per_day: 5 } },
      ],
    ]);
    expect(screen.queryByText(/今天做了/)).toBeNull();
    await press('去打开');
    expect(screen).toHavePathname('/settings/bosses');
  });
});

describe('the board', () => {
  it('has what waits first, by kind', async () => {
    await begin([login, release, todo('n', '整理相册')]);
    expect(
      screen.getAllByRole('tab').map((t) => t.props.accessibilityLabel),
    ).toEqual(['小北，1 件等你', '没有总管的', '全部，1 件等你']);
    expect(screen.getByRole('header', { name: '有 1 件事等你' })).toBeTruthy();
    expect(
      within(screen.getByLabelText('正在做')).getByRole('button', {
        name: '登录不再掉线，正在改',
      }),
    ).toBeTruthy();
    await fireEvent.press(screen.getByRole('tab', { name: /^小北/ }));
    expect(screen.queryByText('整理相册')).toBeNull();
    expect(
      screen.getByRole('header', { name: '小北有 1 件事等你' }),
    ).toBeTruthy();
  });

  it('is read again when the device says that it changed', async () => {
    const f = await begin([release]);
    f.reply('GET', `${TODOS}?q=&ended=1`, { todos: [] });
    await act(async () => f.emit('nA', { kind: 'todos' }));
    expect(screen.getByRole('header', { name: '还没有事' })).toBeTruthy();
  });

  it('as cards takes an answer in place, and says why it was not taken', async () => {
    const f = await begin([release]);
    await press('换成卡片');
    await press('同意');
    expect(screen.getByRole('alert')).toBeTruthy();
    f.reply('PATCH', `${TODOS}/r`, release);
    await press('同意');
    expect(sent(f, 'PATCH').at(-1)).toEqual([
      '/r',
      { version: 2, approved: true },
    ]);
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it.each(['list', 'cards'])(
    'has what is finished apart, as %s, and says that it cannot be used',
    async (view) => {
      local.setItem('rift.board.view', view);
      await begin([login, code]);
      expect(
        within(screen.getByLabelText('正在做')).queryByText('上传大图不再卡住'),
      ).toBeNull();
      const part = within(screen.getByLabelText('已完成'));
      expect(part.getByText(/能试了会到「等你」/)).toBeTruthy();
      await fireEvent.press(
        part.getByRole('button', {
          name: /^上传大图不再卡住，还不能用，检查完叫你/,
        }),
      );
      expect(screen).toHavePathname('/thing/nA/c');
    },
  );

  // It is over once the device was told so, and back once that was taken back.
  const ends = (f: App) => {
    const done: Todo = {
      ...code,
      state: 'done',
      column: 'done',
      shows: 'done',
      done_at: '2026-12-30T08:00:00Z',
      version: 3,
    };
    const answer = (t: Todo) => {
      f.reply('PATCH', `${TODOS}/c`, t);
      f.reply('GET', `${TODOS}?q=&ended=1`, { todos: [t] });
    };
    return {
      over: () => answer(done),
      back: () => answer({ ...code, version: 4 }),
    };
  };
  const END = '结束：上传大图不再卡住';
  const UNDO = '撤回：上传大图不再卡住';

  it('ends what is finished in place, takes it back, and has it with what is over the next time', async () => {
    local.setItem('rift.board.view', 'cards');
    const f = await begin([code], { url: '/' });
    await press(/^任务板/);
    // It did not get there: that is said on the card, and it can be tried again.
    await press(END);
    expect(screen.getByRole('alert')).toHaveTextContent(/^没能结束：/);
    const device = ends(f);
    device.over();
    // Two taps before the first is answered are one.
    const { onClick } = screen.getByRole('button', { name: END }).props;
    await act(async () => {
      onClick({});
      onClick({});
    });
    expect(sent(f, 'PATCH').at(-1)).toEqual([
      '/c',
      { version: 2, state: 'done' },
    ]);
    const part = () => within(screen.getByLabelText('已完成'));
    expect(part().getByText('已结束，没检查过，未必能用')).toBeTruthy();
    expect(screen.queryByRole('button', { name: /^已结束，最近/ })).toBeNull();
    // The second tap of a double tap does not take it back.
    await press(UNDO);
    expect(sent(f, 'PATCH')).toHaveLength(2);
    device.back();
    await wait();
    await press(UNDO);
    expect(sent(f, 'PATCH').at(-1)).toEqual([
      '/c',
      { version: 3, state: 'next', remind_at: '' },
    ]);
    expect(part().getByText(/^还不能用，检查完叫你/)).toBeTruthy();
    device.over();
    await press(END);
    await press('返回');
    await press(/^任务板/);
    expect(screen.queryByLabelText('已完成')).toBeNull();
    expect(
      screen.getByRole('button', { name: '已结束，最近：上传大图不再卡住' }),
    ).toBeTruthy();
  });

  it('ends it from the list of tasks with a long press, and takes it back there', async () => {
    const f = await begin([code], { url: '/' });
    await act(async () =>
      f.emit('nA', { kind: 'task', task: task('t2', 'idle') }),
    );
    await enter('w');
    const menu = async () => {
      await fireEvent(screen.getByText('任务 t2'), 'longPress');
      await wait();
      return within(screen.getByLabelText('任务 t2 的操作'))
        .getAllByRole('button')
        .map((b) => b.props.accessibilityLabel);
    };
    expect((await menu())[1]).toBe('结束');
    expect(screen.getByText('不等检查了，不代表能用')).toBeTruthy();
    ends(f).over();
    await press('结束');
    expect(sent(f, 'PATCH')).toEqual([['/c', { version: 2, state: 'done' }]]);
    expect((await menu())[1]).toBe('撤回结束');
    ends(f).back();
    await press('撤回结束');
    expect(sent(f, 'PATCH').at(-1)).toEqual([
      '/c',
      { version: 3, state: 'next', remind_at: '' },
    ]);
    expect((await menu())[1]).toBe('结束');
  });

  it('cannot end what is on a device that is away', async () => {
    local.setItem('rift.board.view', 'cards');
    const f = await begin([code]);
    await f.setDevices([dev('nA', 'mbp', false)]);
    expect(screen.getByText('离线前：做完了，还没检查')).toBeTruthy();
    expect(screen.queryByRole('button', { name: END })).toBeNull();
  });

  it('asks whether what is done in another way may end', async () => {
    const f = await begin([
      todo('n', '卡片放顶部', {
        shows: 'you',
        replace_ask: { id: 'o', title: '放进右侧栏' },
      }),
    ]);
    await press('换成卡片');
    expect(
      screen.getByText(/^「放进右侧栏」接着做了，这件可以结束吗？/),
    ).toBeTruthy();
    f.reply(
      'PATCH',
      `${TODOS}/n`,
      todo('n', '卡片放顶部', {
        version: 3,
        state: 'dropped',
        column: 'done',
        done_at: '2026-12-26T08:00:00Z',
        replaced_by: { id: 'o', title: '放进右侧栏' },
      }),
    );
    await press('结束这件');
    expect(sent(f, 'PATCH')).toEqual([
      ['/n', { version: 2, state: 'dropped', replaced_by: 'o' }],
    ]);
  });

  it('says why something stands still', async () => {
    await begin([
      todo('e', '加上筛选', {
        column: 'you',
        wait: 'stopped',
        halt: { why: 'error' },
      }),
      todo('u', '整理图片', {
        column: 'you',
        wait: 'stopped',
        halt: { why: 'user' },
      }),
    ]);
    for (const name of [/^加上筛选，出错停下了/, /^整理图片，你停下的/])
      expect(screen.getByRole('button', { name })).toBeTruthy();
  });

  it('takes something new', async () => {
    const f = await begin([]);
    f.reply('POST', TODOS, todo('x', '买菜'));
    await press('加一件事');
    await press('加上');
    expect(screen.getByText('写一句话说明是什么事')).toBeTruthy();
    await fireEvent.changeText(screen.getByLabelText('什么事，一句话'), '买菜');
    await fireEvent.press(
      screen.getByRole('switch', { name: '开始前要我同意' }),
    );
    await press('加上');
    expect(sent(f, 'POST')).toEqual([
      ['', { title: '买菜', text: '', project: '', major: '你标成了重大的' }],
    ]);
  });

  it('keeps what was not done too, with the reason, and gives it back', async () => {
    const over = { column: 'done', done_at: '2026-12-26T08:00:00Z' } as const;
    const list = [
      todo('d', '换掉旧组件', { ...over, state: 'done', result: '更快了' }),
      todo('x', '换首页大图', { ...over, state: 'dropped', note: '不用换' }),
      todo('r', '卡片放顶部', {
        ...over,
        state: 'dropped',
        replaced_by: { id: 'o', title: '放进右侧栏' },
      }),
    ];
    const f = await begin(list);
    f.reply('GET', `${TODOS}?q=&done=50&ended=1`, { todos: list });
    await press(/^已结束/);
    await wait();
    expect(
      screen.getByRole('button', {
        name: '卡片放顶部，被取代：改由「放进右侧栏」接着做',
      }),
    ).toBeTruthy();
    await fireEvent.press(screen.getByRole('radio', { name: '没做的' }));
    expect(screen.queryByText('换掉旧组件')).toBeNull();
    await press('换首页大图，不做了：不用换');
    f.reply('PATCH', `${TODOS}/x`, todo('x', '换首页大图', { version: 3 }));
    await press('拿回来');
    expect(sent(f, 'PATCH')).toEqual([
      ['/x', { version: 2, state: 'next', remind_at: '' }],
    ]);
  });

  it('keeps what is done, to be searched', async () => {
    const f = await begin([
      todo('d', '换掉旧组件', {
        column: 'done',
        done_at: '2026-12-26T08:00:00Z',
      }),
    ]);
    f.reply('GET', `${TODOS}?q=&done=50&ended=1`, {
      todos: [
        todo('d', '换掉旧组件', {
          column: 'done',
          done_at: '2026-12-26T08:00:00Z',
          result: '打开更快了',
        }),
      ],
    });
    f.reply('GET', `${TODOS}?q=%E7%99%BB%E5%BD%95&done=50&ended=1`, {
      todos: [],
    });
    await press(/^已结束/);
    await wait();
    expect(
      screen.getByRole('button', { name: '换掉旧组件，打开更快了' }),
    ).toBeTruthy();
    await fireEvent.changeText(screen.getByLabelText('搜索已结束的事'), '登录');
    await wait();
    expect(screen.getByText('没有找到')).toBeTruthy();
  });
});

describe('one thing', () => {
  const open = (t: Todo, talk: TodoTalk[] = [], more?: (f: App) => void) =>
    begin([t], {
      url: `/thing/nA/${t.id}`,
      prep: (f) => {
        f.reply('GET', `${TODOS}/${t.id}/talk`, talk);
        more?.(f as App);
      },
    });

  it('shows what it is, how far it is, and what was said about it', async () => {
    await open(login, [
      { seq: 1, question: '为什么会掉', answer: '凭证过期了', at: '' },
    ]);
    expect(screen.getByRole('header', { name: '登录不再掉线' })).toBeTruthy();
    const steps = within(screen.getByLabelText('进展'));
    for (const s of ['找到原因', '正在改', '跑一遍检查'])
      expect(steps.getByText(s)).toBeTruthy();
    expect(screen.getByText('凭证过期了')).toBeTruthy();
  });

  it('keeps what its agent wrote for the boss out of the way until it is checked', async () => {
    await open(code);
    const steps = within(screen.getByLabelText('进展'));
    for (const s of [
      '断了能接着传',
      '活干完了，等总管检查，现在还不能用',
      '能试了会到「等你」，并写清怎么试',
    ])
      expect(steps.getByText(s)).toBeTruthy();
    expect(screen.queryByText('在改')).toBeNull();
    expect(screen.queryByText('提交 a1b2c3，没合并')).toBeNull();
    await press('交给总管的说明');
    expect(screen.getByText('提交 a1b2c3，没合并')).toBeTruthy();
  });

  it('is ended from its page while nobody has checked it, and taken back there', async () => {
    const f = await open(code);
    expect(screen.getByText(/^“结束”是不等检查了/)).toBeTruthy();
    const done = {
      ...code,
      state: 'done',
      column: 'done',
      shows: 'done',
      done_at: '2026-12-30T08:00:00Z',
      version: 3,
    } satisfies Todo;
    f.reply('PATCH', `${TODOS}/c`, done);
    f.reply('GET', `${TODOS}?q=&ended=1`, { todos: [done] });
    await press('结束');
    expect(screen.getByText('没检查过，未必能用，也不会再叫你试')).toBeTruthy();
    expect(screen.getByRole('button', { name: '还有问题' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: '结束' })).toBeNull();
    f.reply('PATCH', `${TODOS}/c`, { ...code, version: 4 });
    f.reply('GET', `${TODOS}?q=&ended=1`, { todos: [{ ...code, version: 4 }] });
    await wait();
    await press('撤回：上传大图不再卡住');
    expect(sent(f, 'PATCH').at(-1)).toEqual([
      '/c',
      { version: 3, state: 'next', remind_at: '' },
    ]);
    expect(screen.getByRole('button', { name: '结束' })).toBeTruthy();
  });

  it('is asked about, one question at a time', async () => {
    const f = await open(release);
    f.reply('POST', `${TODOS}/r/talk`, {
      seq: 1,
      question: '不做会怎样？',
      at: '',
    });
    await press('不做会怎样？');
    expect(sent(f, 'POST')).toEqual([['/r/talk', { text: '不做会怎样？' }]]);
    expect(
      screen.getByRole('button', { name: '有别的办法吗？' }),
    ).toBeDisabled();
    f.reply('GET', `${TODOS}/r/talk`, [
      { seq: 1, question: '不做会怎样？', answer: '没影响', at: '' },
    ]);
    await act(async () => f.emit('nA', { kind: 'todos' }));
    expect(screen.getByText('没影响')).toBeTruthy();
  });

  it('goes back with what is wrong, and is over with a tap', async () => {
    const f = await open(hint);
    f.reply('POST', `${TODOS}/h/back`, hint);
    f.reply('PATCH', `${TODOS}/h`, hint);
    await press('还有问题');
    await press('退回去改');
    expect(screen.getByText('写一句哪里不对')).toBeTruthy();
    await fireEvent.changeText(screen.getByLabelText('哪里不对'), '没看到');
    await press('退回去改');
    expect(sent(f, 'POST')).toEqual([['/h/back', { text: '没看到' }]]);
    await press('没问题');
    expect(sent(f, 'PATCH')).toEqual([['/h', { version: 2, state: 'done' }]]);
  });

  it('is no longer to be agreed to once it was sent back, before the device says that its board changed', async () => {
    const f = await open(hint);
    const back = {
      ...hint,
      version: 3,
      state: 'doing',
      column: 'now',
      wait: undefined,
      ready: undefined,
    };
    f.reply('POST', `${TODOS}/h/back`, back);
    f.reply('GET', `${TODOS}?q=&ended=1`, { todos: [back] });
    await press('还有问题');
    await fireEvent.changeText(screen.getByLabelText('哪里不对'), '没看到');
    await press('退回去改');
    expect(screen.queryByRole('button', { name: '没问题' })).toBeNull();
  });

  it('is put aside until a day, or dropped with a reason', async () => {
    const f = await open(release);
    f.reply('PATCH', `${TODOS}/r`, release);
    await press('先不做');
    await fireEvent.changeText(
      screen.getByLabelText('为什么先不做（可以不写）'),
      '等定稿',
    );
    await press('放下');
    expect(sent(f, 'PATCH')).toEqual([
      ['/r', { version: 2, note: '等定稿', state: 'later', remind_at: '' }],
    ]);
    await press('更多');
    await press('不做了');
    await press('不做了');
    expect(sent(f, 'PATCH').at(-1)).toEqual([
      '/r',
      { version: 2, note: '', state: 'dropped' },
    ]);
  });

  it('begins at once', async () => {
    const thing = todo('n', '整理相册', { project: '/w' });
    const f = await open(thing);
    const begun = {
      ...thing,
      version: 9,
      state: 'doing',
      column: 'now',
      task_id: 't9',
    };
    f.reply('POST', `${TODOS}/n/start`, begun);
    f.reply('GET', `${TODOS}?q=&ended=1`, { todos: [begun] });
    await press('开始做');
    expect(f.client.createTask).not.toHaveBeenCalled();
    expect(screen).toHavePathname('/thing/nA/n');
    expect(screen.queryByText('开始做')).toBeNull();
    expect(screen.getByText('打开会话')).toBeTruthy();
  });

  it('says why it cannot begin', async () => {
    const f = await open(todo('n', '整理相册', { project: '/w' }));
    f.client.run.mockRejectedValueOnce(
      new RiftError(400, '已经有任务在做这件事了'),
    );
    await press('开始做');
    expect(screen.getByText('已经有任务在做这件事了')).toBeTruthy();
  });

  it('is given to a new task as the user picks, which says what it does', async () => {
    const f = await open(
      todo('n', '整理相册', { text: '按年份', project: '/w' }),
      [],
      (f) => {
        f.client.projects.mockResolvedValue([
          { path: '/w', name: 'web', default_name: true, init_script: '' },
        ]);
      },
    );
    await press('更多');
    await fireEvent.press(screen.getByText('自己选设备和模型再开始'));
    expect(screen.getByLabelText('要做的事').props.value).toBe(
      '整理相册\n\n按年份',
    );
    f.client.createTask.mockResolvedValue(task('t9', 'running'));
    await fireEvent.press(screen.getByText('开始'));
    expect(f.client.createTask).toHaveBeenCalledWith(
      'nA',
      expect.objectContaining({ todo_id: 'n', workdir: '/w' }),
    );
  });

  it('goes along to the other device the user picks', async () => {
    const n = todo('n', '整理相册', { project: '/w' });
    const mbp = dev('nA', 'mbp', true);
    const f = await begin([n], {
      url: '/thing/nA/n',
      devices: [
        { ...mbp, info: { ...mbp.info, hands_todos: true } },
        dev('nB', '客厅电脑', true),
      ],
      prep: (f) => {
        const web = { name: 'web', default_name: true, init_script: '' };
        const repo = 'github.com/me/web';
        f.client.projects.mockImplementation(async (device) =>
          device === 'nA'
            ? [{ ...web, path: '/w', repo }]
            : [
                {
                  ...web,
                  path: '/x',
                  name: 'x',
                  last_used_at: '2026-12-26T08:00:00Z',
                },
                { ...web, path: '/srv/web', repo },
              ],
        );
      },
    });
    await press('更多');
    await fireEvent.press(screen.getByText('自己选设备和模型再开始'));
    await press(/^设备：/);
    await fireEvent.press(screen.getByText('客厅电脑'));
    expect(
      screen.getByText('这件事会跟着交给「客厅电脑」，任务板上还是同一件。'),
    ).toBeTruthy();
    f.reply('POST', `${TODOS}/n/hand`, {
      ...n,
      moving: { device_id: 'nB', task_id: 't_9', at: '' },
    });
    f.client.createTask.mockResolvedValue(task('t_9', 'running'));
    await fireEvent.press(screen.getByText('开始'));
    expect(sent(f, 'POST')).toEqual([['/n/hand', { device_id: 'nB' }]]);
    expect(f.client.createTask).toHaveBeenCalledWith(
      'nB',
      expect.objectContaining({
        workdir: '/srv/web',
        todo_id: 'n',
        todo_device_id: 'nA',
        todo_task_id: 't_9',
      }),
    );
  });

  it('says so when it is gone', async () => {
    await begin([], { url: '/thing/nA/zzz' });
    expect(screen.getByText('这件事不在任务板上了。')).toBeTruthy();
  });
});

describe('something that goes to another device', () => {
  const moving = {
    device_id: 'nB',
    task_id: 't_1',
    at: '2026-12-26T08:00:00Z',
    device: '客厅电脑',
    unsure: true,
  };

  it.each(['list', 'cards'])('offers nothing to do in %s', async (view) => {
    local.setItem('rift.board.view', view);
    await begin([todo('m', '换掉旧的短信服务', { moving })]);
    expect(screen.getByText('正在交给「客厅电脑」，断开了')).toBeTruthy();
    expect(screen.queryByRole('button', { name: '开始做' })).toBeNull();
    await press(/^换掉旧的短信服务/);
    expect(
      screen.getByText('还不知道它接到没有。连上后自动核对，先别另外开始。'),
    ).toBeTruthy();
    expect(screen.queryByRole('button', { name: '更多' })).toBeNull();
  });
});

describe('what waits in line', () => {
  const lined = (id: string, title: string, at: number, stuck?: string) =>
    todo(id, title, {
      category_id: 'work',
      queue: {
        at,
        ahead: at - 1,
        queued_at: '2026-12-26T08:00:00Z',
        ...(stuck ? { stuck } : {}),
        start: {
          caller: {
            task_id: 'b1',
            title: '小北',
            category_id: 'work',
            agent: 'claude-code',
            mode: 'auto',
          },
          request: { action: 'start', text: `${title}，写清楚省了多少` },
        },
      },
    });
  const member = lined('m', '会员年付', 1);
  const sms = lined('s', '换短信服务', 2);
  const hands = (over: Partial<BossHands> = {}): BossHands => ({
    category_id: 'work',
    limit: 2,
    busy: [
      { task_id: 't1', title: '登录不再掉线' },
      { task_id: 't8', title: '合并做好的几件' },
    ],
    waiting: 2,
    ...over,
  });
  const board = async (
    list: Omit<TodoList, 'todos'> & { todos?: Todo[] } = { hands: [hands()] },
    p: Parameters<typeof openApp>[0] = {},
  ) =>
    begin([], {
      ...p,
      prep: (f) => {
        f.reply('GET', `${TODOS}?q=&ended=1`, {
          todos: [login, sms, member, todo('n', '帮助页加目录')],
          ...list,
        });
        p.prep?.(f);
      },
    });

  it('stands below what is at work, which says that it is full and lists what has no place on the board', async () => {
    await board();
    expect(screen.getByText('同时 2 / 2 件在做，2 件在排队')).toBeTruthy();
    const now = within(screen.getByLabelText('正在做'));
    expect(now.getByText(/^正在做 2 \/ 2/)).toHaveTextContent(/满了/);
    expect(
      now.getByRole('button', {
        name: '合并做好的几件，不用你管，也占一个位置',
      }),
    ).toBeTruthy();
    const line = within(screen.getByLabelText('排队中'));
    expect(line.getByText(/^排队中 2/)).toHaveTextContent(/有空位自动开始/);
    expect(
      line.getAllByRole('button').map((b) => b.props.accessibilityLabel),
    ).toEqual(['会员年付，下一个开始', '换短信服务，前面还有 1 件']);
    expect(
      within(screen.getByLabelText('接下来')).getByText(/还没排，不会自己开始/),
    ).toBeTruthy();
  });

  it('is moved from its card, and says there why it could not begin', async () => {
    local.setItem('rift.board.view', 'cards');
    const f = await board();
    await press('更多：换短信服务');
    expect(screen.getByText('在排队，前面还有 1 件')).toBeTruthy();
    // It is the last already.
    expect(screen.queryByRole('button', { name: '往后挪一个' })).toBeNull();
    f.reply('POST', `${TODOS}/s/queue`, sms);
    await press('排到最前');
    await press('更多：换短信服务');
    await press('取消排队');
    expect(sent(f, 'POST')).toEqual([
      ['/s/queue', { version: 2, move: 'first' }],
      ['/s/queue', { version: 2, move: 'off' }],
    ]);
    await press('更多：会员年付');
    expect(screen.getByText('不等空位，会变成同时 3 件')).toBeTruthy();
    f.client.run.mockRejectedValueOnce(
      new RiftError(400, '「客厅电脑」没回应，还不知道它开始没有'),
    );
    await press('现在就做');
    expect(screen.getByRole('alert')).toHaveTextContent(
      '「客厅电脑」没回应，还不知道它开始没有',
    );
    expect(screen).toHavePathname('/board');
  });

  it('is at work once it began, also when nobody can say yet by which task', async () => {
    const f = await board(undefined, { url: '/thing/nA/m' });
    expect(screen.getByText('下一个就是它')).toBeTruthy();
    await press('小北写的完整要求');
    expect(screen.getByText(/写清楚省了多少/)).toBeTruthy();
    const begun: Todo = {
      ...todo('m', '会员年付'),
      state: 'doing',
      column: 'now',
      version: 3,
    };
    f.reply('POST', `${TODOS}/m/start`, begun);
    f.reply('GET', `${TODOS}?q=&ended=1`, { todos: [begun] });
    await press('现在就做');
    expect(screen.queryByRole('button', { name: '现在就做' })).toBeNull();
    expect(screen.queryByRole('button', { name: '打开会话' })).toBeNull();
    expect(screen.getByLabelText('进展')).toBeTruthy();
  });

  it('is put back after it was taken out, with what was asked still there', async () => {
    const off = { ...sms, queue: { ...sms.queue!, off: true } };
    const f = await board(
      { hands: [hands()], todos: [off] },
      { url: '/thing/nA/s' },
    );
    expect(screen.getByText('小北写的完整要求')).toBeTruthy();
    expect(screen.getByRole('button', { name: '开始做' })).toBeTruthy();
    await press('更多');
    f.reply('POST', `${TODOS}/s/queue`, sms);
    await press('放回排队');
    expect(sent(f, 'POST')).toEqual([['/s/queue', { version: 2, move: 'on' }]]);
  });

  it('says on top why nothing begins, and goes on with a tap', async () => {
    const stops: QueueStop[] = [
      {
        why: 'failing',
        at: '2026-12-26T09:00:00Z',
        tasks: [
          { task_id: 't1', title: '头像' },
          { task_id: 't8', title: '页脚' },
        ],
      },
    ];
    const f = await board({ hands: [hands({ busy: [], stops })] });
    const card = within(
      screen.getByLabelText('排队先停下了：连着 2 件一开始就出错'),
    );
    expect(
      card.getByText('「头像」和「页脚」都没能开始。先看原因，再接着排。'),
    ).toBeTruthy();
    expect(screen.getByText(/^排队中 2/)).toHaveTextContent(/先停着/);
    expect(
      screen.getByRole('button', { name: '会员年付，等你点「接着开始」' }),
    ).toBeTruthy();
    const go = '/v1/devices/nA/v1/categories/work/queue';
    f.client.run.mockRejectedValueOnce(new RiftError(502, '连不上「mbp」'));
    await press('接着开始');
    expect(card.getByRole('alert')).toHaveTextContent('连不上「mbp」');
    f.reply('POST', go, hands({ busy: [] }));
    await press('接着开始');
    expect(sent(f, 'POST').at(-1)).toEqual([go, { on: true }]);
    await press('去看看');
    expect(screen).toHavePathname('/task/nA/t1');
  });

  it('shows all of a long reason', async () => {
    const why =
      '没有设备能做这件事：\n- 「办公 Mac」没装 Go\n- 「客厅电脑」离线';
    await board({ todos: [lined('s', '换短信服务', 1, why)] });
    const said = screen.getByText(why);
    expect(said.props.numberOfLines ?? 0).toBe(0);
  });

  it('is nothing a device from before knows of', async () => {
    local.setItem('rift.board.view', 'cards');
    await board({ todos: [login, todo('n', '帮助页加目录')] });
    expect(screen.queryByLabelText('排队中')).toBeNull();
    expect(screen.queryByText(/还没排/)).toBeNull();
    expect(screen.queryByRole('button', { name: /^更多：/ })).toBeNull();
    expect(screen.getByText('正在做 1')).toBeTruthy();
    expect(screen.getByRole('button', { name: '开始做' })).toBeTruthy();
  });
});
