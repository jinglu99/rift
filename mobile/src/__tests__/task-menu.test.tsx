import AsyncStorage from '@react-native-async-storage/async-storage';
import type { DeleteTaskResponse, Task, WorktreeStatus } from '@shared/types';
import { act, fireEvent, screen } from 'expo-router/testing-library';

import { RiftError } from '@/rift/client';
import { dev, task } from '@/test-utils/fixtures';
import {
  enter,
  later,
  listed,
  openInW,
  overview,
  wait,
} from '@/test-utils/open-app';

type App = Awaited<ReturnType<typeof openInW>>;

const tell = (f: App, device: string, ...tasks: Task[]) =>
  act(async () => {
    for (const task of tasks) f.emit(device, { kind: 'task', task });
  });
const tap = (name: string) =>
  fireEvent.press(screen.getByRole('button', { name }));
const press = async (name: string) => {
  await wait();
  await tap(name);
};
const longPress = (title: string) =>
  fireEvent(screen.getByText(title), 'longPress');
const pick = async (title: string, item: string) => {
  await longPress(title);
  await press(item);
};
const only = async (name: string) => {
  await fireEvent.press(screen.getByLabelText(/^只看一台设备：/));
  await fireEvent.press(screen.getByRole('radio', { name }));
};
const items = (title: string) =>
  screen.getByLabelText(`${title} 的操作`) &&
  screen
    .getAllByRole('button')
    .filter((b) =>
      /^(置顶|取消置顶|重命名|归档|取消归档|删除)(（.+）)?$/.test(
        String(b.props.accessibilityLabel),
      ),
    )
    .map(
      (b) =>
        `${b.props.accessibilityLabel}${b.props.accessibilityState?.disabled ? ' ×' : ''}`,
    );

const chat = (id: string, over: Partial<Task> = {}) =>
  task(id, 'idle', { chat: true, workdir: `/u/Rift/对话/${id}`, ...over });
const chats = { key: 'chats', task: '' };
const inWorktree = (id: string) =>
  task(id, 'idle', { workdir: `/w/.rift/${id}`, worktree_of: '/w' });
const running = new RiftError(409, '后台还有命令在运行', {
  error: '后台还有命令在运行',
  code: 'background_running',
});

beforeEach(() => void jest.useFakeTimers());
afterEach(() => void jest.useRealTimers());

describe('the menu', () => {
  it('offers what can be done with a task now, and says why not', async () => {
    const f = await openInW();
    await tell(
      f,
      'nA',
      task('t1', 'idle'),
      task('t2', 'running'),
      task('t3', 'idle', { created_by: 'u2', created_by_name: '小陈' }),
    );
    await longPress('任务 t1');
    expect(items('任务 t1')).toEqual(['置顶', '重命名', '归档', '删除']);
    await press('关闭弹窗');
    await longPress('任务 t2');
    expect(items('任务 t2')).toEqual([
      '置顶',
      '重命名',
      '归档（正在运行，不能归档） ×',
      '删除（正在运行，不能删除） ×',
    ]);
    expect(screen.getByText('正在运行，不能归档')).toBeOnTheScreen();
    expect(screen.getByText('正在运行，不能删除')).toBeOnTheScreen();
    await press('删除（正在运行，不能删除）');
    expect(items('任务 t2')).toHaveLength(4);
    await press('关闭弹窗');
    // Pins are the creator's own.
    await longPress('任务 t3');
    expect(items('任务 t3')).toEqual(['重命名', '归档', '删除']);
  });

  it('offers nothing while the device is offline, also when that happens meanwhile', async () => {
    const f = await openInW();
    await tell(f, 'nA', task('t1', 'idle'));
    await longPress('任务 t1');
    await f.setDevices([dev('nA', 'mbp', false)]);
    expect(items('任务 t1')).toEqual([
      '置顶 ×',
      '重命名 ×',
      '归档 ×',
      '删除 ×',
    ]);
    expect(screen.getByText('设备离线，现在不能操作')).toBeOnTheScreen();
  });
});

it('goes by what the task is doing now, not when the menu was opened', async () => {
  const f = await openInW();
  await tell(f, 'nA', task('t1', 'idle'));
  await longPress('任务 t1');
  await tell(f, 'nA', task('t1', 'running'));
  expect(items('任务 t1')).toEqual([
    '置顶',
    '重命名',
    '归档（正在运行，不能归档） ×',
    '删除（正在运行，不能删除） ×',
  ]);
});

describe('pinning', () => {
  it('pins and unpins', async () => {
    const f = await openInW();
    await tell(f, 'nA', task('t1', 'idle'));
    await pick('任务 t1', '置顶');
    expect(f.client.setPinned).toHaveBeenLastCalledWith('nA', 't1', true);
    expect(screen.queryByLabelText('任务 t1 的操作')).toBeNull();

    await tell(
      f,
      'nA',
      task('t1', 'idle', {
        updated_at: '2026-12-01T00:00:00Z',
        pinned_at: '2026-12-22T00:00:00Z',
      }),
    );
    await overview();
    expect(listed()).toEqual(['# 最近', '任务 t1', '# 项目', '> w，1 个任务']);
    await enter('w');
    await pick('任务 t1', '取消置顶');
    expect(f.client.setPinned).toHaveBeenLastCalledWith('nA', 't1', false);
  });

  it('says that a device has too old a Rift, not that the task is missing', async () => {
    const f = await openInW();
    f.client.setPinned
      .mockRejectedValueOnce(new RiftError(404, '404 page not found'))
      .mockRejectedValueOnce(
        new RiftError(404, '找不到这个任务', { error: '找不到这个任务' }),
      );
    await tell(f, 'nA', task('t1', 'idle'));
    await pick('任务 t1', '置顶');
    expect(screen.getByRole('alert')).toHaveTextContent(
      '这台设备的 Rift 版本太旧，更新后才能用',
    );
    await press('置顶');
    expect(screen.getByRole('alert')).toHaveTextContent('找不到这个任务');
  });
});

describe('renaming', () => {
  it('renames a task', async () => {
    const f = await openInW();
    await tell(f, 'nA', task('t1', 'idle'));
    await pick('任务 t1', '重命名');
    const input = screen.getByLabelText('任务名称');
    expect(input).toHaveDisplayValue('任务 t1');

    await fireEvent.changeText(input, '   ');
    await press('保存');
    expect(screen.getByText('任务名称不能为空')).toBeOnTheScreen();
    await fireEvent.changeText(input, '长'.repeat(101));
    await press('保存');
    expect(screen.getByText('任务名称最长 100 个字')).toBeOnTheScreen();
    expect(f.client.setTitle).not.toHaveBeenCalled();

    await fireEvent.changeText(input, '  修登录  ');
    await press('保存');
    expect(f.client.setTitle).toHaveBeenCalledWith('nA', 't1', '修登录');
    expect(screen.queryByLabelText('任务名称')).toBeNull();
  });

  it('keeps what was typed, with the reason, when it fails', async () => {
    const f = await openInW();
    f.client.setTitle.mockRejectedValueOnce(
      new RiftError(403, '你没有这个任务的权限'),
    );
    await tell(f, 'nA', task('t1', 'idle'));
    await pick('任务 t1', '重命名');
    await fireEvent.changeText(screen.getByLabelText('任务名称'), '修登录');
    await press('保存');
    expect(screen.getByText('你没有这个任务的权限')).toBeOnTheScreen();
    expect(screen.getByLabelText('任务名称')).toHaveDisplayValue('修登录');
    await press('取消');
    expect(screen.queryByLabelText('任务名称')).toBeNull();
  });
});

describe('archiving', () => {
  it('archives a task of a project at once: nothing is lost', async () => {
    const f = await openInW();
    await tell(f, 'nA', task('t1', 'idle'));
    await pick('任务 t1', '归档');
    expect(f.client.archive).toHaveBeenCalledWith('nA', 't1', false);
    expect(screen.queryByLabelText('任务 t1 的操作')).toBeNull();
  });

  it('asks whether a worktree goes too, and says what is lost', async () => {
    const f = await openInW();
    const reply = later<WorktreeStatus>();
    f.client.worktreeStatus.mockReturnValueOnce(reply.answer);
    await tell(f, 'nA', inWorktree('t1'));
    await pick('任务 t1', '归档');
    const also = () =>
      screen.getByRole('switch', { name: '同时删除 worktree 目录' });
    expect(also()).toBeDisabled();
    expect(screen.getByText('正在检查这个目录…')).toBeOnTheScreen();
    expect(screen.getByText('/w/.rift/t1')).toBeOnTheScreen();
    await reply.done({
      exists: true,
      has_changes: true,
      branch: 'fix/a',
      branch_merged: false,
    });
    expect(
      screen.getByText(
        '里面有未提交的改动，删除后找不回。分支 fix/a 还没合并，会保留。',
      ),
    ).toBeOnTheScreen();
    expect(also()).not.toBeChecked();
    await fireEvent.press(also());
    await press('归档');
    expect(f.client.archive).toHaveBeenCalledWith('nA', 't1', true);
  });

  it('leaves the worktree unless it is asked for', async () => {
    const f = await openInW();
    await tell(f, 'nA', inWorktree('t1'));
    await pick('任务 t1', '归档');
    await press('归档');
    expect(f.client.archive).toHaveBeenCalledWith('nA', 't1', false);
  });

  it('archives a chat, whose folder goes, only after confirming', async () => {
    const f = await openInW({ group: chats });
    await tell(f, 'nA', chat('c1'));
    await pick('任务 c1', '归档');
    expect(
      screen.getByText(
        '归档会删除这个对话的文件夹（/u/Rift/对话/c1），Agent 做出来的文件会一起删掉。归档后只能查看聊天记录，不能再发消息。',
      ),
    ).toBeOnTheScreen();
    await press('取消');
    expect(f.client.archive).not.toHaveBeenCalled();

    await pick('任务 c1', '归档');
    await press('归档并删除');
    expect(f.client.archive).toHaveBeenCalledWith('nA', 'c1', false);
    expect(screen.queryByText(/归档会删除/)).toBeNull();
  });

  it('says that a folder stays when another chat uses it', async () => {
    const f = await openInW({ group: chats });
    await tell(f, 'nA', chat('c1'), chat('c2', { workdir: '/u/Rift/对话/c1' }));
    await pick('任务 c1', '归档');
    expect(screen.getByText(/文件夹会保留/)).toBeOnTheScreen();
    await press('归档');
    expect(f.client.archive).toHaveBeenCalledWith('nA', 'c1', false);
  });

  it('keeps the question open with the reason when the device refuses', async () => {
    const f = await openInW({ group: chats });
    f.client.archive.mockRejectedValueOnce(
      new RiftError(409, '任务正在运行，不能归档'),
    );
    await tell(f, 'nA', chat('c1'));
    await pick('任务 c1', '归档');
    await press('归档并删除');
    expect(screen.getByRole('alert')).toHaveTextContent(
      '任务正在运行，不能归档',
    );
    await press('归档并删除');
    expect(screen.queryByRole('alert')).toBeNull();
  });
});

describe('deleting', () => {
  it('asks first, says what is lost, and deletes', async () => {
    const f = await openInW();
    await tell(f, 'nA', task('t1', 'idle'));
    await pick('任务 t1', '删除');
    expect(screen.getByText('删除「任务 t1」？')).toBeOnTheScreen();
    expect(
      screen.getByText(
        '聊天记录和附件会从 Rift 里删掉，不能恢复。项目里的文件不受影响。',
      ),
    ).toBeOnTheScreen();
    await press('取消');
    expect(f.client.deleteTask).not.toHaveBeenCalled();

    await pick('任务 t1', '删除');
    await press('删除');
    expect(f.client.deleteTask).toHaveBeenCalledWith('nA', 't1', {
      stopBackground: false,
    });
    expect(screen.queryByText('删除「任务 t1」？')).toBeNull();
    await act(async () => f.emit('nA', { kind: 'removed', task_id: 't1' }));
    expect(screen.queryByText('任务 t1')).toBeNull();
  });

  it('names the files that go with a chat', async () => {
    const f = await openInW();
    await tell(f, 'nA', chat('c1'));
    await enter('对话');
    await pick('任务 c1', '删除');
    expect(f.client.worktreeStatus).not.toHaveBeenCalled();
    expect(
      screen.getByText(
        '这个对话的文件夹，和 Agent 在里面做出来的文件，也会一起删掉。',
      ),
    ).toBeOnTheScreen();
    expect(screen.getByText('/u/Rift/对话/c1')).toBeOnTheScreen();
  });

  it('deletes the worktree as it was when the user agreed, also when it has to ask again', async () => {
    const f = await openInW();
    f.client.deleteTask.mockRejectedValueOnce(running);
    await tell(f, 'nA', inWorktree('t1'));
    await pick('任务 t1', '删除');
    await fireEvent.press(screen.getByRole('switch'));
    await press('删除');
    await press('停掉并删除');
    // Nothing was uncommitted then; what is by now is not to be lost.
    expect(f.client.deleteTask.mock.calls.map((c) => c[2])).toEqual([
      { worktree: true, keepDirty: true, stopBackground: false },
      { worktree: true, keepDirty: true, stopBackground: true },
    ]);
  });

  it.each<[string, Partial<WorktreeStatus> | RiftError, string]>([
    ['is gone', { exists: false }, 'worktree 目录已经不在了。'],
    [
      'is in use elsewhere',
      { blocker: '任务「重构」也在用这个 worktree' },
      '任务「重构」也在用这个 worktree',
    ],
    [
      'is on somebody else’s device',
      new RiftError(403, '只有设备主人能删除 worktree'),
      '目录会留着：只有设备主人能删除 worktree',
    ],
  ])(
    'cannot delete a worktree that %s, and says so',
    async (_, status, says) => {
      const f = await openInW();
      if (status instanceof RiftError)
        f.client.worktreeStatus.mockRejectedValue(status);
      else
        f.client.worktreeStatus.mockResolvedValue({
          exists: true,
          has_changes: false,
          branch_merged: false,
          ...status,
        });
      await tell(f, 'nA', inWorktree('t1'));
      for (const verb of ['归档', '删除']) {
        await pick('任务 t1', verb);
        expect(screen.getByText(says)).toBeOnTheScreen();
        const also = screen.queryByRole('switch');
        if (also) expect(also).toBeDisabled();
        expect(screen.getByText('/w/.rift/t1')).toBeOnTheScreen();
        await press('取消');
      }
    },
  );

  it('says whose task it is', async () => {
    const f = await openInW();
    await tell(
      f,
      'nA',
      task('t1', 'idle', { created_by: 'u2', created_by_name: '小陈' }),
    );
    await pick('任务 t1', '删除');
    expect(screen.getByText('这是小陈在这台设备上建的。')).toBeOnTheScreen();
  });

  it('takes no second tap of a double tap for an answer', async () => {
    const f = await openInW();
    f.client.deleteTask.mockRejectedValueOnce(running);
    await tell(f, 'nA', task('t1', 'idle'), chat('c1'));
    await pick('任务 t1', '删除');
    await tap('删除');
    expect(f.client.deleteTask).not.toHaveBeenCalled();
    await press('删除');
    expect(f.client.deleteTask).toHaveBeenCalledTimes(1);
    await tap('停掉并删除');
    expect(f.client.deleteTask).toHaveBeenCalledTimes(1);
    await press('停掉并删除');
    expect(f.client.deleteTask).toHaveBeenCalledTimes(2);

    await enter('对话');
    await pick('任务 c1', '归档');
    await tap('归档并删除');
    expect(f.client.archive).not.toHaveBeenCalled();
  });

  it('asks again before it stops what runs in the background', async () => {
    const f = await openInW();
    f.client.deleteTask.mockRejectedValueOnce(running);
    await tell(f, 'nA', task('t1', 'idle'));
    await pick('任务 t1', '删除');
    await press('删除');
    expect(screen.getByText('后台还有命令在运行')).toBeOnTheScreen();
    expect(screen.queryByRole('alert')).toBeNull();
    await press('停掉并删除');
    expect(f.client.deleteTask).toHaveBeenLastCalledWith('nA', 't1', {
      stopBackground: true,
    });
    expect(screen.queryByText('后台还有命令在运行')).toBeNull();
  });

  it('says which folder is left and why', async () => {
    const f = await openInW({ group: chats });
    f.client.deleteTask.mockResolvedValueOnce({
      chat_folder: { state: 'failed', reason: '没有权限' },
    });
    await tell(f, 'nA', chat('c1'));
    await pick('任务 c1', '删除');
    await press('删除');
    expect(screen.getByRole('alert')).toHaveTextContent(
      '「任务 c1」删掉了，但它的文件夹 /u/Rift/对话/c1 没删掉：没有权限',
    );
    await press('知道了');
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('cannot be asked twice, and closing the question does not stop it', async () => {
    const f = await openInW();
    const reply = later<DeleteTaskResponse>();
    f.client.deleteTask.mockReturnValueOnce(reply.answer);
    await tell(f, 'nA', task('t1', 'idle'), task('t2', 'idle'));
    await pick('任务 t1', '删除');
    await press('删除');
    expect(screen.getByRole('button', { name: '正在删除…' })).toBeDisabled();
    await fireEvent.press(
      screen.getAllByRole('button', { name: '关闭' }).at(-1)!,
    );
    expect(screen.queryByText('删除「任务 t1」？')).toBeNull();

    // What comes of it waits until the other question is dealt with.
    await pick('任务 t2', '删除');
    await reply.fail(new RiftError(500, '磁盘满了'));
    expect(screen.getByText('删除「任务 t2」？')).toBeOnTheScreen();
    expect(screen.queryByText(/磁盘满了/)).toBeNull();
    await press('取消');
    expect(screen.getByRole('alert')).toHaveTextContent(
      '没能删除「任务 t1」：磁盘满了',
    );
    // Not read yet: the second tap on what was there before.
    await tap('知道了');
    expect(screen.getByRole('alert')).toBeOnTheScreen();
    await press('知道了');
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('keeps to one question at a time from one page to the next', async () => {
    const f = await openInW();
    const reply = later<DeleteTaskResponse>();
    f.client.deleteTask.mockReturnValueOnce(reply.answer);
    await tell(
      f,
      'nA',
      task('t1', 'idle'),
      task('t2', 'idle', { archived: true }),
    );
    await pick('任务 t1', '删除');
    await press('删除');
    await fireEvent.press(
      screen.getAllByRole('button', { name: '关闭' }).at(-1)!,
    );
    await overview();
    await fireEvent.press(screen.getByRole('link', { name: '已归档，1 个' }));
    await pick('任务 t2', '删除');
    await reply.fail(new RiftError(500, '磁盘满了'));
    // Also not over the page below: a sheet covers all of them.
    expect(
      screen.queryByText(/磁盘满了/, { includeHiddenElements: true }),
    ).toBeNull();
    await press('取消');
    expect(screen.getByRole('alert')).toHaveTextContent(
      '没能删除「任务 t1」：磁盘满了',
    );
  });

  it('says that a device has too old a Rift', async () => {
    const f = await openInW();
    f.client.deleteTask.mockRejectedValueOnce(
      new RiftError(405, 'Method Not Allowed'),
    );
    await tell(f, 'nA', task('t1', 'idle'));
    await pick('任务 t1', '删除');
    await press('删除');
    expect(screen.getByRole('alert')).toHaveTextContent(
      '这台设备的 Rift 版本太旧，更新后才能用',
    );
  });
});

describe('the archive', () => {
  const both = [dev('nA', 'mbp', true), dev('nB', 'box', true)];

  it('is a page of its own, reached from the end of the list', async () => {
    const f = await openInW({ devices: both });
    await tell(
      f,
      'nA',
      task('t1', 'idle'),
      task('t2', 'idle', { archived: true, pinned_at: '2026-12-22T00:00:00Z' }),
    );
    await tell(f, 'nB', chat('c1', { archived: true }));
    await overview();
    expect(listed()).toEqual([
      '# 最近',
      '任务 t1',
      '# 项目',
      '> w，mbp，1 个任务',
    ]);
    await fireEvent.press(screen.getByRole('link', { name: '已归档，2 个' }));
    expect(screen).toHavePathname('/archived');
    expect(listed()).toEqual(['# 对话，box', '任务 c1', '# w，mbp', '任务 t2']);
    expect(screen.queryByRole('link', { name: /已归档/ })).toBeNull();
    await press('返回');
    expect(screen).toHavePathname('/');
  });

  it('opens with the one device that was picked', async () => {
    const f = await openInW({ devices: both });
    await tell(f, 'nA', task('t2', 'idle', { archived: true }));
    await tell(f, 'nB', task('t3', 'idle', { archived: true }));
    await only('mbp');
    await fireEvent.press(screen.getByRole('link', { name: '已归档，1 个' }));
    expect(screen).toHavePathnameWithParams('/archived?device=nA');
    expect(listed()).toEqual(['# w', '任务 t2']);
    await only('全部设备');
    expect(listed()).toEqual(['# w，2 台设备', '任务 t2', '任务 t3']);
  });

  it('brings a task back, and deletes; a chat has lost its folder for good', async () => {
    const f = await openInW({ url: '/archived' });
    await tell(
      f,
      'nA',
      task('t1', 'idle', { archived: true }),
      chat('c1', { archived: true }),
    );
    await longPress('任务 c1');
    expect(items('任务 c1')).toEqual(['重命名', '删除']);
    await press('删除');
    expect(
      screen.getByText('聊天记录和附件会从 Rift 里删掉，不能恢复。'),
    ).toBeOnTheScreen();
    await press('取消');

    await longPress('任务 t1');
    expect(items('任务 t1')).toEqual(['重命名', '取消归档', '删除']);
    await press('取消归档');
    expect(f.client.unarchive).toHaveBeenCalledWith('nA', 't1');
    await tell(f, 'nA', task('t1', 'idle'));
    expect(listed()).toEqual(['# 对话', '任务 c1']);
  });

  it('says so when it is empty', async () => {
    await openInW({ url: '/archived' });
    expect(screen.getByText('没有已归档的任务。')).toBeOnTheScreen();
  });
});

it('says on an open task’s page that it was deleted, and leads back', async () => {
  const f = await openInW();
  await tell(f, 'nA', task('t1', 'idle'), task('t2', 'idle'));
  await fireEvent.press(screen.getByText('任务 t1'));
  expect(screen).toHavePathname('/task/nA/t1');
  await act(async () => f.emit('nA', { kind: 'removed', task_id: 't1' }));
  expect(screen.getByText('这个任务已经删除。')).toBeOnTheScreen();
  await press('返回');
  expect(listed()).toEqual(['# w', '任务 t2']);
});

describe('where a task works', () => {
  it('is a step from the list, and its files another', async () => {
    const f = await openInW();
    await tell(f, 'nA', inWorktree('t1'));
    await longPress('任务 t1');
    expect(screen.getByText('w · mbp · 单独的文件夹')).toBeOnTheScreen();
    await press('在哪里做');
    expect(screen.getByText('/w/.rift/t1')).toBeOnTheScreen();
    expect(screen.getByText(/合并后才进 w。$/)).toBeOnTheScreen();
    await press('看文件');
    expect(screen).toHavePathnameWithParams('/task/nA/t1?panel=files');
  });

  it('can be read and copied while its device is away, and not opened', async () => {
    const f = await openInW();
    await tell(f, 'nA', inWorktree('t1'));
    await f.setDevices([dev('nA', 'mbp', false)]);
    await longPress('任务 t1');
    await press('在哪里做');
    expect(screen.getByText('/w/.rift/t1')).toBeOnTheScreen();
    expect(screen.getByRole('button', { name: '复制路径' })).toBeEnabled();
    expect(
      screen.getByRole('button', {
        name: '看文件（设备离线，连上后才能看）',
      }),
    ).toBeDisabled();
    expect(
      screen.getByRole('button', {
        name: '打开终端（设备离线，连上后才能用）',
      }),
    ).toBeDisabled();
  });

  it('is not said of a boss, which works in no project', async () => {
    await AsyncStorage.setItem('rift.tasklist.page', '"bosses"');
    const f = await openInW({ group: undefined });
    await tell(
      f,
      'nA',
      task('b1', 'idle', { title: '小北', role: 'boss', category_id: 'work' }),
    );
    await wait();
    await fireEvent(screen.getByRole('button', { name: /^小北/ }), 'longPress');
    await wait();
    expect(screen.getByRole('button', { name: '重命名' })).toBeOnTheScreen();
    expect(screen.queryByRole('button', { name: '在哪里做' })).toBeNull();
  });
});

describe('on the task’s own page', () => {
  const onPage = async (t: Task) => {
    const f = await openInW();
    await tell(f, 'nA', t);
    await fireEvent.press(screen.getByText(t.title));
    return f;
  };

  it('is in one drawer with what can be seen beside the task', async () => {
    const f = await onPage(task('t1', 'idle'));
    expect(screen.queryByLabelText('任务的工具')).toBeNull();
    await press('更多操作');
    expect(items('任务 t1')).toEqual(['置顶', '重命名', '归档', '删除']);
    expect(screen.getByRole('button', { name: '看改动' })).toBeOnTheScreen();
    expect(screen.getByText('mbp · w · 项目主文件夹')).toBeOnTheScreen();
    await press('置顶');
    expect(f.client.setPinned).toHaveBeenLastCalledWith('nA', 't1', true);
    expect(screen.queryByLabelText('任务 t1 的操作')).toBeNull();
    await press('更多操作');
    await press('归档');
    expect(f.client.archive).toHaveBeenCalledWith('nA', 't1', false);
  });

  it('closes the drawer and asks before anything is lost', async () => {
    const f = await onPage(inWorktree('t1'));
    await press('更多操作');
    await press('归档');
    expect(screen.queryByLabelText('任务 t1 的操作')).toBeNull();
    expect(f.client.archive).not.toHaveBeenCalled();
    await press('取消');
    await press('更多操作');
    await press('删除');
    expect(f.client.deleteTask).not.toHaveBeenCalled();
    await press('删除');
    expect(f.client.deleteTask).toHaveBeenCalledTimes(1);
  });

  it('says why it failed once the drawer is closed', async () => {
    const f = await onPage(task('t1', 'idle'));
    f.client.setPinned.mockRejectedValueOnce(new RiftError(500, '磁盘满了'));
    await press('更多操作');
    await press('置顶');
    expect(screen.getByRole('alert')).toHaveTextContent(
      '没能置顶「任务 t1」：磁盘满了',
    );
    await press('知道了');
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('cannot be done while the device is offline', async () => {
    const f = await onPage(task('t1', 'idle'));
    await f.setDevices([dev('nA', 'mbp', false)]);
    await press('更多操作');
    expect(items('任务 t1')).toEqual([
      '置顶 ×',
      '重命名 ×',
      '归档 ×',
      '删除 ×',
    ]);
    expect(screen.getByText('设备离线，现在不能操作')).toBeOnTheScreen();
  });
});
