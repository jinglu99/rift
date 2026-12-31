import { describe, expect, it } from 'vitest';
import type { DeviceTask } from '../../shared/state';
import type { TaskStatus } from '../../shared/types';
import { hiddenKey } from '../../shared/hidden';
import {
  type Context,
  ENABLED_KEY,
  loadEnabled,
  loadMuted,
  MUTED_KEY,
  noteFor,
  saveEnabled,
  setMuted,
  StatusWatcher,
} from '../../shared/notify';

function memory(init: Record<string, string> = {}) {
  const data = { ...init };
  return {
    data,
    getItem: (k: string) => data[k] ?? null,
    setItem: (k: string, v: string) => {
      data[k] = v;
    },
  };
}

const task = (status: TaskStatus, over: Partial<DeviceTask> = {}) =>
  ({
    id: 't1',
    key: 'nB/t1',
    device: 'nB',
    title: '修登录页',
    workdir: '/w/site',
    status,
    last_error: '',
    ...over,
  }) as DeviceTask;

const ctx = (over: Partial<Context> = {}): Context => ({
  enabled: true,
  muted: new Set(),
  viewing: null,
  focused: true,
  ...over,
});

describe('noteFor', () => {
  it('leaves the user alone where riftd says so', () => {
    expect(
      noteFor('running', task('idle', { hushed: true }), ctx()),
    ).toBeNull();
  });

  it.each([
    ['waiting', '等你处理'],
    ['idle', '这一轮做完了'],
    ['error', '出错了'],
  ] as const)('notifies when a running task becomes %s', (status, body) => {
    expect(noteFor('running', task(status), ctx())).toEqual({
      key: 'nB/t1',
      title: '修登录页',
      body,
    });
  });

  it('puts the first line of the error in the body', () => {
    const t = task('error', { last_error: '  额度用完了\n详细日志…' });
    expect(noteFor('running', t, ctx())?.body).toBe('出错了：额度用完了');
  });

  it.each([
    ['a task seen for the first time', undefined, 'idle'],
    ['an unchanged status', 'waiting', 'waiting'],
    ['an interrupt by the user', 'running', 'interrupted'],
    ['a task starting to run', 'idle', 'running'],
  ] as const)('stays quiet for %s', (_, prev, next) => {
    expect(noteFor(prev, task(next), ctx())).toBeNull();
  });

  it('stays quiet for the task on screen in the focused window', () => {
    expect(noteFor('running', task('idle'), ctx({ viewing: 'nB/t1' }))).toBe(
      null,
    );
  });

  it('still notifies for the task on screen when the window is in the background', () => {
    expect(
      noteFor(
        'running',
        task('idle'),
        ctx({ viewing: 'nB/t1', focused: false }),
      ),
    ).not.toBeNull();
  });

  it('still notifies for another task while one is on screen', () => {
    expect(
      noteFor('running', task('idle'), ctx({ viewing: 'nB/t2' })),
    ).not.toBeNull();
  });

  it('stays quiet for a muted project, matching device and path', () => {
    const muted = new Set([hiddenKey('nB', '/w/site')]);
    expect(noteFor('running', task('waiting'), ctx({ muted }))).toBeNull();
    const local = task('waiting', { device: '', key: 't1' });
    expect(noteFor('running', local, ctx({ muted }))).not.toBeNull();
  });

  it('stays quiet for a worktree task of a muted project', () => {
    const muted = new Set([hiddenKey('nB', '/w/site')]);
    const wt = task('waiting', {
      workdir: '/rift/wt/site-1',
      worktree_of: '/w/site',
    });
    expect(noteFor('running', wt, ctx({ muted }))).toBeNull();
  });

  it('stays quiet when notifications are switched off', () => {
    expect(noteFor('running', task('error'), ctx({ enabled: false }))).toBe(
      null,
    );
  });
});

describe('notification settings', () => {
  it('remembers muted projects and can unmute them', () => {
    const s = memory();
    const a = hiddenKey('', '/w/a');
    const b = hiddenKey('nB', '/w/b');
    let m = setMuted(s, loadMuted(s), a, true);
    m = setMuted(s, m, b, true);
    expect([...loadMuted(s)].sort()).toEqual([a, b].sort());
    m = setMuted(s, m, a, false);
    expect([...loadMuted(s)]).toEqual([b]);
    expect(m.has(a)).toBe(false);
  });

  it.each(['not json', '{"a":1}', '[1,"dir::/w"]'])(
    'reads a damaged muted list %s as what it can use',
    (raw) => {
      const got = [...loadMuted(memory({ [MUTED_KEY]: raw }))];
      expect(got).toEqual(raw.startsWith('[') ? ['dir::/w'] : []);
    },
  );

  it('keeps muting for the session when storage fails', () => {
    const s = {
      getItem: () => null,
      setItem: () => {
        throw new Error('full');
      },
    };
    expect(setMuted(s, new Set(), 'dir::/w', true).has('dir::/w')).toBe(true);
  });

  it('is on by default, can be switched off and back on', () => {
    const s = memory();
    expect(loadEnabled(s)).toBe(true);
    saveEnabled(s, false);
    expect(loadEnabled(s)).toBe(false);
    saveEnabled(s, true);
    expect(loadEnabled(s)).toBe(true);
  });

  it('treats an unknown stored switch value as on', () => {
    expect(loadEnabled(memory({ [ENABLED_KEY]: 'garbage' }))).toBe(true);
  });
});

describe('StatusWatcher', () => {
  it('does not take a boss that was just made for one that is done', () => {
    const w = new StatusWatcher(0);
    const made = task('idle', {
      role: 'boss',
      created_at: '2026-12-26T00:00:00Z',
      last_seq: 1,
    });
    expect(w.see({ kind: 'task', device: 'nB', task: made }, ctx())).toBeNull();
  });

  const started = Date.parse('2026-12-15T10:00:00Z');
  const notice = (
    status: TaskStatus,
    seq: number,
    created = '2026-12-15T09:00:00Z',
  ) => ({
    kind: 'task' as const,
    device: 'nB',
    task: task(status, { created_at: created, last_seq: seq }),
  });

  it('tells of what a boss said while nobody listened, though what it did since asks nothing', () => {
    const passing = { hushed: true, passing: true };
    const boss = (status: TaskStatus, seq: number, over = {}) => ({
      kind: 'task' as const,
      device: 'nB',
      task: task(status, {
        role: 'boss',
        created_at: '2026-12-15T09:00:00Z',
        last_seq: seq,
        ...over,
      }),
    });
    const w = new StatusWatcher(started);
    w.see(boss('running', 1), ctx());
    expect(w.see(boss('idle', 2, passing), ctx())).toBeNull();
    // Away for a while: it said something, and is at it again.
    expect(w.see(boss('running', 9, { unread: 1 }), ctx())).toBeNull();
    expect(
      w.see(boss('idle', 10, { ...passing, unread: 1 }), ctx())?.body,
    ).toBe('这一轮做完了');
    // Once is enough.
    w.see(boss('running', 11, { unread: 1 }), ctx());
    expect(
      w.see(boss('idle', 12, { ...passing, unread: 1 }), ctx()),
    ).toBeNull();
    // At night nothing gets through.
    w.see(boss('running', 13, { unread: 1 }), ctx());
    expect(
      w.see(boss('idle', 14, { hushed: true, unread: 2 }), ctx()),
    ).toBeNull();
  });

  it('stays quiet for tasks in the first snapshot, then notifies when one changes', () => {
    const w = new StatusWatcher(started);
    expect(w.see(notice('waiting', 3), ctx())).toBeNull();
    expect(w.see(notice('running', 4), ctx())).toBeNull();
    expect(w.see(notice('idle', 5), ctx())?.body).toBe('这一轮做完了');
  });

  it('treats a task created after the window started as starting from running', () => {
    const w = new StatusWatcher(started);
    const n = notice('waiting', 2, '2026-12-15T10:00:01Z');
    expect(w.see(n, ctx())?.body).toBe('等你处理');
  });

  it('says nothing of a fork until it has done something of its own', () => {
    const w = new StatusWatcher(started);
    const fork = (status: TaskStatus, seq: number) => {
      const n = notice(status, seq, '2026-12-15T10:00:01Z');
      return { ...n, task: { ...n.task, forked_from_task_id: 't0' } };
    };
    expect(w.see(fork('idle', 5), ctx())).toBeNull();
    expect(w.see(fork('running', 6), ctx())).toBeNull();
    expect(w.see(fork('idle', 7), ctx())?.body).toBe('这一轮做完了');
  });

  it('ignores a replayed snapshot older than one already seen', () => {
    const w = new StatusWatcher(started);
    w.see(notice('running', 4), ctx());
    w.see(notice('waiting', 5), ctx());
    expect(w.see(notice('running', 4), ctx())).toBeNull();
    expect(w.see(notice('waiting', 6), ctx())).toBeNull();
  });

  it('ignores event notices', () => {
    const w = new StatusWatcher(started);
    const ev = {
      kind: 'event' as const,
      device: '',
      event: { task_id: 't1', seq: 1, ts: '', type: 'turn_done' as const },
    };
    expect(w.see(ev, ctx())).toBeNull();
  });
});
