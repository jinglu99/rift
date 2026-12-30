import type { BossHands, Category, CutOff, Task, Todo } from '@shared/types';
import { splitMessage } from '@shared/pasted';
import { router } from 'expo-router';
import { act, fireEvent, screen, within } from 'expo-router/testing-library';
import { Dimensions, StyleSheet } from 'react-native';

import { RiftError } from '@/rift/client';
import { dev, task } from '@/test-utils/fixtures';
import { openApp } from '@/test-utils/open-app';

beforeEach(() => void jest.useFakeTimers());
const usual = Dimensions.get('window');
afterEach(() => {
  jest.useRealTimers();
  Dimensions.set({ window: usual });
});

const TODOS = '/v1/devices/nA/v1/todos';
const boss = (id: string, title: string, category_id: string) =>
  task(id, 'idle', { title, role: 'boss', category_id });
const job = (id: string, status: Task['status'], over: Partial<Task> = {}) =>
  task(id, status, { parent_task_id: 'b1', ...over });
const talk = (id: string, over: Partial<Task> = {}) =>
  task(id, 'idle', { role: 'boss_chat', category_id: 'work', ...over });
const ready: Todo = {
  id: 'l',
  title: '登录不再掉线',
  state: 'doing',
  created_at: '2026-12-26T08:00:00Z',
  updated_at: '2026-12-26T08:00:00Z',
  version: 2,
  column: 'you',
  wait: 'test',
  task_id: 't1',
};

async function begin(tasks: Task[], todos: Todo[] = [], hands?: BossHands[]) {
  const f = await openApp({
    devices: [dev('nA', 'mbp', true), dev('nOff', '客厅电脑', false)],
    url: '/task/nA/b1',
    prep: (f) => {
      f.reply('GET', `${TODOS}?q=&ended=1`, { todos, hands });
      f.reply('GET', '/v1/devices/nA/v1/categories', [
        { id: 'work', name: '工作', ways: { name: '小北' } } as Category,
        { id: 'home', name: '个人', ways: { name: '阿满' } } as Category,
      ]);
    },
  });
  await act(async () => {
    for (const t of [boss('b1', '小北', 'work'), ...tasks])
      f.emit('nA', { kind: 'task', task: t });
  });
  return f;
}
const press = (name: string | RegExp) =>
  fireEvent.press(screen.getByRole('button', { name }));
const open = () => press(/^任务和单独聊/);
const part = (name: string) => within(screen.getByLabelText(name));

describe('the panel of a boss', () => {
  it('says how much waits, and settles it from the list', async () => {
    const f = await begin([job('t1', 'idle'), job('t2', 'running')], [ready]);
    await press('任务和单独聊，1 件等你');
    expect(part('任务').getByText('1 件等你，1 件在做')).toBeOnTheScreen();
    f.client.run.mockRejectedValueOnce(new RiftError(409, '它刚改过'));
    await press('没问题：登录不再掉线');
    expect(screen.getByRole('alert')).toHaveTextContent('它刚改过');

    const done = { ...ready, version: 3, state: 'done', column: 'done' };
    f.reply('PATCH', `${TODOS}/l`, done);
    f.reply('PUT', `${TODOS}/l`, done);
    f.reply('GET', `${TODOS}?q=&ended=1`, { todos: [done] });
    await press('没问题：登录不再掉线');
    expect(part('任务').getByText('1 件在做')).toBeOnTheScreen();
    expect(
      screen.getByRole('button', { name: '刚结束 1 件' }),
    ).toBeOnTheScreen();
  });

  it('shows the last three that are finished, and ends them where they are', async () => {
    const at = (h: number) =>
      new Date(Date.now() - h * 3_600_000).toISOString();
    const jobs = [1, 2, 3, 4].map((i) =>
      job(`t${i}`, 'idle', { active_at: at(i), updated_at: at(i) }),
    );
    const todos = jobs.map((t, i) => ({
      ...ready,
      id: `x${i + 1}`,
      title: `第 ${i + 1} 件`,
      task_id: t.id,
      column: 'now',
      shows: 'finished',
      wait: undefined,
    })) satisfies Todo[];
    const f = await begin(jobs, todos);
    await open();
    const ends = () =>
      screen
        .getAllByRole('button', { name: /^(结束|撤回)：/ })
        .map((b) => b.props.accessibilityLabel);
    expect(ends()).toEqual(['结束：第 1 件', '结束：第 2 件', '结束：第 3 件']);
    f.client.run.mockRejectedValueOnce(new RiftError(502, '连不上「mbp」'));
    await press('结束：第 2 件');
    expect(screen.getByRole('alert')).toHaveTextContent(
      '没能结束：连不上「mbp」',
    );
    const done = {
      ...todos[1],
      version: 3,
      state: 'done',
      column: 'done',
      shows: 'done',
      done_at: at(0),
    } satisfies Todo;
    f.reply('PATCH', `${TODOS}/x2`, done);
    f.reply('GET', `${TODOS}?q=&ended=1`, {
      todos: [todos[0], done, todos[2], todos[3]],
    });
    await press('结束：第 2 件');
    expect(ends()).toEqual(['结束：第 1 件', '撤回：第 2 件', '结束：第 3 件']);
    await press('还有 1 件已完成');
    expect(ends()).toHaveLength(4);
    // On the way back it is with what is over.
    await press('关闭弹窗');
    await open();
    expect(ends()).toEqual(['结束：第 1 件', '结束：第 3 件', '结束：第 4 件']);
    expect(
      screen.getByRole('button', { name: '刚结束 1 件' }),
    ).toBeOnTheScreen();
  });

  it('has what waits for room after what goes on, with nothing to quote yet', async () => {
    const waits: Todo = {
      ...ready,
      id: 'q',
      title: '会员年付',
      state: 'next',
      column: 'next',
      wait: undefined,
      task_id: undefined,
      queue: {
        at: 1,
        queued_at: ready.created_at,
        start: {
          caller: {
            task_id: 'b1',
            title: '小北',
            category_id: 'work',
            agent: 'claude-code',
            mode: 'auto',
          },
          request: { action: 'start', text: '会员页可以买年付' },
        },
      },
    };
    const f = await begin(
      [job('t2', 'running')],
      [waits],
      [
        {
          category_id: 'work',
          limit: 1,
          busy: [{ task_id: 't2', title: 't2' }],
          waiting: 1,
          stops: [{ why: 'spent', agent: 'agy', at: ready.created_at }],
        },
      ],
    );
    await press('任务和单独聊，排队停下了');
    expect(part('任务').getByText('1 / 1 在做，1 件排队')).toBeOnTheScreen();
    expect(
      screen.getByLabelText('排队先停下了：Antigravity 的额度用完'),
    ).toBeOnTheScreen();
    // That is of no matter to this one.
    await press('会员年付，在排队，下一个开始');
    expect(screen).toHavePathname('/thing/nA/q');
    await act(async () => void router.back());
    await press('任务和单独聊，排队停下了');
    expect(screen.queryByRole('button', { name: '引用：会员年付' })).toBeNull();
    f.reply('POST', `${TODOS}/q/queue`, waits);
    await press('更多：会员年付');
    await press('取消排队');
    expect(
      f.client.run.mock.calls
        .map(([r]) => r)
        .filter((r) => r.method === 'POST'),
    ).toMatchObject([{ path: `${TODOS}/q/queue`, body: { move: 'off' } }]);
  });

  it('has what failed or was cut off go on, but only leads to what it asks', async () => {
    const f = await begin([
      job('t1', 'error'),
      job('t2', 'interrupted', {
        cut_off: { id: 'c2', cause: 'sleep', at: '', break: 'night' },
      }),
      job('t3', 'waiting'),
    ]);
    await open();
    await press('继续：任务 t1');
    expect(f.client.send).toHaveBeenCalledTimes(1);
    expect(f.client.send).toHaveBeenCalledWith(
      'nA',
      't1',
      expect.objectContaining({ text: '接着做。' }),
    );
    // Once is enough, until what comes of it is here.
    await press('继续：任务 t1');
    expect(f.client.send).toHaveBeenCalledTimes(1);

    f.client.run.mockResolvedValue({});
    await press('继续：任务 t2');
    expect(f.client.run).toHaveBeenLastCalledWith(
      expect.objectContaining({
        path: '/v1/devices/nA/v1/tasks/t2/continue',
        body: { cut_off_id: 'c2' },
      }),
    );
    await press('去看看：任务 t3');
    expect(screen).toHavePathname('/task/nA/t3');
    expect(f.client.respond).not.toHaveBeenCalled();
  });

  it('can be asked to go on again each time it could not', async () => {
    const cut = (over: Partial<CutOff> = {}) =>
      job('t2', 'interrupted', {
        cut_off: { id: 'c2', cause: 'sleep', at: '', break: 'night', ...over },
      });
    const f = await begin([cut()]);
    const tell = (t: Task) =>
      act(async () => f.emit('nA', { kind: 'task', task: t }));
    const asked = () =>
      f.client.run.mock.calls.filter(([r]) => r.path.endsWith('/t2/continue'))
        .length;
    await open();
    f.client.run.mockResolvedValue({});
    await press('继续：任务 t2');
    await tell(cut({ going: true }));
    expect(part('任务').getAllByText(/正在等网络恢复/)[0]).toBeOnTheScreen();
    await tell(cut({ failed: '还连不上网络' }));
    expect(asked()).toBe(1);
    // It fails in the very same way: nothing about the task is any different.
    await press('再试一次：任务 t2');
    expect(asked()).toBe(2);
    await press('再试一次：任务 t2');
    expect(asked()).toBe(3);
  });

  it('no longer says that it was not heard once it is', async () => {
    const cut = (over: Partial<CutOff> = {}) =>
      job('t2', 'interrupted', {
        cut_off: { id: 'c2', cause: 'sleep', at: '', break: 'night', ...over },
      });
    const f = await begin([cut()]);
    await open();
    f.client.run.mockRejectedValueOnce(new RiftError(502, '设备没有回答'));
    await press('继续：任务 t2');
    expect(screen.getByRole('alert')).toHaveTextContent('设备没有回答');
    await act(async () =>
      f.emit('nA', { kind: 'task', task: cut({ going: true }) }),
    );
    expect(screen.queryByText('设备没有回答')).toBeNull();
    expect(part('任务').getAllByText(/正在等网络恢复/)[0]).toBeOnTheScreen();
  });

  it('has only what is of this boss, and no more what is archived', async () => {
    const f = await begin([
      boss('b2', '阿满', 'home'),
      job('t1', 'running'),
      job('t2', 'running', { parent_task_id: 'b2' }),
      talk('c1', { title: '要不要涨价' }),
      talk('c2', { title: '周末去哪', category_id: 'home' }),
    ]);
    await open();
    expect(part('任务').getByText('任务 t1')).toBeOnTheScreen();
    expect(part('任务').queryByText('任务 t2')).toBeNull();
    expect(part('单独聊').getByText('要不要涨价')).toBeOnTheScreen();
    expect(part('单独聊').queryByText('周末去哪')).toBeNull();
    await act(async () =>
      f.emit('nA', {
        kind: 'task',
        task: job('t1', 'idle', { archived: true }),
      }),
    );
    expect(part('任务').getByText(/^没有派出去的事/)).toBeOnTheScreen();
  });

  it('says how much of a talk is unread once it was opened', async () => {
    await begin([
      talk('c1', {
        title: '要不要涨价',
        unread: 2,
        seen_at: new Date().toISOString(),
      }),
    ]);
    await open();
    expect(part('单独聊').getByLabelText('2 条没看过')).toBeOnTheScreen();
  });

  const window = (height: number, fontScale = 1) =>
    act(async () =>
      Dimensions.set({ window: { width: 390, height, scale: 2, fontScale } }),
    );
  type Host = NonNullable<ReturnType<typeof screen.getByText>['parent']>;
  const around = (text: string, is: (at: Host) => boolean) => {
    let at = screen.getByText(text).parent;
    while (at && !is(at)) at = at.parent;
    return at;
  };
  // What scrolls along with it, if anything does.
  const along = (text: string) => {
    const at = around(text, (x) => x.type === 'RCTScrollView');
    return at && within(at);
  };
  const many = Array.from({ length: 14 }, (_, i) => job(`t${i}`, 'running'));

  it('scrolls the work and the talks each by itself', async () => {
    await window(844);
    await begin([...many, talk('c1')]);
    await open();
    expect(along('任务 t0')!.getByText('任务 t13')).toBeOnTheScreen();
    expect(along('任务 t0')!.queryByText('任务 c1')).toBeNull();
    expect(along('任务 c1')!.queryByText('任务 t0')).toBeNull();
    // The heads stay where they are.
    expect(along('单独聊')).toBeNull();
    // On a phone there is nothing to drag.
    expect(screen.queryByLabelText(/^调整/)).toBeNull();
  });

  it.each([
    ['on its side', 390, 1],
    ['with very large letters', 460, 2],
  ])('scrolls as one where it is too low %s', async (_, height, scale) => {
    await window(height, scale);
    await begin([...many, talk('c1'), talk('c2')]);
    await open();
    expect(along('任务 t0')!.getByText('任务 c1')).toBeOnTheScreen();
    expect(along('单独聊')!.getByText('任务 t0')).toBeOnTheScreen();
  });

  it('shows more talks where the work leaves room for them', async () => {
    await window(844);
    const talks = Array.from({ length: 9 }, (_, i) => talk(`c${i}`));
    await begin([job('t1', 'running'), ...talks]);
    await open();
    // Nothing is known of the work yet.
    expect(
      screen.getByRole('button', { name: '更早的 5 段' }),
    ).toBeOnTheScreen();
    await fireEvent(around('任务 t1', (x) => !!x.props.onLayout)!, 'layout', {
      nativeEvent: { layout: { x: 0, y: 0, width: 350, height: 61 } },
    });
    expect(screen.queryByRole('button', { name: /^更早的/ })).toBeNull();
    expect(part('单独聊').getByText('任务 c8')).toBeOnTheScreen();
  });

  it('puts talks there is no room for behind a line', async () => {
    await window(844);
    const at = new Date(Date.now() - 9 * 86_400_000).toISOString();
    await begin([
      ...many,
      ...[1, 2, 3, 4, 5, 6].map((i) => talk(`c${i}`)),
      talk('old', { title: '很久以前', updated_at: at, active_at: at }),
    ]);
    await open();
    expect(screen.queryByText('很久以前')).toBeNull();
    await press('更早的 3 段');
    await press(/^很久以前，9 天前/);
    expect(screen).toHavePathname('/task/nA/old');
  });

  it('says what will be there while there is nothing', async () => {
    await begin([]);
    await press('任务和单独聊');
    expect(part('任务').getByText(/^没有派出去的事/)).toBeOnTheScreen();
    expect(part('单独聊').getByText(/就在这里另开一段/)).toBeOnTheScreen();
  });

  const strip = () => screen.queryByLabelText('要发送的引用');
  const quotes = (f: Awaited<ReturnType<typeof begin>>) => {
    const [, id, req] = f.client.send.mock.lastCall as unknown as [
      string,
      string,
      { text: string },
    ];
    return { id, ...splitMessage(req.text) };
  };

  it('has a message be about a task, keeps what was typed, and takes it back on a second tap', async () => {
    const f = await begin([job('t1', 'idle'), job('t2', 'running')], [ready]);
    const box = screen.getByLabelText('消息');
    await fireEvent.changeText(box, '提示再明显一点');
    await open();
    await press('引用：登录不再掉线');
    // The list is gone, and the message goes on.
    expect(screen.queryByLabelText('单独聊')).toBeNull();
    expect(within(strip()!).getByText('任务「登录不再掉线」')).toBeTruthy();
    expect(within(strip()!).getByText('等你看')).toBeTruthy();
    expect(box.props.value).toBe('提示再明显一点');

    await open();
    const it = screen.getByRole('button', { name: '引用：登录不再掉线' });
    expect(it).toBeSelected();
    await fireEvent.press(it);
    expect(strip()).toBeNull();
    await fireEvent.press(it);
    await press('发送');
    expect(quotes(f)).toMatchObject({
      id: 'b1',
      text: '提示再明显一点',
      quotes: [
        {
          kind: 'work',
          task: 't1',
          chat: '登录不再掉线',
          text: '[登录不再掉线](rift-task:t1)\n等用户看',
        },
      ],
    });
    expect(strip()).toBeNull();
  });

  it('takes no more than three, and says so where the message is written', async () => {
    await begin([1, 2, 3, 4].map((i) => job(`t${i}`, 'running')));
    for (const i of [1, 2, 3, 4]) {
      await open();
      await press(`引用：任务 t${i}`);
    }
    expect(screen.getByText(/最多引用 3 条/)).toBeOnTheScreen();
    expect(within(strip()!).queryByText('任务「任务 t4」')).toBeNull();
  });

  it('says how it stands when the message goes, not when it was picked', async () => {
    const f = await begin([job('t1', 'running')]);
    await open();
    await press('引用：任务 t1');
    await act(async () =>
      f.emit('nA', { kind: 'task', task: job('t1', 'error') }),
    );
    await fireEvent.changeText(screen.getByLabelText('消息'), '怎么了');
    await press('发送');
    expect(quotes(f).quotes?.[0].text).toContain('出错了');
  });

  it('quotes no talk, and nothing while the device of the boss is away', async () => {
    const f = await begin([job('t1', 'running'), talk('c1')]);
    await open();
    expect(screen.queryByRole('button', { name: '引用：任务 c1' })).toBeNull();
    await f.setDevices([
      dev('nA', 'mbp', false),
      dev('nOff', '客厅电脑', false),
    ]);
    expect(
      screen.getByRole('button', { name: '引用：任务 t1' }),
    ).toBeDisabled();
  });

  const about = (id: string) => ({
    task_id: 'b1',
    seq: 1,
    ts: '2026-12-30T06:00:00Z',
    type: 'user_message' as const,
    text: `先上\n\n<quoted_message by="任务板" at="2026-12-30T14:00+08:00" chat="付款页改版" kind="work" note="n" task="${id}">\n[付款页改版](rift-task:${id})\n等用户看\n少了两步\n</quoted_message>`,
  });
  it('leads from a message to the task it is about, or shows what was kept of it', async () => {
    const f = await begin([job('t1', 'idle')]);
    await act(async () =>
      f.emit('nA', { kind: 'event', event: about('gone') }),
    );
    const card = () => screen.getByLabelText(/^引用，任务「付款页改版」/);
    expect(screen.getByText('等你看 · 少了两步')).toBeOnTheScreen();
    expect(screen.queryByText(/rift-task/)).toBeNull();
    // Under each other they would grow as high as the conversation on Android.
    expect(StyleSheet.flatten(card().props.style).flexGrow).toBeUndefined();
    await fireEvent.press(card());
    // A device is away that may have it.
    expect(
      screen.getByText(/^「客厅电脑」现在离线，看不到这个任务/),
    ).toBeOnTheScreen();
    await press('关闭弹窗');
    await act(async () =>
      f.emit('nA', { kind: 'event', event: { ...about('t1'), seq: 2 } }),
    );
    await fireEvent.press(
      screen.getAllByLabelText(/^引用，任务「付款页改版」/)[1],
    );
    expect(screen).toHavePathname('/task/nA/t1');
  });

  const box = () => screen.getByLabelText('消息');
  const type = (text: string) => fireEvent.changeText(box(), text);
  const list = () => screen.queryByLabelText('引用任务');

  it('finds a task with an "@", and leaves its name in the sentence', async () => {
    const f = await begin(
      [job('t1', 'idle'), job('t2', 'running'), job('t3', 'waiting')],
      [ready],
    );
    await type('先上');
    expect(list()).toBeNull();
    await type('先上@');
    // What waits for the user comes first.
    expect(
      within(list()!)
        .getAllByRole('button')
        .map((b) => b.props.accessibilityLabel.split('，')[0]),
    ).toEqual(['任务 t3', '登录不再掉线', '任务 t2']);
    // The letters of a word that is not chosen yet move nothing.
    await type('先上@denglu');
    expect(within(list()!).getAllByRole('button')).toHaveLength(3);
    await type('先上@登录');
    expect(within(list()!).getAllByRole('button')).toHaveLength(1);
    await press(/^登录不再掉线，/);
    expect(list()).toBeNull();
    expect(box().props.value).toBe('先上「登录不再掉线」');
    expect(within(strip()!).getByText('任务「登录不再掉线」')).toBeTruthy();
    // With the list there, the quotes take one line.
    await type('先上「登录不再掉线」@');
    expect(screen.getByText('已引用 1 条，最多 3 条')).toBeOnTheScreen();
    await type('先上「登录不再掉线」吧');
    await press('发送');
    const { text, quotes: said } = quotes(f);
    expect(text).toBe('先上「登录不再掉线」吧');
    expect(said).toHaveLength(1);
  });

  it('says that there is none, and which device may have one', async () => {
    await begin([job('t1', 'running')]);
    await type('开@发票');
    // Pasted at once, it is no "@" that was typed.
    expect(list()).toBeNull();
    await type('开');
    await type('开@');
    await type('开@发票');
    expect(within(list()!).getByText(/^没有找到叫「发票」/)).toBeTruthy();
    expect(within(list()!).getByText(/「客厅电脑」现在离线/)).toBeTruthy();
    await type('开@发票 ');
    expect(list()).toBeNull();
  });

  it('does not send names alone, and opens nothing in an address', async () => {
    await begin([job('t1', 'running')]);
    await type('wang');
    await type('wang@');
    expect(list()).toBeNull();
    await type('');
    await type('@');
    await press(/^任务 t1，/);
    expect(screen.queryByRole('button', { name: '发送' })).toBeNull();
    expect(screen.getByText(/^再写一句/)).toBeOnTheScreen();
    await type('「任务 t1」怎么样了');
    expect(screen.getByRole('button', { name: '发送' })).toBeOnTheScreen();
  });

  it('has the list behind the plus as well, only for a boss', async () => {
    await begin([job('t1', 'running')]);
    await type('看看');
    await press('附件和设置');
    await press(/^引用任务/);
    expect(box().props.value).toBe('看看@');
    await press(/^任务 t1，/);
    expect(box().props.value).toBe('看看「任务 t1」');
    await open();
    await press(/^任务 t1，/);
    await type('看@');
    expect(list()).toBeNull();
    await press('附件和设置');
    expect(screen.queryByRole('button', { name: /^引用任务/ })).toBeNull();
  });
});
