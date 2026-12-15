import { describe, expect, it } from 'vitest';
import type { DeviceNotice } from '../../../shared/notice';
import { WebEvents } from './events';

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
    expect(seen).toHaveLength(1);
    expect(seen[0]).toMatchObject({ device: 'd/2', kind: 'event' });
  });

  it('reconnects from the last seq it forwarded', async () => {
    const { calls, fetch } = fakeFetch();
    const tm = timers();
    const seen: DeviceNotice[] = [];
    const w = new WebEvents({
      fetch,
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
    expect(seen.map((n) => (n.kind === 'event' ? n.event.seq : 0))).toEqual([
      1, 2, 3,
    ]);
  });

  it('retries a refused stream and stops cleanly', async () => {
    const { calls, fetch } = fakeFetch(502);
    const tm = timers();
    const w = new WebEvents({ fetch, onNotice: () => {}, timers: tm.t });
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
    const w = new WebEvents({ fetch, onNotice: () => {}, timers: tm.t });
    w.watch(['d1']);
    w.start();
    await flush();
    w.watch([]);
    await flush();
    expect(calls[0].signal.aborted).toBe(true);
    expect(tm.pending).toHaveLength(0);
  });
});
