import { describe, expect, it } from 'vitest';
import { HistoryLoader, type LoadResult } from '../../shared/history';

const t1 = { key: 'nB/t1', device: 'nB', id: 't1' };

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

  it('loads again once the loaded history was dropped', async () => {
    const { loader, calls, replies } = rig();
    loader.ensure(t1, false);
    replies[0]({ ok: true });
    await settle();
    loader.ensure(t1, false);
    expect(calls).toHaveLength(2);
  });
});
