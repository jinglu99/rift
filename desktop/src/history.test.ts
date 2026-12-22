import { describe, expect, it } from 'vitest';
import { HistoryLoader, type LoadResult } from '../../shared/history';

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
});
