import { describe, expect, it, vi } from 'vitest';
import type { Note } from '../notify';
import type { Connection } from '../rift';
import { createWebRift, type WebDeps } from './webrift';

const json = (status: number, body: unknown) =>
  new Response(JSON.stringify(body), { status });

const flush = () => new Promise((r) => setTimeout(r, 0));

function deps(over: Partial<WebDeps> = {}) {
  const timers: (() => void)[] = [];
  const shown: { note: Note; click: () => void }[] = [];
  const d: WebDeps = {
    fetch: vi.fn(async () => json(200, { logged_in: false })),
    socket: vi.fn(),
    origin: { protocol: 'https:', host: 'rift.test' },
    version: '1.2.3',
    open: vi.fn(),
    copy: vi.fn(async () => {}),
    pickFiles: async () => null,
    notifier: (note, click) => shown.push({ note, click }),
    setTimeout: (f) => timers.push(f),
    clearTimeout: () => {},
    ...over,
  };
  return { d, timers, shown };
}

describe('createWebRift', () => {
  it('is the web platform with no device of its own', async () => {
    const { d } = deps();
    const rift = createWebRift(d);
    expect(rift.platform).toBe('web');
    expect(await rift.service()).toEqual({ state: 'ready', managed: false });
    for (const r of [
      await rift.info(),
      await rift.projects(''),
      await rift.removeWorkdir('/x'),
      await rift.providers(''),
      await rift.folders('', ''),
      await rift.addWorkdirAt('', '/x'),
      await rift.createProvider({} as never),
      await rift.listProviderModels({} as never),
      await rift.testProvider({} as never),
      await rift.setTryDirect(true),
      await rift.createTask('', {} as never),
    ])
      expect(r).toMatchObject({ ok: false, status: 404 });
    expect(await rift.addWorkdir()).toBeNull();
    expect(d.fetch).not.toHaveBeenCalled();
    expect(await rift.appVersion()).toBe('1.2.3');
  });

  it("reads a device's providers through the gateway, never this browser's own", async () => {
    const view = { providers: [] };
    const { d } = deps({ fetch: vi.fn(async () => json(200, view)) });
    const rift = createWebRift(d);
    expect(await rift.providers('d1')).toMatchObject({ ok: true, data: view });
    expect(
      vi.mocked(d.fetch).mock.calls.map((c) => [c[0], c[1]?.method]),
    ).toEqual([['/web/api/v1/devices/d1/v1/providers', 'GET']]);
  });

  it('browses and adds a project on a device through the gateway', async () => {
    const { d } = deps({ fetch: vi.fn(async () => json(200, {})) });
    const rift = createWebRift(d);
    await rift.folders('d1', '/home/a');
    await rift.addWorkdirAt('d1', '/home/a');
    expect(
      vi
        .mocked(d.fetch)
        .mock.calls.map((c) => [c[0], c[1]?.method, c[1]?.body]),
    ).toEqual([
      ['/web/api/v1/devices/d1/v1/folders?path=%2Fhome%2Fa', 'GET', undefined],
      ['/web/api/v1/devices/d1/v1/workdirs', 'POST', '{"path":"/home/a"}'],
    ]);
  });

  it('refuses account routes off the allowlist before sending', async () => {
    const { d } = deps();
    const r = await createWebRift(d).server('POST', 'token');
    expect(r).toEqual({ ok: false, status: 400, error: '不支持的操作' });
    expect(d.fetch).not.toHaveBeenCalled();
  });

  it('reports the connection from whether rift-server answers', async () => {
    let down = false;
    const { d, timers } = deps({
      fetch: vi.fn(async (url: string) => {
        if (down) throw new TypeError('offline');
        return url.endsWith('/events')
          ? new Response(new ReadableStream(), { status: 200 })
          : json(200, { logged_in: true });
      }),
    });
    const rift = createWebRift(d);
    const seen: Connection[] = [];
    rift.subscribe(
      () => {},
      (c) => seen.push(c),
    );
    await flush();
    expect(seen).toEqual(['connecting', 'up']);
    down = true;
    await rift.devices();
    expect(seen).toEqual(['connecting', 'up', 'down']);
    expect(timers).toHaveLength(1);
    down = false;
    timers[0]();
    await flush();
    expect(seen).toEqual(['connecting', 'up', 'down', 'up']);
  });

  it('opens only http and https links, in a new tab', async () => {
    const { d } = deps();
    const rift = createWebRift(d);
    await rift.openExternal('javascript:alert(1)');
    await rift.openExternal('file:///etc/passwd');
    await rift.openExternal('https://example.com/a');
    expect(d.open).toHaveBeenCalledTimes(1);
    expect(d.open).toHaveBeenCalledWith('https://example.com/a');
  });

  it('uploads picked files within the limits', async () => {
    const files = [
      new File(['hello'], 'a.txt', { type: 'text/plain' }),
      new File([], 'empty.txt'),
      new File(['x'], 'b.txt'),
    ];
    const fetch = vi.fn(async () =>
      json(200, {
        id: 'a1',
        name: 'a.txt',
        size: 5,
        mime: 'text/plain',
        kind: 'file',
      }),
    );
    const { d } = deps({ fetch, pickFiles: async () => files });
    const r = await createWebRift(d).pickAttachments('d1', '', 2);
    expect(r?.uploaded).toHaveLength(1);
    expect(r?.errors).toEqual([
      '单条消息最多只能附带 5 个附件，已忽略超出部分',
      'empty.txt是空的，不能上传',
    ]);
    expect(fetch).toHaveBeenCalledTimes(1);
    expect(
      await createWebRift(deps().d).pickAttachments('d1', '', 5),
    ).toBeNull();
  });

  it('opens the task when a notification is clicked', async () => {
    const { d, shown } = deps();
    const rift = createWebRift(d);
    const opened: string[] = [];
    rift.onOpenTask((k) => opened.push(k));
    await rift.notify({ key: 'd1/t1', title: '完成', body: '任务完成了' });
    await rift.notify({ key: '', title: 'x', body: 'y' } as Note);
    expect(shown).toHaveLength(1);
    shown[0].click();
    expect(opened).toEqual(['d1/t1']);
  });

  it('refuses a terminal on this computer', async () => {
    const { d } = deps();
    const rift = createWebRift(d);
    const evs: unknown[] = [];
    rift.onTerminal('h', (e) => evs.push(e));
    await rift.openTerminal('h', '', 't1', 80, 24, '');
    expect(evs).toEqual([{ type: 'error', error: expect.any(String) }]);
    expect(d.socket).not.toHaveBeenCalled();
  });
});
