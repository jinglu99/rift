import { describe, expect, it } from 'vitest';
import type { DeviceNotice } from '../../../shared/notice';
import type { Reply } from '../riftd';
import type { Route } from '../../../shared/routes';
import { WebEvents } from './events';

const noGet = async <T>(): Promise<Reply<T>> => ({
  ok: false,
  status: 500,
  error: 'unexpected request',
});

type Call = {
  url: string;
  signal: AbortSignal;
  push: (s: string) => void;
  end: () => void;
};

function fakeFetch(status = 200) {
  const calls: Call[] = [];
  const fetch = async (url: string, init?: RequestInit) => {
    let ctl!: ReadableStreamDefaultController<Uint8Array>;
    const body = new ReadableStream<Uint8Array>({
      start: (c) => void (ctl = c),
    });
    const signal = init!.signal!;
    signal.addEventListener('abort', () => ctl.error(new Error('aborted')));
    calls.push({
      url,
      signal,
      push: (s) => ctl.enqueue(new TextEncoder().encode(s)),
      end: () => ctl.close(),
    });
    return new Response(body, { status });
  };
  return { calls, fetch };
}

const timers = () => {
  const pending: (() => void)[] = [];
  return {
    pending,
    t: {
      setTimeout: (f: () => void) => pending.push(f),
      clearTimeout: () => {},
    },
  };
};

const flush = () => new Promise((r) => setTimeout(r, 0));
const ev = (task: string, seq: number) =>
  `event: event\ndata: ${JSON.stringify({ task_id: task, seq, type: 'text' })}\n\n`;

describe('WebEvents', () => {
  it('follows each watched device and tags its notices', async () => {
    const { calls, fetch } = fakeFetch();
    const seen: DeviceNotice[] = [];
    const w = new WebEvents({
      fetch,
      get: noGet,
      onNotice: (n) => seen.push(n),
      timers: timers().t,
    });
    w.watch(['d1', 'd/2', '']);
    w.start();
    await flush();
    expect(calls.map((c) => c.url)).toEqual([
      '/web/api/v1/devices/d1/v1/events',
      '/web/api/v1/devices/d%2F2/v1/events',
    ]);
    calls[1].push(ev('t1', 1).slice(0, 10));
    calls[1].push(ev('t1', 1).slice(10));
    await flush();
    expect(seen.map((n) => [n.device, n.kind])).toEqual([
      ['d1', 'reset'],
      ['d/2', 'reset'],
      ['d/2', 'event'],
    ]);
  });

  it('reconnects from the last seq it forwarded', async () => {
    const { calls, fetch } = fakeFetch();
    const tm = timers();
    const seen: DeviceNotice[] = [];
    const w = new WebEvents({
      fetch,
      get: noGet,
      onNotice: (n) => seen.push(n),
      timers: tm.t,
    });
    w.watch(['d1']);
    w.start();
    await flush();
    calls[0].push(ev('t1', 1) + ev('t1', 2));
    calls[0].end();
    await flush();
    expect(tm.pending).toHaveLength(1);
    tm.pending[0]();
    await flush();
    expect(calls[1].url).toBe('/web/api/v1/devices/d1/v1/events?since=t1%3A2');
    calls[1].push(ev('t1', 2) + ev('t1', 3));
    await flush();
    expect(
      seen.flatMap((n) => (n.kind === 'event' ? [n.event.seq] : [])),
    ).toEqual([1, 2, 3]);
  });

  it("loads a task's history through the gateway and resumes after it", async () => {
    const { calls, fetch } = fakeFetch();
    const tm = timers();
    const seen: DeviceNotice[] = [];
    const asked: string[] = [];
    const get = async <T>(r: Route): Promise<Reply<T>> => {
      asked.push(r.path);
      if (r.path.includes('/t2/'))
        return { ok: false, status: 403, error: '没有权限查看这个任务' };
      const data = [1, 2].map((seq) => ({
        task_id: 't1',
        seq,
        ts: '',
        type: 'text_delta',
      }));
      return { ok: true, status: 200, data: data as T };
    };
    const w = new WebEvents({
      fetch,
      get,
      onNotice: (n) => seen.push(n),
      timers: tm.t,
    });
    w.watch(['d1']);
    w.start();
    await flush();
    expect(await w.loadHistory('d1', 't1')).toMatchObject({ ok: true });
    expect(asked).toEqual([
      '/v1/devices/d1/v1/tasks/t1/events?before=0&limit=100&carry=1',
    ]);
    const h = seen.find((n) => n.kind === 'history');
    expect(h).toMatchObject({ device: 'd1', task_id: 't1', complete: true });
    expect(await w.loadEarlier('d1', 't1', 2)).toMatchObject({ ok: true });
    expect(asked.at(-1)).toBe(
      '/v1/devices/d1/v1/tasks/t1/events?before=2&limit=100',
    );
    expect(await w.loadEarlier('d9', 't1', 2)).toMatchObject({ ok: false });
    expect(await w.loadHistory('d1', 't2')).toMatchObject({
      ok: false,
      error: '没有权限查看这个任务',
    });
    expect(await w.loadHistory('d9', 't1')).toMatchObject({ ok: false });
    calls[0].end();
    await flush();
    tm.pending[0]();
    await flush();
    expect(calls[1].url).toBe('/web/api/v1/devices/d1/v1/events?since=t1%3A2');
  });

  it('retries a refused stream and stops cleanly', async () => {
    const { calls, fetch } = fakeFetch(502);
    const tm = timers();
    const w = new WebEvents({
      fetch,
      get: noGet,
      onNotice: () => {},
      timers: tm.t,
    });
    w.watch(['d1']);
    w.start();
    await flush();
    expect(tm.pending).toHaveLength(1);
    w.stop();
    tm.pending[0]();
    await flush();
    expect(calls).toHaveLength(1);
  });

  it('stops following a device that is no longer watched', async () => {
    const { calls, fetch } = fakeFetch();
    const tm = timers();
    const w = new WebEvents({
      fetch,
      get: noGet,
      onNotice: () => {},
      timers: tm.t,
    });
    w.watch(['d1']);
    w.start();
    await flush();
    w.watch([]);
    await flush();
    expect(calls[0].signal.aborted).toBe(true);
    expect(tm.pending).toHaveLength(0);
  });

  it('picks up where it left off when a device goes offline and comes back', async () => {
    const { calls, fetch } = fakeFetch();
    const seen: DeviceNotice[] = [];
    const w = new WebEvents({
      fetch,
      get: noGet,
      onNotice: (n) => seen.push(n),
      timers: timers().t,
    });
    w.watch(['d1']);
    w.start();
    await flush();
    calls[0].push(ev('t1', 1) + ev('t1', 2));
    await flush();
    w.watch([]);
    expect(await w.loadHistory('d1', 't1')).toMatchObject({ ok: false });
    w.watch(['d1']);
    await flush();
    // No second reset: it would empty the conversation on screen until its history is loaded again.
    expect(calls[1].url).toBe('/web/api/v1/devices/d1/v1/events?since=t1%3A2');
    calls[1].push(ev('t1', 3));
    await flush();
    expect(seen.map((n) => n.kind)).toEqual([
      'reset',
      'event',
      'event',
      'event',
    ]);
  });

  it('starts over after a stop', async () => {
    const { calls, fetch } = fakeFetch();
    const seen: DeviceNotice[] = [];
    const w = new WebEvents({
      fetch,
      get: noGet,
      onNotice: (n) => seen.push(n),
      timers: timers().t,
    });
    w.watch(['d1']);
    w.start();
    await flush();
    calls[0].push(ev('t1', 1));
    await flush();
    w.watch([]);
    w.stop();
    w.watch(['d1']);
    w.start();
    await flush();
    expect(calls[1].url).toBe('/web/api/v1/devices/d1/v1/events');
    expect(seen.map((n) => n.kind)).toEqual(['reset', 'event', 'reset']);
  });
});
