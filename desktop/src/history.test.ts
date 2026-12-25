import { createElement, createRef } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import { HistoryLoader, type LoadResult } from '../../shared/history';
import type { DeviceTask } from '../../shared/state';
import type { Event } from '../../shared/types';
import { type EarlierFeed, useEarlierFeed, useHistory } from './history';

const t1 = { key: 'nB/t1', device: 'nB', id: 't1' };

const t2 = { key: 'nC/t2', device: 'nC', id: 't2' };

function rig() {
  const calls: string[] = [];
  const replies: ((r: LoadResult) => void)[] = [];
  let changes = 0;
  const loader = new HistoryLoader(
    (device, id) => {
      calls.push(`${device}/${id}`);
      return new Promise((r) => replies.push(r));
    },
    () => changes++,
  );
  return { loader, calls, replies, changes: () => changes };
}

const settle = () => new Promise((r) => setTimeout(r, 0));

describe('HistoryLoader', () => {
  it('loads a task once while it is loading', async () => {
    const { loader, calls, replies, changes } = rig();
    loader.ensure(t1, false);
    loader.ensure(t1, false);
    expect(calls).toEqual(['nB/t1']);
    expect(loader.status(t1.key)).toEqual({ loading: true, error: '' });
    replies[0]({ ok: true });
    await settle();
    expect(loader.status(t1.key)).toEqual({ loading: false, error: '' });
    expect(changes()).toBe(2);
  });

  it('leaves a loaded task alone', () => {
    const { loader, calls } = rig();
    loader.ensure(t1, true);
    expect(calls).toEqual([]);
  });

  it('keeps the reason it failed until retried, then loads again', async () => {
    const { loader, calls, replies } = rig();
    loader.ensure(t1, false);
    replies[0]({ ok: false, error: '设备不在线' });
    await settle();
    expect(loader.status(t1.key)).toEqual({
      loading: false,
      error: '设备不在线',
    });
    loader.ensure(t1, false);
    expect(calls).toHaveLength(1);
    loader.retry(t1);
    expect(calls).toHaveLength(2);
    expect(loader.status(t1.key)).toEqual({ loading: true, error: '' });
  });

  it('loads what failed once more when its device answers again, and only that', async () => {
    const { loader, calls, replies } = rig();
    loader.ensure(t1, false);
    loader.ensure(t2, false);
    for (const reply of replies) reply({ ok: false, error: '连不上' });
    await settle();
    loader.reconnected('nB');
    expect(calls).toEqual(['nB/t1', 'nC/t2', 'nB/t1']);
    replies[2]({ ok: true });
    await settle();
    expect(loader.status(t1.key)).toEqual({ loading: false, error: '' });
    expect(loader.status(t2.key).error).toBe('连不上');
    loader.reconnected('nB');
    expect(calls).toHaveLength(3);
  });

  it('does not count a failure of a load the device came back during', async () => {
    const { loader, calls, replies } = rig();
    loader.ensure(t1, false);
    loader.ensure(t2, false);
    loader.reconnected('nB');
    expect(calls).toEqual(['nB/t1', 'nC/t2']);
    for (const reply of replies) reply({ ok: false, error: '超时' });
    await settle();
    expect(calls).toEqual(['nB/t1', 'nC/t2', 'nB/t1']);
    expect(loader.status(t1.key)).toEqual({ loading: true, error: '' });
    expect(loader.status(t2.key).error).toBe('超时');
    replies[2]({ ok: false, error: '超时' });
    await settle();
    expect(calls).toHaveLength(3);
    expect(loader.status(t1.key).error).toBe('超时');
  });

  it('does not load twice what still loads when the device comes back', async () => {
    const { loader, calls, replies } = rig();
    loader.ensure(t1, false);
    loader.reconnected('nB');
    replies[0]({ ok: true });
    await settle();
    expect(calls).toHaveLength(1);
    expect(loader.status(t1.key)).toEqual({ loading: false, error: '' });
  });

  it('loads again once the loaded history was dropped', async () => {
    const { loader, calls, replies } = rig();
    loader.ensure(t1, false);
    replies[0]({ ok: true });
    await settle();
    loader.ensure(t1, false);
    expect(calls).toHaveLength(2);
  });

  it('loads earlier pages one at a time and remembers which page failed', async () => {
    const calls: string[] = [];
    const earlierReplies: ((r: LoadResult) => void)[] = [];
    let changes = 0;
    const loader = new HistoryLoader(
      async () => ({ ok: true }),
      () => changes++,
      (_device, id, before) => {
        calls.push(`${id}@${before}`);
        return new Promise((r) => earlierReplies.push(r));
      },
    );
    loader.ensure(t1, true);
    loader.ensureEarlier(t1, 100, false);
    loader.ensureEarlier(t1, 100, false);
    expect(calls).toEqual(['t1@100']);
    expect(loader.earlierStatus(t1.key)).toEqual({
      loading: true,
      error: '',
    });
    earlierReplies[0]({ ok: false, error: '超时' });
    await settle();
    expect(loader.earlierStatus(t1.key)).toEqual({
      loading: false,
      error: '超时',
    });
    loader.ensureEarlier(t1, 100, false);
    expect(calls).toHaveLength(1);
    loader.retryEarlier(t1);
    expect(calls).toEqual(['t1@100', 't1@100']);
    earlierReplies[1]({ ok: true });
    await settle();
    expect(loader.earlierStatus(t1.key)).toEqual({ loading: false, error: '' });
  });

  it('does not ask for an earlier page when the task is complete', () => {
    let calls = 0;
    const loader = new HistoryLoader(
      async () => ({ ok: true }),
      () => {},
      async () => {
        calls++;
        return { ok: true };
      },
    );
    loader.ensureEarlier(t1, 100, true);
    expect(calls).toBe(0);
  });

  it('clears an earlier failure once the latest page loads', async () => {
    let loads = 0;
    const replies: ((r: LoadResult) => void)[] = [];
    const loader = new HistoryLoader(
      () => {
        loads++;
        return new Promise((r) => replies.push(r));
      },
      () => {},
      async () => ({ ok: false, error: '超时' }),
    );
    loader.ensureEarlier(t1, 100, false);
    await settle();
    expect(loader.earlierStatus(t1.key).error).toBe('超时');
    loader.ensure(t1, false);
    replies[0]({ ok: true });
    await settle();
    expect(loader.status(t1.key)).toEqual({ loading: false, error: '' });
    expect(loader.earlierStatus(t1.key).error).toBe('');
    expect(loads).toBe(1);
  });

  it('asks again for a failed earlier page when its device answers again', async () => {
    const calls: number[] = [];
    const loader = new HistoryLoader(
      async () => ({ ok: true }),
      () => {},
      async (_device, _id, before) => {
        calls.push(before);
        return { ok: false, error: '连不上' };
      },
    );
    loader.ensureEarlier(t1, 100, false);
    await settle();
    loader.reconnected('nB');
    await settle();
    expect(calls).toEqual([100, 100]);
  });
});

describe('useEarlierFeed', () => {
  // The first render of an opened task that already holds an event.
  function opened(loaded: boolean, complete: boolean): EarlierFeed {
    const seen: EarlierFeed[] = [];
    const task = { key: 'nB/t1', device: 'nB', id: 't1' } as DeviceTask;
    const events = [{ seq: 1, type: 'user_message', text: 'hi' }] as Event[];
    const feed = createRef<HTMLElement>();
    function Probe() {
      const history = useHistory(task, loaded);
      seen.push(
        useEarlierFeed({ history, events, complete, feed, reset: task.key }),
      );
      return null;
    }
    renderToStaticMarkup(createElement(Probe));
    return seen[0];
  }

  it('does not take a new task for one with older messages before its history is loaded', () => {
    expect(opened(false, false).canLoad).toBe(false);
  });

  it('offers older messages once the latest page is loaded and is not all', () => {
    expect(opened(true, false).canLoad).toBe(true);
    expect(opened(true, true).canLoad).toBe(false);
  });
});
