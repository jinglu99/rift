import { describe, expect, it } from 'vitest';
import {
  type Socket,
  TerminalClient,
  type TerminalEvent,
} from '../../shared/terminal';

type Handlers = Record<string, ((...a: never[]) => void)[]>;

class FakeSocket {
  h: Handlers = {};
  sent: (Uint8Array | string)[] = [];
  closed = false;
  constructor(readonly path: string) {}
  on(ev: string, f: (...a: never[]) => void) {
    (this.h[ev] ??= []).push(f);
  }
  emit(ev: string, ...a: unknown[]) {
    for (const f of this.h[ev] ?? []) (f as (...a: unknown[]) => void)(...a);
  }
  send(d: Uint8Array | string) {
    this.sent.push(d);
  }
  close() {
    this.closed = true;
  }
  terminate() {
    this.closed = true;
  }
  hello(session: string, offset = 0, extra = {}) {
    this.emit(
      'message',
      Buffer.from(
        JSON.stringify({
          type: 'hello',
          session_id: session,
          offset,
          ...extra,
        }),
      ),
      false,
    );
  }
  data(s: string) {
    this.emit('message', Buffer.from(s), true);
  }
}

function rig(session = '') {
  const socks: FakeSocket[] = [];
  const events: TerminalEvent[] = [];
  const timers: { f: () => void; ms: number }[] = [];
  const c = new TerminalClient('/v1/tasks/t_1/terminal', session, 80, 24, {
    connect: (path) => {
      const s = new FakeSocket(path);
      socks.push(s);
      return s as unknown as Socket;
    },
    onEvent: (e) => events.push(e),
    setTimeout: (f, ms) => timers.push({ f, ms }),
    clearTimeout: () => {
      timers.length = 0;
    },
  });
  return { c, socks, events, timers };
}

describe('TerminalClient', () => {
  it('dials with the size and passes output on', () => {
    const { c, socks, events } = rig();
    c.open();
    expect(socks[0].path).toBe('/v1/tasks/t_1/terminal?cols=80&rows=24');
    socks[0].hello('term_a', 0, { truncated: true });
    socks[0].data('hi');
    expect(events).toEqual([
      { type: 'connecting' },
      { type: 'hello', session: 'term_a', restarted: false, truncated: true },
      { type: 'data', data: new Uint8Array(Buffer.from('hi')) },
    ]);
    c.write('ls\r');
    c.resize(100, 30);
    expect(socks[0].sent[0]).toEqual(new TextEncoder().encode('ls\r'));
    expect(JSON.parse(String(socks[0].sent[1]))).toEqual({
      type: 'resize',
      cols: 100,
      rows: 30,
    });
  });

  it('reconnects from the last offset with growing waits', () => {
    const { c, socks, events, timers } = rig();
    c.open();
    socks[0].hello('term_a', 10);
    socks[0].data('abcde');
    socks[0].emit('close', 1006);
    expect(events.at(-1)).toEqual({ type: 'reconnecting' });
    expect(timers[0].ms).toBe(1000);
    timers[0].f();
    expect(socks[1].path).toBe(
      '/v1/tasks/t_1/terminal?cols=80&rows=24&session=term_a&since=15',
    );
    socks[1].emit('close', 1006);
    expect(timers[1].ms).toBe(2000);
    timers[1].f();
    socks[2].emit('open');
    socks[2].emit('close', 1006);
    expect(timers[2].ms).toBe(1000);
  });

  it('asks for a full replay of a known session after remounting', () => {
    const { c, socks } = rig('term_a');
    c.open();
    expect(socks[0].path).toBe(
      '/v1/tasks/t_1/terminal?cols=80&rows=24&session=term_a&since=0',
    );
  });

  it('stops on exit, takeover and detach', () => {
    for (const end of ['exit', 'replaced', 'detach'] as const) {
      const { c, socks, events, timers } = rig();
      c.open();
      socks[0].hello('term_a');
      if (end === 'exit') {
        socks[0].emit(
          'message',
          Buffer.from(JSON.stringify({ type: 'exit', code: 3 })),
          false,
        );
        socks[0].emit('close', 1000);
        expect(events.at(-1)).toEqual({ type: 'exit', code: 3 });
      } else if (end === 'replaced') {
        socks[0].emit('close', 4000);
        expect(events.at(-1)).toEqual({ type: 'replaced' });
      } else {
        c.detach();
        expect(socks[0].closed).toBe(true);
        socks[0].emit('close', 1000);
      }
      expect(timers).toEqual([]);
      expect(socks).toHaveLength(1);
    }
  });

  it('shows why riftd refused and does not retry', async () => {
    const { c, socks, events, timers } = rig();
    c.open();
    const res = new FakeSocket('');
    socks[0].emit(
      'unexpected-response',
      {},
      {
        statusCode: 403,
        on: res.on.bind(res),
      },
    );
    // ws drops the rest of the response once the socket is terminated.
    if (!socks[0].closed)
      res.emit('data', Buffer.from('{"error":"只有设备主人能使用终端"}'));
    res.emit('end');
    socks[0].emit('close', 1006);
    expect(events.at(-1)).toEqual({
      type: 'error',
      error: '只有设备主人能使用终端',
    });
    expect(socks[0].closed).toBe(true);
    expect(timers).toEqual([]);
  });

  it('falls back to the status when the refusal has no message', () => {
    const { c, socks, events } = rig();
    c.open();
    const res = new FakeSocket('');
    socks[0].emit(
      'unexpected-response',
      {},
      {
        statusCode: 502,
        on: res.on.bind(res),
      },
    );
    if (!socks[0].closed) res.emit('data', Buffer.from('bad gateway'));
    res.emit('end');
    expect(events.at(-1)).toEqual({
      type: 'error',
      error: '终端打不开（502）',
    });
  });
});
