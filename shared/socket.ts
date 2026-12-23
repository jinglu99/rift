import type { Socket } from './terminal';

type Fetch = (url: string, init?: RequestInit) => Promise<Response>;

// The slice of the browser WebSocket used here; tests pass a fake.
export type BrowserSocket = {
  binaryType: string;
  onopen: (() => void) | null;
  onmessage: ((ev: { data: unknown }) => void) | null;
  onclose: ((ev: { code: number }) => void) | null;
  onerror: (() => void) | null;
  send(data: Uint8Array | string): void;
  close(): void;
};

type Handlers = {
  open: (() => void)[];
  message: ((data: Uint8Array, isBinary: boolean) => void)[];
  close: ((code: number) => void)[];
  error: ((err: Error) => void)[];
  'unexpected-response': ((
    req: unknown,
    res: {
      statusCode?: number;
      on(ev: 'data' | 'end', f: (c?: unknown) => void): void;
    },
  ) => void)[];
};

const utf8 = new TextEncoder();

// webSocket adapts a browser WebSocket to the terminal client's Socket. Browsers hide why an upgrade
// failed, so a socket that closes before opening asks the same URL over HTTP: a refusal is reported
// like ws's unexpected-response and is not retried; anything else is a plain close.
export function webSocket(
  httpUrl: string,
  make: (url: string) => BrowserSocket,
  fetch: Fetch,
  origin: { protocol: string; host: string },
): Socket {
  const h: Handlers = {
    open: [],
    message: [],
    close: [],
    error: [],
    'unexpected-response': [],
  };
  const ws = make(
    `${origin.protocol === 'https:' ? 'wss' : 'ws'}://${origin.host}${httpUrl}`,
  );
  ws.binaryType = 'arraybuffer';
  let opened = false;
  ws.onopen = () => {
    opened = true;
    for (const f of h.open) f();
  };
  ws.onmessage = (ev) => {
    if (typeof ev.data === 'string')
      for (const f of h.message) f(utf8.encode(ev.data), false);
    else if (ev.data instanceof ArrayBuffer)
      for (const f of h.message) f(new Uint8Array(ev.data), true);
  };
  ws.onerror = () => {
    for (const f of h.error) f(new Error('websocket error'));
  };
  ws.onclose = (ev) => {
    if (opened) {
      for (const f of h.close) f(ev.code);
      return;
    }
    void refusal().then((r) => {
      if (r) {
        for (const f of h['unexpected-response'])
          f(null, {
            statusCode: r.status,
            on: (e, cb) => (e === 'data' ? cb(utf8.encode(r.body)) : cb()),
          });
      }
      for (const f of h.close) f(ev.code);
    });
  };
  const refusal = async () => {
    try {
      const res = await fetch(httpUrl, { credentials: 'same-origin' });
      // 400 and 426 mean riftd would have upgraded; the socket just failed.
      if (res.status <= 400 || res.status === 426) return null;
      return { status: res.status, body: await res.text() };
    } catch {
      return null;
    }
  };
  return {
    on: (ev: keyof Handlers, f: never) => {
      (h[ev] as unknown[]).push(f);
    },
    send: (data) => ws.send(data),
    close: () => ws.close(),
    terminate: () => ws.close(),
  } as Socket;
}
