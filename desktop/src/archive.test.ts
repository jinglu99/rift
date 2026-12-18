import { describe, expect, it } from 'vitest';
import {
  archiveBlocker,
  archivableIn,
  canArchive,
  inView,
} from '../../shared/archive';
import type { DeviceTask } from '../../shared/state';

function task(over: Partial<DeviceTask>): DeviceTask {
  return {
    id: 't',
    key: 'k',
    device: '',
    title: 'x',
    agent: 'claude-code',
    workdir: '/w/a',
    permission_mode: 'ask',
    status: 'idle',
    agent_session_id: '',
    model: '',
    created_at: '',
    updated_at: '',
    last_seq: 0,
    last_error: '',
    ...over,
  };
}

describe('archive', () => {
  it('refuses running and waiting tasks, with a reason', () => {
    expect(canArchive('idle')).toBe(true);
    expect(canArchive('error')).toBe(true);
    expect(canArchive('interrupted')).toBe(true);
    expect(canArchive('running')).toBe(false);
    expect(canArchive('waiting')).toBe(false);
    expect(archiveBlocker('running')).toContain('正在运行');
    expect(archiveBlocker('waiting')).toContain('等你处理');
    expect(archiveBlocker('idle')).toBeUndefined();
  });

  it('counts only finished, unarchived tasks of that project on that device', () => {
    const tasks = [
      task({ id: 'done' }),
      task({ id: 'failed', status: 'error' }),
      task({ id: 'stopped', status: 'interrupted' }),
      task({ id: 'running', status: 'running' }),
      task({ id: 'waiting', status: 'waiting' }),
      task({ id: 'already', archived: true }),
      task({ id: 'other dir', workdir: '/w/b' }),
      task({ id: 'worktree', workdir: '/rift/wt/a-1', worktree_of: '/w/a' }),
      task({
        id: 'other worktree',
        workdir: '/rift/wt/b-1',
        worktree_of: '/w/b',
      }),
      task({ id: 'other device', device: 'nB' }),
    ];
    expect(archivableIn(tasks, '', '/w/a').map((t) => t.id)).toEqual([
      'done',
      'failed',
      'stopped',
      'worktree',
    ]);
  });

  it('splits tasks into the normal and archived views; a missing flag is not archived', () => {
    const tasks = [task({ id: 'a' }), task({ id: 'b', archived: true })];
    expect(inView(tasks, false).map((t) => t.id)).toEqual(['a']);
    expect(inView(tasks, true).map((t) => t.id)).toEqual(['b']);
  });
});
