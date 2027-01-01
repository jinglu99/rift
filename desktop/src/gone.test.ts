import { describe, expect, it } from 'vitest';
import type { DeviceNotice } from '../../shared/notice';
import { type Action, initialState, reduce } from '../../shared/state';
import type { DeviceTask, State } from '../../shared/state';
import { aTask } from './testtask';

const task = (device: string, id: string, title = id): DeviceNotice => ({
  kind: 'task',
  device,
  task: aTask({ id, title }),
});
const event = (device: string, id: string, seq = 1): DeviceNotice => ({
  kind: 'event',
  device,
  event: { task_id: id, seq, ts: '', type: 'text_delta', text: 'x' },
});
const history = (device: string, id: string): DeviceNotice => ({
  kind: 'history',
  device,
  task_id: id,
  events: [],
  complete: true,
});
const run = (steps: (DeviceNotice | Action)[], from = initialState): State =>
  steps.reduce(
    (s, a) => reduce(s, 'kind' in a ? { type: 'notice', notice: a } : a),
    from,
  );
const keys = (s: State) => Object.keys(s.tasks).sort();
const restored = (device: string, id: string, title = id): DeviceTask => ({
  ...aTask({ id, title }),
  device,
  key: device ? `${device}/${id}` : id,
});

describe('deleted tasks', () => {
  const before = run([
    task('', 't1'),
    task('d1', 't1'),
    task('d1', 't2'),
    task('d10', 't1'),
    event('d1', 't1'),
    history('d1', 't1'),
  ]);

  it('leaves the list with everything kept about it, on its own device only', () => {
    const s = run([{ kind: 'removed', device: 'd1', task_id: 't1' }], before);
    expect(keys(s)).toEqual(['d1/t2', 'd10/t1', 't1']);
    expect(s.events['d1/t1']).toBeUndefined();
    expect(s.loaded['d1/t1']).toBeUndefined();
    expect(s.gone).toEqual({ 'd1/t1': true });
  });

  it('stays gone when something about it arrives late', () => {
    const s = run(
      [
        { kind: 'removed', device: 'd1', task_id: 't1' },
        event('d1', 't1', 2),
        history('d1', 't1'),
      ],
      before,
    );
    expect(s.events['d1/t1']).toBeUndefined();
    expect(s.loaded['d1/t1']).toBeUndefined();
  });

  it('is noticed after a reconnect by missing from what the device lists', () => {
    const s = run([{ kind: 'synced', device: 'd1', task_ids: ['t2'] }], before);
    expect(keys(s)).toEqual(['d1/t2', 'd10/t1', 't1']);
    expect(s.gone).toEqual({ 'd1/t1': true });
    const own = run([{ kind: 'synced', device: '', task_ids: [] }], before);
    expect(keys(own)).toEqual(['d1/t1', 'd1/t2', 'd10/t1']);
  });

  it('changes no task when everything is still there, and reads the board again', () => {
    const all: DeviceNotice = {
      kind: 'synced',
      device: 'd1',
      task_ids: ['t1', 't2'],
    };
    const after = run([all], before);
    expect(after.tasks).toBe(before.tasks);
    expect(after).toEqual({
      ...before,
      boards: { d1: 1 },
      works: { d1: 1 },
      marked: { d1: 0 },
    });
  });

  it('is back when the device lists it again', () => {
    const s = run(
      [{ kind: 'removed', device: 'd1', task_id: 't1' }, task('d1', 't1')],
      before,
    );
    expect(keys(s)).toContain('d1/t1');
    expect(s.gone).toEqual({});
  });
});

describe('tasks from the last time', () => {
  it('show until their device answers, which then has the last word', () => {
    let s = run([
      {
        type: 'restore',
        tasks: [restored('d1', 't1', '旧标题'), restored('d1', 't2')],
      },
    ]);
    expect(keys(s)).toEqual(['d1/t1', 'd1/t2']);
    s = run(
      [
        { kind: 'reset', device: 'd1' },
        task('d1', 't1', '新标题'),
        { kind: 'synced', device: 'd1', task_ids: ['t1'] },
      ],
      s,
    );
    expect(keys(s)).toEqual(['d1/t1']);
    expect(s.tasks['d1/t1'].title).toBe('新标题');
  });

  it('do not come back once the device has answered', () => {
    const s = run([
      { kind: 'reset', device: 'd1' },
      task('d1', 't1', '新标题'),
      { kind: 'synced', device: 'd1', task_ids: ['t1'] },
      {
        type: 'restore',
        tasks: [
          restored('d1', 't1', '旧标题'),
          restored('d1', 't2'),
          restored('d2', 't9'),
        ],
      },
    ]);
    expect(keys(s)).toEqual(['d1/t1', 'd2/t9']);
    expect(s.tasks['d1/t1'].title).toBe('新标题');
  });

  it('go with a device that left the account, without calling them deleted', () => {
    const s = run([
      task('d1', 't1'),
      task('d2', 't1'),
      event('d1', 't1'),
      { type: 'forget', device: 'd1' },
    ]);
    expect(keys(s)).toEqual(['d2/t1']);
    expect(s.events).toEqual({});
    expect(s.gone).toEqual({});
  });
});
