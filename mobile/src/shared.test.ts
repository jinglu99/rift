import { defaultView, sessionList } from '@shared/sessionlist';
import { initialState, reduce, taskKey } from '@shared/state';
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

  it('lays out the task list', () => {
    const t = { ...task('a', 'running'), device: 'nB', key: 'nB/a' };
    const { sections } = sessionList({
      tasks: [t],
      archived: false,
      view: defaultView,
      me: '',
      online: () => true,
      same: new Map(),
      hidden: new Set(),
      order: ['nB'],
      deviceName: () => 'box',
      expanded: new Set(),
      limit: 3,
      recentHours: 2,
      now: new Date(),
    });
    expect(sections.map((s) => [s.name, s.rows.length])).toEqual([['w', 1]]);
  });
});
