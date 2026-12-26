import type { Category, Event, Task } from '@shared/types';
import { act, fireEvent, screen, within } from 'expo-router/testing-library';

import { rememberWhom } from '@/rift/last-whom';
import { dev, task } from '@/test-utils/fixtures';
import { openApp, wait } from '@/test-utils/open-app';
import { foldable, phone, tablet } from '@/test-utils/pages';

beforeEach(() => {
  jest.useFakeTimers();
  rememberWhom('');
});
afterEach(() => void jest.useRealTimers());

type App = Awaited<ReturnType<typeof openApp>>;

const category = (over: Partial<Category> = {}): Category => ({
  id: 'work',
  name: '工作',
  projects: [],
  boss_task_id: 'b1',
  ways: {
    name: '小北',
    style: 'steady',
    talk: '简短',
    batch: '由你判断',
    worker: 'claude-code',
    worker_mode: 'auto',
    hands: 4,
    wishes: ['周五不要合并'],
  },
  ...over,
});
const CATEGORIES = '/v1/devices/nA/v1/categories';
const boss = (over: Partial<Task> = {}) =>
  task('b1', 'idle', {
    title: '小北',
    role: 'boss',
    category_id: 'work',
    workdir: '/data/bosses/work',
    ...over,
  });
const job = (id: string, title: string, over: Partial<Task> = {}) =>
  task(id, 'running', { title, parent_task_id: 'b1', ...over });

const ev = (seq: number, over: Partial<Event>): Event =>
  ({ task_id: 'b1', seq, ts: '2026-12-26T08:00:00Z', ...over }) as Event;

async function begin(
  p: Parameters<typeof openApp>[0] & { list?: Category[]; tasks?: Task[] } = {},
): Promise<App> {
  const f = await openApp({
    devices: [dev('nA', 'mbp', true)],
    ...p,
    prep: (f) => {
      f.reply('GET', CATEGORIES, p.list ?? [category()]);
      p.prep?.(f);
    },
  });
  await act(async () => {
    for (const t of p.tasks ?? [boss()])
      f.emit('nA', { kind: 'task', task: t });
  });
  return f;
}
const asked = (f: App) =>
  f.client.run.mock.calls.map(([r]) => [
    `${r.method} ${r.path.replace('/v1/devices/nA', '')}`,
    r.body,
  ]);

describe('bosses on the first page', () => {
  it.each([
    ['a phone', phone],
    ['an unfolded phone', foldable],
    ['a tablet', tablet],
  ])('are above the projects on %s, with their work', async (_, size) => {
    await begin({
      size,
      tasks: [
        boss(),
        job('t1', '修好登录'),
        job('t2', '注册页加提示', { status: 'waiting' }),
      ],
    });
    const part = within(screen.getByLabelText('总管'));
    expect(
      part.getByRole('button', { name: '小北，工作总管，1 件等你，1 件在做' }),
    ).toBeTruthy();
    expect(part.getByText('修好登录')).toBeTruthy();
    // The boss itself is no project; its work is not said twice.
    expect(
      screen
        .getAllByTestId('group')
        .map((g) => g.props.accessibilityLabel.split('，')[0]),
    ).toEqual(['w']);
    expect(screen.queryByRole('header', { name: '最近' })).toBeNull();
  });

  it('are not there before there is one', async () => {
    await begin({
      list: [category({ boss_task_id: undefined })],
      tasks: [task('t1', 'idle')],
    });
    expect(screen.queryByLabelText('总管')).toBeNull();
  });
});

describe('the conversation of a boss', () => {
  const open = (events: Event[], over: Partial<Task> = {}) =>
    begin({
      url: '/task/nA/b1',
      tasks: [boss(over), job('t_1', '修好登录')],
      prep: (f) => f.history('nA', 'b1', events),
    });

  it('shows what it gave away, who answers, and what was reported', async () => {
    await open([
      ev(1, {
        type: 'tool_call',
        tool: 'mcp__rift__start_task',
        tool_use_id: 'u1',
        input: { text: '修好登录' },
      }),
      ev(2, {
        type: 'tool_result',
        tool_use_id: 'u1',
        text: '已派出：t_1「修好登录」。',
      }),
      ev(3, { type: 'turn_done' }),
      ev(4, {
        type: 'answer',
        text: '因为过期了',
        from: [{ task_id: 't_1', title: '修好登录', kind: 'answer' }],
      }),
      ev(5, {
        type: 'user_message',
        text: '【来自 Rift，不是用户说的】你派出的任务有结果了。\n\n## 「修好登录」（t_1）做完了\n改好了三处',
        from: [{ task_id: 't_1', title: '修好登录', kind: 'done' }],
      }),
    ]);
    expect(
      within(screen.getByLabelText('派出去的')).getByRole('button', {
        name: '打开「修好登录」',
      }),
    ).toBeTruthy();
    expect(screen.getByText('「修好登录」的 Agent 直接回答')).toBeTruthy();
    expect(screen.queryByText(/改好了三处/)).toBeNull();
    await fireEvent.press(
      screen.getByRole('button', { name: '「修好登录」做完了' }),
    );
    expect(screen.getByText(/改好了三处/)).toBeTruthy();
    expect(screen.getByPlaceholderText('告诉小北要做什么')).toBeTruthy();
  });

  it('leads to a talk aside, and says when that cannot be', async () => {
    const f = await open([]);
    await fireEvent.press(screen.getByText('单独聊'));
    expect(screen.getByText(/^没能另开一段：/)).toBeTruthy();
    f.reply(
      'POST',
      `${CATEGORIES}/work/chats`,
      task('t9', 'idle', { title: '和小北聊', role: 'boss_chat' }),
    );
    await fireEvent.press(screen.getByText('单独聊'));
    expect(asked(f).at(-1)?.[0]).not.toBe('GET /v1/categories');
    expect(screen).toHavePathname('/task/nA/t9');
  });

  it('has the user agree to what was settled in a talk aside', async () => {
    const f = await begin({
      url: '/task/nA/b1',
      tasks: [
        boss({ role: 'boss_chat', title: '登录怎么改', status: 'waiting' }),
      ],
      prep: (f) =>
        f.history('nA', 'b1', [
          ev(1, {
            type: 'permission_request',
            request_id: 'r1',
            tool: 'mcp__rift__hand_over',
            input: { text: '- 改成手机号登录' },
          }),
          ev(2, { type: 'status', status: 'waiting' }),
        ]),
    });
    await wait();
    expect(screen.getByText('这样定，可以吗？')).toBeTruthy();
    expect(screen.getByText('改成手机号登录')).toBeTruthy();
    await fireEvent.press(
      screen.getByRole('button', { name: '就这样，去安排' }),
    );
    expect(f.client.respond).toHaveBeenCalledWith('nA', 'b1', 'r1', {
      decision: 'allow',
    });
  });

  it('is renamed in its settings', async () => {
    const f = await open([]);
    f.reply('PUT', `${CATEGORIES}/work`, category());
    await fireEvent(screen.getByRole('header', { name: '小北' }), 'longPress');
    await fireEvent.changeText(screen.getByLabelText('任务名称'), '大北');
    await fireEvent.press(screen.getByRole('button', { name: '保存' }));
    expect(asked(f)).toContainEqual([
      'PUT /v1/categories/work',
      { ways: { name: '大北' } },
    ]);
    expect(f.client.setTitle).not.toHaveBeenCalled();
  });
});

describe('a new conversation', () => {
  const chat = task('t9', 'idle', { role: 'boss_chat', category_id: 'work' });

  it('is with the boss chosen, and only begun once when the message fails', async () => {
    const f = await begin({ url: '/new' });
    f.reply('POST', `${CATEGORIES}/work/chats`, chat);
    f.client.send.mockRejectedValueOnce(new Error('连接断开'));
    expect(screen.getByLabelText('要做的事')).toBeTruthy();
    await fireEvent.press(
      screen.getByRole('radio', { name: '小北，工作总管' }),
    );
    await fireEvent.press(screen.getByRole('button', { name: '开始聊' }));
    expect(screen.getByRole('alert').props.children).toBe(
      '先写下想和小北聊什么',
    );
    await fireEvent.changeText(screen.getByLabelText('想聊的事'), '登录怎么改');
    await fireEvent.press(screen.getByRole('button', { name: '开始聊' }));
    expect(screen.getByRole('alert').props.children).toBe('连接断开');
    await fireEvent.press(screen.getByRole('button', { name: '开始聊' }));
    expect(
      asked(f).filter(([r]) => r === 'POST /v1/categories/work/chats'),
    ).toHaveLength(1);
    expect(f.client.send).toHaveBeenLastCalledWith(
      'nA',
      't9',
      expect.objectContaining({ text: '登录怎么改' }),
    );
    expect(screen).toHavePathname('/task/nA/t9');
  });

  it('follows the last one', async () => {
    rememberWhom('nA work');
    await begin({ url: '/new' });
    expect(screen.getByRole('radio', { name: '小北，工作总管' })).toBeChecked();
  });

  it('is with a new agent when it is about a project', async () => {
    rememberWhom('nA work');
    await begin({ url: '/new?device=nA&dir=/w' });
    expect(screen.getByLabelText('要做的事')).toBeTruthy();
  });

  it('offers no choice before there is a boss', async () => {
    await begin({
      url: '/new',
      list: [category({ boss_task_id: undefined })],
      tasks: [],
    });
    expect(screen.queryByLabelText('和谁聊')).toBeNull();
  });
});

describe('the settings of bosses', () => {
  const page = (list: Category[], prep?: (f: App) => void) =>
    begin({
      url: '/settings/bosses',
      list,
      prep: (f) => {
        f.client.projects.mockResolvedValue([
          { path: '/w', name: 'web', default_name: true, init_script: '' },
        ]);
        prep?.(f as App);
      },
    });

  it('give it projects, ways and wishes', async () => {
    const f = await page([category()]);
    f.reply('PUT', `${CATEGORIES}/work`, category());
    await fireEvent.press(screen.getByRole('switch', { name: /^web/ }));
    await fireEvent.press(screen.getByRole('radio', { name: /^紧跟/ }));
    await fireEvent.press(
      screen.getByRole('button', { name: '派出去的权限，自动' }),
    );
    await fireEvent.press(screen.getByRole('radio', { name: /^完全放行/ }));
    await fireEvent.press(screen.getByText('去掉'));
    expect(
      asked(f)
        .filter(([r]) => String(r).startsWith('PUT'))
        .map(([, body]) => body),
    ).toEqual([
      { projects: ['/w'] },
      { ways: { style: 'close' } },
      { ways: { worker_mode: 'all' } },
      { ways: { drop_wish: '周五不要合并' } },
    ]);
  });

  it('keep work to some devices', async () => {
    const kept = category({
      projects: ['/w'],
      matched: ['/lib'],
      repos: ['code.example.com'],
      devices: ['nA'],
      extensions: [],
      clash: true,
    });
    const home = category({
      id: 'personal',
      name: '个人',
      projects: [],
      matched: [],
      repos: [],
      devices: [],
      extensions: [],
      boss_task_id: undefined,
    });
    home.ways = { ...home.ways, name: '阿满' };
    const f = await page([kept, home], (a) => {
      a.client.projects.mockResolvedValue([
        { path: '/w', name: 'web', default_name: true, init_script: '' },
        { path: '/lib', name: 'lib', default_name: true, init_script: '' },
      ] as never);
      a.reply('GET', '/v1/devices/nA/v1/extensions', {
        items: [{ kind: 'mcp', name: 'docs' }],
      });
    });
    f.reply('PUT', `${CATEGORIES}/work`, kept);
    f.reply('PUT', `${CATEGORIES}/personal`, home);
    // The only device left, and a project its address puts here, stay as they are.
    expect(screen.getByRole('switch', { name: /^mbp/ })).toBeDisabled();
    expect(screen.getByRole('switch', { name: /^lib/ })).toBeDisabled();
    await fireEvent.press(screen.getByText('没问题，就这样'));
    await fireEvent.press(screen.getByRole('switch', { name: /^docs/ }));
    await fireEvent.press(
      screen.getByRole('button', { name: /加一个仓库地址/ }),
    );
    await fireEvent.changeText(
      screen.getAllByLabelText(/^仓库地址的开头/).at(-1)!,
      'code.example.org/x',
    );
    await fireEvent.press(screen.getByText('保存'));
    await fireEvent.press(screen.getByRole('radio', { name: '不限' }));
    // Work that could then be done anywhere moves only after a yes.
    await fireEvent.press(screen.getByRole('radio', { name: '个人' }));
    await fireEvent.press(screen.getByRole('switch', { name: /^web/ }));
    const puts = () =>
      asked(f)
        .filter(([r]) => String(r).startsWith('PUT'))
        .map(([, body]) => body);
    expect(puts()).toEqual([
      { settled: true },
      { extensions: ['mcp:docs'] },
      { repos: ['code.example.com', 'code.example.org/x'] },
      { devices: [] },
    ]);
    expect(screen.getByText(/「个人」不限设备/)).toBeTruthy();
    await fireEvent.press(screen.getByRole('button', { name: '移过去' }));
    expect(puts().at(-1)).toEqual({ projects: ['/w'] });
  });

  it('begin things by itself, so many a day', async () => {
    const f = await page([
      category({ auto: { on: true, per_day: 5, today: 2 } }),
    ]);
    f.reply('PUT', `${CATEGORIES}/work`, category());
    await fireEvent.press(
      screen.getByRole('button', { name: /^每天最多几件/ }),
    );
    await fireEvent.press(screen.getByRole('radio', { name: '10 件' }));
    await fireEvent.press(
      screen.getByRole('switch', { name: /^空闲时自己做/ }),
    );
    expect(
      asked(f)
        .filter(([r]) => String(r).startsWith('PUT'))
        .map(([, body]) => body),
    ).toEqual([
      { auto: { on: true, per_day: 10 } },
      { auto: { on: false, per_day: 5 } },
    ]);
  });

  it('stop it with all it gave away', async () => {
    const f = await begin({
      url: '/settings/bosses',
      tasks: [
        boss({ status: 'running' }),
        job('j1', '修好登录'),
        job('j2', '注册提示', { status: 'waiting' }),
        job('j3', '做完的', { status: 'idle' }),
      ],
    });
    await fireEvent.press(screen.getByRole('button', { name: /^全部停下/ }));
    await fireEvent.press(
      screen.getAllByRole('button', { name: '全部停下' }).at(-1)!,
    );
    expect(
      f.client.interrupt.mock.calls.map((c) => (c as unknown[])[1]),
    ).toEqual(['b1', 'j2', 'j1']);
  });

  it('say that an older Rift keeps no work to devices', async () => {
    await page([category()]);
    expect(screen.getByText(/更新这台设备上的 Rift 后/)).toBeTruthy();
    expect(screen.queryByText('能在哪些设备上做')).toBeNull();
  });

  it('have it begin, and say why it cannot', async () => {
    const f = await page([category({ boss_task_id: undefined })]);
    await fireEvent.press(
      screen.getByRole('button', { name: '让小北开始工作' }),
    );
    expect(screen.getByRole('alert')).toBeTruthy();
    f.reply('POST', `${CATEGORIES}/work/boss`, boss());
    await fireEvent.press(
      screen.getByRole('button', { name: '让小北开始工作' }),
    );
    expect(asked(f)).toContainEqual([
      'POST /v1/categories/work/boss',
      { fresh: false },
    ]);
    expect(screen).toHavePathname('/task/nA/b1');
  });
});
