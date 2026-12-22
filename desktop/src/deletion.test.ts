import { describe, expect, it } from 'vitest';
import { archiveBlocker } from '../../shared/archive';
import {
  deleteBlocker,
  deletePrompt,
  deleteReply,
  leftBehind,
  tooOld,
} from '../../shared/deletion';
import type { DeviceTask } from '../../shared/state';
import type { Task } from '../../shared/types';
import { aTask } from './testtask';

const t = (over: Partial<Task> & { on?: string } = {}): DeviceTask => {
  const { on = '', ...rest } = over;
  const task = aTask({ title: '修登录页', ...rest });
  return { ...task, device: on, key: on ? `${on}/${task.id}` : task.id };
};

describe('what cannot be deleted or archived now', () => {
  it.each([
    ['finished', t(), true, undefined, undefined],
    ['failed', t({ status: 'error' }), true, undefined, undefined],
    [
      'running',
      t({ status: 'running' }),
      true,
      '正在运行，不能删除',
      '正在运行，不能归档',
    ],
    [
      'waiting for you',
      t({ status: 'waiting' }),
      true,
      '在等你处理，不能删除',
      '在等你处理，不能归档',
    ],
    [
      'waiting for whoever made it',
      t({ status: 'waiting', created_by: 'u_amy', created_by_name: '小林' }),
      true,
      '在等小林处理，不能删除',
      '在等小林处理，不能归档',
    ],
    [
      'on a device that is offline',
      t({ on: 'd1' }),
      false,
      '设备离线',
      '设备离线',
    ],
  ])('%s', (_what, task, online, del, archive) => {
    expect(deleteBlocker(task, 'u_me', online)).toBe(del);
    expect(archiveBlocker(task, 'u_me', online)).toBe(archive);
  });
});

describe('what the dialog says is deleted', () => {
  it('a task: its record, and what stays', () => {
    const p = deletePrompt(t(), [], 'u_me');
    expect(p.title).toBe('删除「修登录页」？');
    expect(p.body).toBe(
      '聊天记录和附件会从 Rift 里删掉，不能恢复。项目里的文件不受影响。',
    );
    expect(p.warning).toBeUndefined();
    expect(p.notes).toEqual(['Claude Code 自己留的会话记录不会删。']);
    expect(p.worktree).toBe(false);
  });

  it('a chat: its folder too, unless another chat uses it or it is gone already', () => {
    const chat = t({ id: 'c', chat: true, workdir: '/chats/c' });
    const p = deletePrompt(chat, [chat], 'u_me');
    expect(p.body).toBe('聊天记录和附件会从 Rift 里删掉，不能恢复。');
    expect(p.warning).toBe(
      '这个对话的文件夹，和 Agent 在里面做出来的文件，也会一起删掉。',
    );
    expect(p.path).toBe('/chats/c');

    const fork = t({ id: 'f', chat: true, workdir: '/chats/c' });
    const shared = deletePrompt(chat, [chat, fork], 'u_me');
    expect(shared.warning).toBeUndefined();
    expect(shared.body).toContain(
      '还有 1 个对话在用它的文件夹，文件夹会保留。',
    );
    expect(shared.path).toBe('/chats/c');

    const old = deletePrompt({ ...chat, archived: true }, [chat], 'u_me');
    expect([old.warning, old.path]).toEqual([undefined, undefined]);
  });

  it('a worktree task: asks about its folder', () => {
    const p = deletePrompt(
      t({ workdir: '/trees/x', worktree_of: '/rift' }),
      [],
      'u_me',
    );
    expect(p.worktree).toBe(true);
    expect(p.body).toBe('聊天记录和附件会从 Rift 里删掉，不能恢复。');
  });

  it('says whose it is when it is somebody else’s, and keeps quiet about Claude Code for agy', () => {
    const p = deletePrompt(
      t({ agent: 'agy', created_by: 'u_amy', created_by_name: '小林' }),
      [],
      'u_me',
    );
    expect(p.notes).toEqual(['这是小林在这台设备上建的。']);
    expect(deletePrompt(t({ created_by: 'u_me' }), [], 'u_me').notes).toEqual([
      'Claude Code 自己留的会话记录不会删。',
    ]);
  });
});

describe('what came of it', () => {
  const err = (status: number, error = '', code?: string) => ({
    ok: false as const,
    status,
    error,
    data: { error, code },
  });

  it.each([
    ['deleted', { ok: true as const, status: 200, data: {} }, { done: true }],
    ['deleted by another client first', err(404, '任务不存在'), { done: true }],
    [
      'work in the background',
      err(409, '后台还有命令', 'background_running'),
      { background: true },
    ],
    ['running again', err(409, '任务正在运行'), { error: '任务正在运行' }],
    [
      'a riftd that cannot',
      {
        ok: false as const,
        status: 405,
        error: 'riftd 405: Method Not Allowed',
      },
      { error: tooOld },
    ],
    [
      'no answer',
      { ok: false as const, status: 0, error: '连不上' },
      { error: '连不上' },
    ],
  ])('%s', (_what, reply, want) => {
    expect(deleteReply(reply)).toEqual(want);
  });

  it.each([
    [{}, ''],
    [{ chat_folder: { state: 'deleted' as const } }, ''],
    [
      { chat_folder: { state: 'failed' as const, reason: '没有权限' } },
      '「修登录页」删掉了，但它的文件夹 /w 没删掉：没有权限',
    ],
    [
      { worktree: { state: 'kept' as const, reason: '里面有没提交的改动' } },
      '「修登录页」删掉了，worktree 目录 /w 留着：里面有没提交的改动',
    ],
  ])('says what stayed: %o', (resp, want) => {
    expect(leftBehind(t(), resp)).toBe(want);
  });
});
