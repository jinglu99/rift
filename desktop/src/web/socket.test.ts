import { describe, expect, it, vi } from 'vitest';
import { type BrowserSocket, webSocket } from '../../../shared/socket';

function fake() {
  const ws: BrowserSocket & { url: string; sent: unknown[] } = {
    url: '',
    sent: [],
    binaryType: '',
    onopen: null,
    onmessage: null,
    onclose: null,
    onerror: null,
    send(d) {
      this.sent.push(d);
    },
    close() {},
  };
  return ws;
}

const flush = () => new Promise((r) => setTimeout(r, 0));

describe('webSocket', () => {
  it('opens the gateway URL and passes text and binary frames', () => {
    const ws = fake();
    const s = webSocket(
      '/web/api/v1/devices/d1/v1/tasks/t1/terminal?cols=80',
      (u) => Object.assign(ws, { url: u }),
      vi.fn(),
      { protocol: 'https:', host: 'rift.example.com' },
    );
    expect(ws.url).toBe(
      'wss://rift.example.com/web/api/v1/devices/d1/v1/tasks/t1/terminal?cols=80',
    );
    expect(ws.binaryType).toBe('arraybuffer');
    const got: [string, boolean][] = [];
    s.on('message', (d, bin) => got.push([new TextDecoder().decode(d), bin]));
    ws.onopen!();
    ws.onmessage!({ data: '{"type":"hello"}' });
    ws.onmessage!({ data: new TextEncoder().encode('ls').buffer });
    expect(got).toEqual([
      ['{"type":"hello"}', false],
      ['ls', true],
    ]);
  });

  it('reports a refused upgrade with its reason and does not look like a drop', async () => {
    const ws = fake();
    const s = webSocket(
      '/web/api/x',
      () => ws,
      async () =>
        new Response('{"error":"只有设备主人能使用终端"}', { status: 403 }),
      { protocol: 'http:', host: 'h' },
    );
    const order: string[] = [];
    s.on('unexpected-response', (_q, res) => {
      let body = '';
      res.on('data', (c) => (body += new TextDecoder().decode(c)));
      res.on('end', () => order.push(`refused ${res.statusCode} ${body}`));
    });
    s.on('close', (code) => order.push(`close ${code}`));
    ws.onclose!({ code: 1006 });
    await flush();
    expect(order).toEqual([
      'refused 403 {"error":"只有设备主人能使用终端"}',
      'close 1006',
    ]);
  });

  it.each([400, 426, 200])(
    'treats an HTTP %i answer as a plain drop to retry',
    async (status) => {
      const ws = fake();
      const s = webSocket(
        '/web/api/x',
        () => ws,
        async () => new Response('', { status }),
        {
          protocol: 'http:',
          host: 'h',
        },
      );
      const order: string[] = [];
      s.on('unexpected-response', () => order.push('refused'));
      s.on('close', () => order.push('close'));
      ws.onclose!({ code: 1006 });
      await flush();
      expect(order).toEqual(['close']);
    },
  );

  it('closes an open socket without asking over HTTP', () => {
    const ws = fake();
    const f = vi.fn();
    const s = webSocket('/web/api/x', () => ws, f, {
      protocol: 'http:',
      host: 'h',
    });
    const codes: number[] = [];
    s.on('close', (c) => codes.push(c));
    ws.onopen!();
    ws.onclose!({ code: 4000 });
    expect(codes).toEqual([4000]);
    expect(f).not.toHaveBeenCalled();
  });
});
