import { describe, expect, it } from 'vitest';
import { archiveAll } from '../../shared/archive';
import type { DeviceTask } from '../../shared/state';
import type { Task } from '../../shared/types';
import { aTask } from './testtask';

const t = (over: Partial<Task> & { on?: string } = {}): DeviceTask => {
  const { on = '', ...rest } = over;
  const task = aTask(rest);
  return { ...task, device: on, key: on ? `${on}/${task.id}` : task.id };
};

describe('archiving everything in a project', () => {
  const places = [
    { device: '', path: '/rift' },
    { device: 'd1', path: '/srv/rift' },
    { device: 'd2', path: '/rift' },
  ];
  const on = (d: string) => d !== 'd2';

  it('takes what is finished, and counts what it leaves', () => {
    const tasks = [
      t({ id: 'done', workdir: '/rift' }),
      t({ id: 'tree', workdir: '/trees/1', worktree_of: '/rift' }),
      t({ id: 'there', workdir: '/srv/rift', on: 'd1', status: 'error' }),
      t({ id: 'runs', workdir: '/rift', status: 'running' }),
      t({ id: 'waits', workdir: '/rift', status: 'waiting', pinned_at: 'x' }),
      t({ id: 'pinned', workdir: '/rift', pinned_at: 'x' }),
      t({ id: 'her pin', workdir: '/rift', pinned_at: 'x', created_by: 'u_a' }),
      t({ id: 'offline', workdir: '/rift', on: 'd2', status: 'running' }),
      t({ id: 'archived', workdir: '/rift', archived: true }),
      t({ id: 'elsewhere', workdir: '/dev' }),
      t({ id: 'other device', workdir: '/rift', on: 'd1' }),
      t({ id: 'chat', workdir: '/rift', chat: true }),
    ];
    const got = archiveAll(tasks, places, 'u_me', on);
    expect(got.tasks.map((x) => x.id)).toEqual([
      'done',
      'tree',
      'there',
      'her pin',
    ]);
    expect(got.left).toBe(
      '1 个运行中、1 个等待处理、1 个置顶、1 个在离线设备上',
    );
  });

  it('leaves nothing to say when it takes everything', () => {
    const got = archiveAll([t({ workdir: '/rift' })], places, 'u_me', on);
    expect([got.tasks.length, got.left]).toEqual([1, '']);
  });
});
