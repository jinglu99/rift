import { groupTasks, initialState, reduce, taskKey } from '@shared/state';
import type { Task } from '@shared/types';

const task = (id: string, status: Task['status']) =>
  ({
    id,
    status,
    title: id,
    workdir: '/w',
    last_seq: 0,
    updated_at: new Date().toISOString(),
  }) as Task;

describe('shared desktop code', () => {
  it('reduces device notices the same way as the desktop app', () => {
    const s = reduce(initialState, {
      type: 'notice',
      notice: { kind: 'task', device: 'nB', task: task('t1', 'running') },
    });
    expect(Object.keys(s.tasks)).toEqual([taskKey('nB', 't1')]);
  });

  it('groups tasks for the task list', () => {
    const t = { ...task('a', 'running'), device: 'nB', key: 'nB/a' };
    const groups = groupTasks([t], ['nB'], () => 'box');
    expect(groups.map((g) => [g.name, g.dirs.map((d) => d.name)])).toEqual([
      ['box', ['w']],
    ]);
  });
});
