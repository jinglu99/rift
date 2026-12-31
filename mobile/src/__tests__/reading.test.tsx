import { joinMessage } from '@shared/pasted';
import type { Event, MemoryNote, Task } from '@shared/types';
import { act, fireEvent, screen, within } from 'expo-router/testing-library';
import { BackHandler } from 'react-native';

import { RiftError } from '@/rift/client';
import { dev, task } from '@/test-utils/fixtures';
import { openInW, wait } from '@/test-utils/open-app';
import { tablet } from '@/test-utils/pages';

const mockCopied = jest.fn();
jest.mock('expo-clipboard', () => ({
  setStringAsync: (t: string) => mockCopied(t),
}));

let seq = 0;
beforeEach(() => {
  seq = 0;
  mockCopied.mockReset().mockResolvedValue(true);
  jest.useFakeTimers({ now: new Date('2026-12-24T10:30:00') });
});
afterEach(() => void jest.useRealTimers());

const at = (time: string) => new Date(`2026-12-24T${time}`).toISOString();
const ev = (over: Partial<Event>): Event => ({
  task_id: 't1',
  seq: ++seq,
  ts: '',
  type: 'status',
  ...over,
});
// One turn: what was asked at 10:00, and the answer 95 seconds later.
const turn = (ask: string, answer: string, time = '10:00'): Event[] => [
  ev({ type: 'user_message', text: ask, ts: at(`${time}:00`) }),
  ev({ type: 'assistant_text', text: answer, ts: at(`${time}:30`) }),
  ev({
    type: 'turn_done',
    ts: new Date(Date.parse(at(`${time}:00`)) + 95_000).toISOString(),
    agent_msg_id: 'm1',
  }),
];

const open = async (
  events: Event[],
  over: Partial<Task> = {},
  size?: readonly [number, number],
) => {
  const f = await openInW({
    devices: [dev('nA', 'mbp', true)],
    url: '/task/nA/t1',
    size,
    prep: (f) => f.history('nA', 't1', events),
  });
  await act(async () =>
    f.emit('nA', { kind: 'task', task: task('t1', 'idle', over) }),
  );
  return f;
};
type App = Awaited<ReturnType<typeof open>>;
const more = (f: App, ...events: Event[]) =>
  act(async () => {
    for (const event of events) f.emit('nA', { kind: 'event', event });
  });
const press = (name: string | RegExp) =>
  fireEvent.press(screen.getByLabelText(name));
const button = (name: string | RegExp) =>
  fireEvent.press(screen.getByRole('button', { name }));
const hold = (text: string) => fireEvent(screen.getByText(text), 'longPress');
const on = '/v1/devices/nA/v1/tasks/t1';

describe('a long conversation', () => {
  const long = () =>
    Array.from({ length: 200 }, (_, i) => turn(`问 ${i}`, `答 ${i}`)).flat();
  const scroll = (y: number) =>
    fireEvent.scroll(screen.getByTestId('feed'), {
      nativeEvent: {
        contentOffset: { x: 0, y },
        contentSize: { width: 390, height: 9000 },
        layoutMeasurement: { width: 390, height: 600 },
      },
    });

  it('loads only the latest page at first, then older pages as the reader goes up', async () => {
    const messages = Array.from({ length: 150 }, (_, i) =>
      ev({ type: 'user_message', text: `问 ${i + 1}` }),
    );
    const f = await open(messages);
    expect(screen.getByText('问 150')).toBeOnTheScreen();
    expect(screen.getByText('问 51')).toBeOnTheScreen();
    expect(screen.queryByText('问 50')).toBeNull();
    expect(f.stream('nA')?.loads).toEqual(['t1']);
    // Coming near the top asks the device for the next older page.
    await scroll(8400);
    await scroll(5000);
    await scroll(500);
    await wait();
    expect(f.stream('nA')?.earlier).toEqual(['t1@51']);
    expect(screen.getByText('问 1')).toBeOnTheScreen();
    // What comes in takes nothing away from who reads further up.
    await more(f, ev({ type: 'user_message', text: '又问' }));
    expect(screen.getByText('问 1')).toBeOnTheScreen();
  });

  // Android closes the app over a role it does not know, such as status.
  it('says that older messages are loading in a role Android knows', async () => {
    const f = await open(
      Array.from({ length: 150 }, () => ev({ type: 'thinking_delta' })),
    );
    const stream = f.client.events.mock.results[0].value;
    stream.loadEarlier = () => new Promise(() => {});
    await button('加载更早的消息');
    expect(screen.getByText('正在加载更早的消息…')).toHaveProp(
      'accessibilityRole',
      'summary',
    );
  });

  it('starts further back when the reader is led there', async () => {
    const events = long();
    const f = await openInW({
      devices: [dev('nA', 'mbp', true)],
      url: `/task/nA/t1?at=${events[30].seq}`,
      prep: (f) => f.history('nA', 't1', events),
    });
    await act(async () =>
      f.emit('nA', { kind: 'task', task: task('t1', 'idle') }),
    );
    expect(screen.getByText('问 10')).toBeOnTheScreen();
    expect(screen.getByTestId('target')).toBeOnTheScreen();
  });
});

describe('copying', () => {
  it('copies what was asked, what was answered and a block of code', async () => {
    await open(turn('修一下重连', '改好了：\n\n```sh\ngo test\n```'));
    await hold('修一下重连');
    await button('复制');
    expect(mockCopied).toHaveBeenLastCalledWith('修一下重连');
    expect(screen.getByRole('alert')).toHaveTextContent('已复制');
    await hold('改好了：');
    expect(screen.queryByRole('button', { name: /^回退/ })).toBeNull();
    await button('复制');
    expect(mockCopied).toHaveBeenLastCalledWith(
      '改好了：\n\n```sh\ngo test\n```',
    );
    await press('复制代码');
    expect(mockCopied).toHaveBeenLastCalledWith('go test');
    await wait(2000);
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('says when it could not', async () => {
    mockCopied.mockRejectedValue(new Error('no'));
    await open(turn('修一下重连', '好'));
    await hold('修一下重连');
    await button('复制');
    expect(screen.getByRole('alert')).toHaveTextContent('没能复制');
  });
});

describe('where one is', () => {
  const scroll = (y: number) =>
    fireEvent.scroll(screen.getByTestId('feed'), {
      nativeEvent: {
        contentOffset: { x: 0, y },
        contentSize: { width: 390, height: 3000 },
        layoutMeasurement: { width: 390, height: 600 },
      },
    });

  it('offers the way back to the newest once scrolled up, and says when there is more', async () => {
    const f = await open(turn('修一下重连', '改好了'));
    await scroll(2400);
    expect(screen.queryByText('回到最新')).toBeNull();
    await scroll(1000);
    expect(screen.getByLabelText('回到最新')).toBeOnTheScreen();
    await more(f, ev({ type: 'user_message', text: '再看看' }));
    await press('回到最新，有新输出');
    expect(screen.queryByText('回到最新')).toBeNull();
  });

  it('says when each message was sent, how long a turn took and how long one runs', async () => {
    const f = await open(turn('修一下重连', '改好了'));
    expect(screen.getByText('10:00')).toBeOnTheScreen();
    expect(screen.getByText('10:01，用时 1 分 35 秒')).toBeOnTheScreen();
    await act(async () =>
      f.emit('nA', {
        kind: 'task',
        task: task('t1', 'running', { last_seq: 9 }),
      }),
    );
    await more(f, ev({ type: 'user_message', text: '再', ts: at('10:29:50') }));
    expect(screen.getByText('已运行 10 秒')).toBeOnTheScreen();
    await wait(5000);
    expect(screen.getByText('已运行 15 秒')).toBeOnTheScreen();
  });
});

describe('the tools of a task', () => {
  it('say where it works, on which branch and how full its context is', async () => {
    const f = await open(turn('修', '好'), {
      workdir: '/w/.worktrees/a',
      worktree_of: '/w',
      branch: 'fix/a',
      context_tokens: 170_000,
      context_max_tokens: 200_000,
    });
    // As it was made, until the device has told.
    expect(screen.getByText('mbp / w / 单独的文件夹')).toBeOnTheScreen();
    f.reply('GET', `${on}/git`, { branch: 'fix/b', worktree: true });
    f.reply('GET', `${on}/context`, {
      tokens: 171_000,
      max_tokens: 200_000,
      percent: 85.5,
      live: false,
      categories: [{ name: 'Messages', tokens: 120_000 }],
    });
    await act(async () =>
      f.emit('nA', {
        kind: 'task',
        task: task('t1', 'error', {
          workdir: '/w/.worktrees/a',
          worktree_of: '/w',
          branch: 'fix/a',
          context_tokens: 170_000,
          context_max_tokens: 200_000,
          last_seq: 9,
        }),
      }),
    );
    await wait(1000);
    expect(screen.getByText('mbp / w / 单独的文件夹')).toBeOnTheScreen();
    await press('更多操作');
    const usage = within(screen.getByLabelText('上下文用量'));
    expect(usage.getByText(/^已用 86%/)).toBeOnTheScreen();
    expect(usage.getByText(/快满了/)).toBeOnTheScreen();
    expect(usage.getByText('上次一轮结束时的用量')).toBeOnTheScreen();
    await press('关闭弹窗');
    await press('在哪里做：mbp，w，单独的文件夹');
    expect(screen.getAllByText(/worktree$/).length).toBeGreaterThan(0);
    expect(screen.getByText('分支 fix/b')).toBeOnTheScreen();
    await press('w，分支 fix/b');
    expect(mockCopied).toHaveBeenLastCalledWith('fix/b');
    await press('复制路径');
    expect(mockCopied).toHaveBeenLastCalledWith('/w/.worktrees/a');
    await press('看文件');
    expect(screen).toHavePathnameWithParams('/task/nA/t1?panel=files');
  });

  it('name the branch of each repository of a group', async () => {
    const f = await open([], {});
    f.reply('GET', `${on}/git`, {
      worktree: false,
      repos: [
        { name: 'api', branch: 'dev' },
        { name: 'web', commit: 'abc123' },
      ],
    });
    await act(async () =>
      f.emit('nA', {
        kind: 'task',
        task: task('t1', 'error', { last_seq: 9 }),
      }),
    );
    await wait(1000);
    await press('在哪里做：mbp，w，项目主文件夹');
    await button('w，分支 2 个仓库 · 分支不同');
    expect(screen.getByLabelText('api：dev')).toBeOnTheScreen();
    expect(
      screen.getByLabelText('web：不在分支上（abc123）'),
    ).toBeOnTheScreen();
  });
});

const background = (): Event[] => [
  ev({ type: 'user_message', text: '起服务', ts: at('10:00:00') }),
  ...['b1', 'b2'].flatMap((id, i) => [
    ev({
      type: 'tool_call',
      tool: 'Bash',
      tool_use_id: id,
      ts: at(`10:0${i + 1}:00`),
      input: { command: `serve ${id}`, description: `服务 ${id}` },
    }),
    ev({
      type: 'task_started',
      tool_use_id: id,
      agent_task_id: `k-${id}`,
      background: true,
    }),
  ]),
  ev({ type: 'turn_done', ts: at('10:03:00') }),
];
const output = (id: string) => `${on}/steps/${id}/output`;

describe('what runs in the background', () => {
  it('is there with what is queued also when it began before the latest page', async () => {
    const f = await open(
      [
        ...background(),
        ev({
          type: 'queue',
          queue: [{ id: 'q1', text: '再看看日志', created_at: '' }],
        }),
      ]
        .map((e) => ({
          ...e,
          carried: ['tool_call', 'task_started', 'queue'].includes(e.type),
        }))
        .concat(
          Array.from({ length: 150 }, (_, i) => ({
            ...ev({ type: 'user_message', text: `问 ${i}` }),
            carried: false,
          })),
        ),
    );
    expect(screen.queryByText('起服务')).toBeNull();
    expect(screen.getByText('排队 1 条：再看看日志')).toBeOnTheScreen();
    // The conversation goes on from the page, without the steps that came along.
    expect(screen.queryByText(/条命令/)).toBeNull();
    await button('2 个后台任务在运行');
    await button('服务 b1，后台运行中，10:01 开始');
    expect(screen.getByText('serve b1')).toBeOnTheScreen();
    await more(
      f,
      ev({
        type: 'task_finished',
        tool_use_id: 'b1',
        step_status: 'completed',
      }),
      ev({ type: 'queue' }),
    );
    expect(screen.queryByText('2 个后台任务在运行')).toBeNull();
    expect(screen.queryByText(/再看看日志/)).toBeNull();
  });

  it('stays in sight, can be ended, and its output followed', async () => {
    const f = await open(background());
    await button('2 个后台任务在运行');
    await button('服务 b1，后台运行中，10:01 开始');
    expect(screen.getByText(/10:01 开始/)).toBeOnTheScreen();
    f.reply('GET', output('b1'), {
      output: 'listening',
      total_bytes: 9,
      truncated: false,
    });
    await wait(2000);
    expect(screen.getByText('listening')).toBeOnTheScreen();
    expect(screen.getByText('serve b1')).toBeOnTheScreen();
    f.reply('GET', output('b1'), {
      output: 'GET /',
      total_bytes: 20_480,
      truncated: true,
    });
    await wait(2000);
    expect(screen.getByText('GET /')).toBeOnTheScreen();
    expect(screen.getByText(/只显示最后 8 KB（共 20 KB）/)).toBeOnTheScreen();
    await press('复制输出');
    expect(mockCopied).toHaveBeenCalledWith('GET /');
    // Once it is over it is read one more time, and no more.
    await more(
      f,
      ev({
        type: 'task_finished',
        tool_use_id: 'b1',
        step_status: 'completed',
      }),
    );
    const reads = f.client.run.mock.calls.length;
    await wait(10_000);
    expect(f.client.run.mock.calls.length).toBe(reads);
    f.reply('GET', output('b1'), new RiftError(404, '输出已经清理'));
  });

  it('says why its output cannot be read', async () => {
    const f = await open(background());
    f.reply('GET', output('b2'), new RiftError(404, '输出已经清理'));
    await button('2 个后台任务在运行');
    await button(/^服务 b2，/);
    expect(screen.getByRole('alert')).toHaveTextContent(
      '读不到输出：输出已经清理',
    );
  });

  it('is all listed, with the way back from each to the list', async () => {
    let gone: (() => boolean | null | undefined)[] = [];
    jest.spyOn(BackHandler, 'addEventListener').mockImplementation((_, fn) => {
      gone.push(fn as () => boolean);
      return { remove: () => (gone = gone.filter((g) => g !== fn)) };
    });
    await open(background());
    await press('更多操作');
    await button('后台任务');
    await button(/^服务 b2，/);
    expect(screen.getByText('serve b2')).toBeOnTheScreen();
    await press('返回上一层');
    expect(screen.getByText('后台任务')).toBeOnTheScreen();
    await button(/^服务 b2，/);
    const back = () => act(async () => void gone.at(-1)?.());
    await back();
    expect(screen.queryByText('serve b2')).toBeNull();
    expect(screen.getByText('后台任务')).toBeOnTheScreen();
    await back();
    expect(screen.queryByText('后台任务')).toBeNull();
    jest.restoreAllMocks();
  });
});

it('shows a command with all of its output beside the task', async () => {
  const long = Array.from({ length: 60 }, (_, i) => `行 ${i}`).join('\n');
  await open(
    [
      ev({
        type: 'tool_call',
        tool: 'Bash',
        tool_use_id: 'u1',
        input: { command: 'go test ./...' },
      }),
      ev({ type: 'tool_result', tool_use_id: 'u1', text: long }),
      ev({ type: 'turn_done' }),
    ],
    {},
    tablet,
  );
  await fireEvent.press(screen.getByText('运行 go test ./...'));
  await button('看详情');
  expect(screen.getByText(/^行 0 行 1 /)).toBeOnTheScreen();
  await press('复制命令');
  expect(mockCopied).toHaveBeenCalledWith('go test ./...');
  await press('关闭');
  expect(screen.queryByLabelText('复制命令')).toBeNull();
});

describe('going back', () => {
  const two = () => [
    ...turn('第一件', '做完了', '10:00'),
    ...turn('第二件', '也做完了', '10:10'),
  ];
  const options = `${on}/rewind-options?at_seq=4`;

  it('takes the conversation and the files back, and the message returns to the box', async () => {
    const f = await open([
      ...turn('第一件', '做完了', '10:00'),
      ev({
        type: 'user_message',
        text: joinMessage({ text: '第二件', pastes: ['日志\n一行'] }),
        ts: at('10:10:00'),
        attachments: [
          {
            id: 'i1',
            name: 'a.png',
            mime: 'image/png',
            size: 9,
            kind: 'image',
          },
        ],
      }),
      ev({ type: 'turn_done', ts: at('10:11:00'), agent_msg_id: 'm2' }),
    ]);
    f.reply('GET', options, {
      conversation_ok: true,
      code_ok: true,
      files: ['src/a.ts'],
      insertions: 3,
      deletions: 1,
    });
    f.reply('POST', `${on}/rewind`, {});
    await hold('第二件');
    await button('回退到这里');
    expect(screen.getByText('src/a.ts')).toBeOnTheScreen();
    await button('回退');
    expect(f.client.run).toHaveBeenLastCalledWith(
      expect.objectContaining({
        path: `${on}/rewind`,
        body: { at_seq: 4, conversation: true, code: true },
      }),
    );
    expect(screen.getByLabelText('消息')).toHaveDisplayValue('第二件');
    expect(
      within(screen.getByLabelText('要发送的复制的文本')).getByText('2 行'),
    ).toBeOnTheScreen();
    expect(
      within(screen.getByLabelText('要发送的附件')).getByText('a.png'),
    ).toBeOnTheScreen();
  });

  it('offers only what can be done, and says why not and what went wrong', async () => {
    const f = await open(two());
    f.reply('GET', options, {
      conversation_ok: true,
      code_ok: false,
      code_reason: '没有留下文件快照',
    });
    await hold('第二件');
    await button('回退到这里');
    expect(screen.getByRole('radio', { name: /^对话和代码/ })).toBeDisabled();
    expect(screen.getByRole('radio', { name: /^只回退对话/ })).toBeChecked();
    f.reply('POST', `${on}/rewind`, new RiftError(409, '任务正在运行'));
    await button('回退');
    expect(screen.getByRole('alert')).toHaveTextContent('任务正在运行');
    expect(screen.getByLabelText('消息')).toHaveDisplayValue('');
  });

  const calls = (f: App, path: string) =>
    f.client.run.mock.calls.map(([r]) => r).filter((r) => r.path === path);

  it('changes a message and sends it again from where it was', async () => {
    const f = await open(two());
    f.reply('GET', options, {
      conversation_ok: true,
      code_ok: true,
      files: ['src/a.ts'],
    });
    f.reply('POST', `${on}/rewind`, {});
    await hold('第二件');
    await button(/^编辑后重试/);
    expect(screen.getByText('src/a.ts')).toBeOnTheScreen();
    await fireEvent.press(screen.getByRole('switch', { name: '同时恢复文件' }));
    await fireEvent.changeText(
      screen.getByLabelText('修改这条消息'),
      '第二件，换个做法',
    );
    await button('发送');
    expect(calls(f, `${on}/rewind`)).toEqual([
      expect.objectContaining({
        body: { at_seq: 4, conversation: true, code: false },
      }),
    ]);
    expect(f.client.send).toHaveBeenCalledWith(
      'nA',
      't1',
      expect.objectContaining({ text: '第二件，换个做法' }),
    );
    expect(screen.queryByLabelText('修改这条消息')).toBeNull();
    expect(screen.getByLabelText('消息')).toHaveDisplayValue('');
  });

  it('sends nothing when it cannot go back', async () => {
    const f = await open(two());
    f.reply('GET', options, {
      conversation_ok: true,
      code_ok: false,
      code_reason: '没有留下文件快照',
    });
    f.reply('POST', `${on}/rewind`, new RiftError(409, '任务正在运行'));
    await hold('第二件');
    await button(/^编辑后重试/);
    expect(screen.getByText(/没有留下文件快照/)).toBeOnTheScreen();
    await button('发送');
    expect(screen.getByRole('alert')).toHaveTextContent('任务正在运行');
    expect(f.client.send).not.toHaveBeenCalled();
    expect(screen.getByLabelText('修改这条消息')).toHaveDisplayValue('第二件');
  });

  it('keeps what was written in the box when it went back but could not send', async () => {
    const f = await open(two());
    f.reply('GET', options, { conversation_ok: true, code_ok: true });
    f.reply('POST', `${on}/rewind`, {});
    f.client.send.mockRejectedValue(new RiftError(502, '连不上设备'));
    await hold('第二件');
    await button(/^编辑后重试/);
    await fireEvent.changeText(
      screen.getByLabelText('修改这条消息'),
      '第二件，换个做法',
    );
    await button('发送');
    expect(screen.getByText('连不上设备')).toBeOnTheScreen();
    expect(screen.getByLabelText('消息')).toHaveDisplayValue(
      '第二件，换个做法',
    );
  });

  it('waits for the end of the turn', async () => {
    await open(
      [
        ...turn('第一件', '做完了'),
        ev({ type: 'user_message', text: '第二件', ts: at('10:10:00') }),
      ],
      { status: 'running' },
    );
    await hold('第一件');
    expect(
      screen.getByRole('button', { name: /^回退到这里（任务正在运行/ }),
    ).toBeDisabled();
    expect(
      screen.getByRole('button', { name: /^编辑后重试（任务正在运行/ }),
    ).toBeDisabled();
  });

  it('shows again what was gone back on, but not to go back to', async () => {
    await open([
      ...two(),
      ev({
        type: 'rewound',
        text: '第二件',
        rewind: { to_seq: 4, conversation: true, turns: 1 },
      }),
    ]);
    expect(screen.queryByText('第二件')).toBeNull();
    expect(screen.getByText('已回退 1 轮')).toBeOnTheScreen();
    await fireEvent.press(screen.getByText('显示'));
    await hold('第二件');
    expect(screen.queryByRole('button', { name: /^回退/ })).toBeNull();
    await press('关闭弹窗');
    expect(screen.getAllByLabelText('从这一轮分叉')).toHaveLength(1);
    await fireEvent.press(screen.getByText('收起'));
    expect(screen.queryByText('第二件')).toBeNull();
  });
});

describe('forking', () => {
  it('goes on from a turn in a worktree of its own', async () => {
    const f = await open(turn('第一件', '做完了'));
    f.reply('GET', `${on}/fork-options`, {
      worktree_ok: true,
      default_branch: 'fork/a',
      dirty: true,
    });
    f.reply('POST', `${on}/fork`, task('t9', 'idle'));
    await press('从这一轮分叉');
    await fireEvent.press(
      screen.getByRole('radio', { name: /^新建 worktree/ }),
    );
    await fireEvent.changeText(screen.getByLabelText('新分支名'), 'try/b');
    await button('分叉');
    expect(f.client.run).toHaveBeenLastCalledWith(
      expect.objectContaining({
        body: {
          at_seq: 3,
          client_msg_id: expect.any(String),
          worktree: { branch: 'try/b', carry_changes: true },
        },
      }),
    );
    expect(screen).toHavePathname('/task/nA/t9');
  });

  it('stays in the folder unless told otherwise, and says why it failed', async () => {
    const f = await open(turn('第一件', '做完了'));
    f.reply('GET', `${on}/fork-options`, {
      worktree_ok: false,
      worktree_reason: '不是 git 仓库',
    });
    f.reply('POST', `${on}/fork`, new RiftError(409, '这一轮不能分叉'));
    await press('更多操作');
    await button(/^分叉/);
    expect(screen.getByRole('radio', { name: /不是 git 仓库/ })).toBeDisabled();
    await button('分叉');
    expect(screen.getByRole('alert')).toHaveTextContent('这一轮不能分叉');
    expect(screen).toHavePathname('/task/nA/t1');
  });

  it('is only for Claude Code on the device itself', async () => {
    await open(turn('第一件', '做完了'), { agent: 'agy' });
    expect(screen.queryByLabelText('从这一轮分叉')).toBeNull();
    await press('更多操作');
    expect(
      screen.getByRole('button', { name: /^分叉（只有在这台设备上/ }),
    ).toBeDisabled();
  });
});

describe('what the agent remembers', () => {
  const note = (over: Partial<MemoryNote> = {}): MemoryNote => ({
    id: 'm_1',
    scope: 'user',
    title: '喜欢简短',
    change: 'created',
    version: '1.nA',
    ...over,
  });
  const path = '/v1/devices/nA/v1/memories/m_1/undo';

  it('is shown where it happened, and can be taken back', async () => {
    const f = await open([
      ...turn('以后简短点', '好'),
      ev({ type: 'memory_saved', memory: note() }),
    ]);
    f.reply('POST', path, {});
    expect(screen.getByText('记住了')).toBeOnTheScreen();
    await fireEvent.press(screen.getByLabelText('撤销，喜欢简短'));
    expect(f.sent(`POST ${path}`)).toEqual([
      { version: '1.nA', task_id: 't1' },
    ]);
    await more(
      f,
      ev({ type: 'memory_saved', memory: note({ change: 'undone' }) }),
    );
    expect(screen.getByText('已撤销')).toBeOnTheScreen();
    expect(screen.queryByLabelText('撤销，喜欢简短')).toBeNull();
  });

  it('says why a change cannot be taken back', async () => {
    const f = await open([ev({ type: 'memory_saved', memory: note() })]);
    f.reply(
      'POST',
      path,
      new RiftError(409, '这条记忆刚刚又改过', { error: '这条记忆刚刚又改过' }),
    );
    await fireEvent.press(screen.getByLabelText('撤销，喜欢简短'));
    expect(screen.getByRole('alert')).toHaveTextContent('这条记忆刚刚又改过');
  });
});
