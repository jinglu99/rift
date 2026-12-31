import { describe, expect, it, vi } from 'vitest';
import type { Note } from '../../../shared/notify';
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
    tab: vi.fn(() => null),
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
      await rift.removeWorkdir('', '/x'),
      await rift.chatRoot(''),
      await rift.setChatRoot('', '/x'),
      await rift.deviceSettings(''),
      await rift.setDeviceSettings('', {}),
      await rift.folders('', ''),
      await rift.addWorkdirAt('', '/x'),
      await rift.createProvider('', {} as never),
      await rift.setProviderRoute('', 'p_1', {} as never),
      await rift.listProviderModels('', {} as never),
      await rift.testProvider('', {} as never),
      await rift.localSettings(),
      await rift.importLocalSettings(),
      await rift.setTryDirect(true),
      await rift.createTask('', {} as never),
    ])
      expect(r).toMatchObject({ ok: false, status: 404 });
    expect(await rift.addWorkdir()).toBeNull();
    // Only the two lookups that say whether any device can stand in for this one: the devices, and what the server keeps.
    expect(
      new Set(
        vi
          .mocked(d.fetch)
          .mock.calls.map((c) => `${c[1]?.method} ${c[0]} ${c[1]?.body}`),
      ),
    ).toEqual(
      new Set([
        'GET /web/api/v1/devices undefined',
        'GET /web/api/v1/account/server/providers undefined',
      ]),
    );
    expect(await rift.appVersion()).toBe('1.2.3');
  });

  const own = (id: string, over: Record<string, unknown> = {}) => ({
    info: { device_id: id, name: id },
    online: true,
    local: false,
    mine: true,
    kind: 'computer',
    ...over,
  });
  const kept = {
    providers: [
      { id: 'p_1', home_device_id: 'desk' },
      { id: 'p_2', home_device_id: 'lap' },
      { id: 'p_3', home_device_id: 'desk' },
    ],
    routes: [],
  };
  const gateway = (
    byUrl: Record<string, unknown | ((init?: RequestInit) => unknown)>,
  ) =>
    vi.fn(async (url: string, init?: RequestInit) => {
      const hit = byUrl[url.split('?')[0]];
      const body = typeof hit === 'function' ? hit(init) : hit;
      return json(200, body ?? {});
    });

  it('asks and tells every device that is there what is set for projects on all', async () => {
    const calls: string[] = [];
    const info = (id: string) => ({ device_id: id, name: id });
    const newer = (id: string, over = {}) =>
      own(id, { info: { ...info(id), shares_projects: true }, ...over });
    const { d } = deps({
      fetch: vi.fn(async (url: string, init?: RequestInit) => {
        if (url === '/web/api/v1/devices')
          return json(200, [
            newer('desk'),
            newer('box'),
            own('old'),
            newer('off', { online: false }),
            newer('friend', { mine: false }),
          ]);
        calls.push(`${init?.method} ${url} ${init?.body ?? ''}`);
        return json(200, [
          {
            project: 'repo:a#',
            muted: url.includes('/box/'),
            rev: url.includes('/box/') ? 2 : 1,
          },
        ]);
      }),
    });
    const rift = createWebRift(d);
    expect(await rift.projectMarks()).toMatchObject({
      ok: true,
      data: [{ project: 'repo:a#', muted: true, rev: 2 }],
    });
    expect(calls).toEqual([
      'GET /web/api/v1/devices/box/v1/project-marks ',
      'GET /web/api/v1/devices/desk/v1/project-marks ',
    ]);
    calls.length = 0;
    await rift.muteProjects({ projects: ['repo:a#'], muted: true });
    expect(calls).toEqual(
      ['box', 'desk'].map(
        (id) =>
          `PUT /web/api/v1/devices/${id}/v1/project-marks {"projects":["repo:a#"],"muted":true}`,
      ),
    );
  });

  it('reads and edits providers through the online computer most providers call home', async () => {
    const calls: [string, string | undefined, unknown][] = [];
    const { d } = deps({
      fetch: vi.fn(async (url: string, init?: RequestInit) => {
        calls.push([url, init?.method, init?.body]);
        if (url === '/web/api/v1/devices')
          return json(200, [
            own('lap'),
            own('desk'),
            own('ph', { kind: 'phone' }),
          ]);
        if (url === '/web/api/v1/account/server/providers')
          return json(200, kept);
        return json(200, { providers: [], synced: true });
      }),
    });
    const rift = createWebRift(d);
    expect(await rift.providers('')).toMatchObject({
      ok: true,
      data: { synced: true },
    });
    const req = {
      kind: 'api_anthropic',
      name: '网关',
      base_url: 'https://a',
      models: [],
      revision: 2,
    };
    await rift.updateProvider('', 'p_1', req as never);
    await rift.setProviderRoute('', 'p_1', {
      provider_id: 'p_1',
      device_id: 'desk',
      mode: 'direct',
    } as never);
    await rift.deleteProvider('', 'p_1', 2);
    await rift.listProviderModels('', { provider_id: 'p_1' } as never);
    await rift.testProvider('', { provider_id: 'p_1', model: 'm' } as never);
    // Which device stands in was looked up once, for the whole visit.
    expect(calls.filter((c) => c[0] === '/web/api/v1/devices')).toHaveLength(1);
    expect(
      calls.filter((c) => c[0].endsWith('/server/providers')),
    ).toHaveLength(1);
    expect(calls.slice(2).map((c) => [c[1], c[0], c[2]])).toEqual([
      ['GET', '/web/api/v1/devices/desk/v1/providers', undefined],
      ['PUT', '/web/api/v1/devices/desk/v1/providers/p_1', JSON.stringify(req)],
      [
        'PUT',
        '/web/api/v1/devices/desk/v1/providers/p_1/route',
        '{"provider_id":"p_1","device_id":"desk","mode":"direct"}',
      ],
      [
        'DELETE',
        '/web/api/v1/devices/desk/v1/providers/p_1?revision=2',
        undefined,
      ],
      [
        'POST',
        '/web/api/v1/devices/desk/v1/providers/models',
        '{"provider_id":"p_1"}',
      ],
      [
        'POST',
        '/web/api/v1/devices/desk/v1/providers/test',
        '{"provider_id":"p_1","model":"m"}',
      ],
    ]);
  });

  it('falls back to the first online computer or server when no provider has a home there', async () => {
    const { d } = deps({
      fetch: gateway({
        '/web/api/v1/devices': [
          own('off', { online: false }),
          own('rack', { kind: 'server' }),
        ],
        '/web/api/v1/account/server/providers': kept,
      }),
    });
    expect(await createWebRift(d).providers('')).toMatchObject({ ok: true });
    expect(vi.mocked(d.fetch).mock.calls.map((c) => c[0])).toContain(
      '/web/api/v1/devices/rack/v1/providers',
    );
  });

  it('shows what the server keeps and changes nothing while no device is online', async () => {
    const { d } = deps({
      fetch: gateway({
        '/web/api/v1/devices': [
          own('lap', { online: false }),
          own('ph', { kind: 'phone' }),
        ],
        '/web/api/v1/account/server/providers': kept,
      }),
    });
    const rift = createWebRift(d);
    const r = await rift.providers('');
    expect(r).toMatchObject({
      ok: false,
      status: 404,
      error: expect.stringContaining('都不在线'),
    });
    const shown = (r as { data?: { provider: { id: string } }[] }).data;
    expect(shown?.map((v) => v.provider.id)).toEqual(['p_1', 'p_2', 'p_3']);
    expect(await rift.updateProvider('', 'p_1', {} as never)).toMatchObject({
      ok: false,
      status: 404,
    });
    expect(await rift.deleteProvider('', 'p_1', 1)).toMatchObject({
      ok: false,
      status: 404,
    });
    expect(await rift.testProvider('', {} as never)).toMatchObject({
      ok: false,
      status: 404,
    });
    expect(
      vi
        .mocked(d.fetch)
        .mock.calls.map((c) => c[1]?.method)
        .filter((m) => m !== 'GET'),
    ).toEqual([]);
  });

  it('looks again for a device when the one it went through stops answering', async () => {
    let deskUp = true;
    const { d } = deps({
      fetch: vi.fn(async (url: string) => {
        if (url === '/web/api/v1/devices')
          return json(200, deskUp ? [own('lap'), own('desk')] : [own('lap')]);
        if (url.endsWith('/server/providers')) return json(200, kept);
        if (url.includes('/devices/desk/') && !deskUp)
          return json(502, { error: '这台设备现在离线' });
        return json(200, { providers: [] });
      }),
    });
    const rift = createWebRift(d);
    expect(await rift.providers('')).toMatchObject({ ok: true });
    deskUp = false;
    expect(await rift.setProviderRoute('', 'p_1', {} as never)).toMatchObject({
      ok: false,
      status: 502,
    });
    expect(await rift.setProviderRoute('', 'p_1', {} as never)).toMatchObject({
      ok: true,
    });
    const paths = vi.mocked(d.fetch).mock.calls.map((c) => c[0]);
    expect(paths.at(-1)).toBe('/web/api/v1/devices/lap/v1/providers/p_1/route');
    expect(paths.filter((p) => p === '/web/api/v1/devices')).toHaveLength(2);
  });

  it('looks again when no device was online, or it was asked before logging in', async () => {
    let state: 'out' | 'none' | 'up' = 'out';
    const { d } = deps({
      fetch: vi.fn(async (url: string) => {
        if (state === 'out') return json(401, { error: '请先登录' });
        if (url === '/web/api/v1/devices')
          return json(200, state === 'up' ? [own('lap')] : []);
        if (url.endsWith('/server/providers')) return json(200, kept);
        return json(200, { providers: [] });
      }),
    });
    const rift = createWebRift(d);
    expect(await rift.providers('')).toMatchObject({ ok: false });
    state = 'none';
    expect(await rift.providers('')).toMatchObject({ ok: false, status: 404 });
    state = 'up';
    expect(await rift.providers('')).toMatchObject({ ok: true });
    expect(vi.mocked(d.fetch).mock.calls.map((c) => c[0])).toContain(
      '/web/api/v1/devices/lap/v1/providers',
    );
  });

  it('never adds a provider from the web', async () => {
    const { d } = deps({
      fetch: gateway({ '/web/api/v1/devices': [own('lap')] }),
    });
    expect(
      await createWebRift(d).createProvider('', {
        kind: 'local_model',
      } as never),
    ).toMatchObject({ ok: false, status: 404 });
    expect(d.fetch).not.toHaveBeenCalled();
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

  it("changes a device's projects, chat folder, switches and name through the gateway", async () => {
    const { d } = deps({ fetch: vi.fn(async () => json(200, {})) });
    const rift = createWebRift(d);
    await rift.removeWorkdir('d1', '/home/a');
    await rift.chatRoot('d1');
    await rift.setChatRoot('d1', '/data/chats');
    await rift.setChatRoot('d1', '');
    await rift.deviceSettings('d1');
    await rift.setDeviceSettings('d1', { relay_providers: { p1: false } });
    await rift.server('PATCH', 'devices/d1', { name: '家里的 4090' });
    expect(
      vi
        .mocked(d.fetch)
        .mock.calls.map((c) => [c[0], c[1]?.method, c[1]?.body]),
    ).toEqual([
      ['/web/api/v1/devices/d1/v1/workdirs', 'DELETE', '{"path":"/home/a"}'],
      ['/web/api/v1/devices/d1/v1/chat-root', 'GET', undefined],
      ['/web/api/v1/devices/d1/v1/chat-root', 'PUT', '{"path":"/data/chats"}'],
      ['/web/api/v1/devices/d1/v1/chat-root', 'PUT', '{"path":""}'],
      ['/web/api/v1/devices/d1/v1/device-settings', 'GET', undefined],
      [
        '/web/api/v1/devices/d1/v1/device-settings',
        'PUT',
        '{"relay_providers":{"p1":false}}',
      ],
      [
        '/web/api/v1/account/server/devices/d1',
        'PATCH',
        '{"name":"家里的 4090"}',
      ],
    ]);
  });

  it('refuses account routes off the allowlist before sending', async () => {
    const { d } = deps();
    const r = await createWebRift(d).server('POST', 'token');
    expect(r).toEqual({ ok: false, status: 400, error: '不支持的操作' });
    expect(d.fetch).not.toHaveBeenCalled();
  });

  // A gateway whose answers can be turned off, on a clock moved by hand.
  const flaky = async () => {
    let at = 0;
    let n = 0;
    const waiting = new Map<number, { at: number; f: () => void }>();
    const net = { down: false };
    const { d } = deps({
      fetch: vi.fn(async (url: string) => {
        if (net.down) throw new TypeError('offline');
        return url.endsWith('/events')
          ? new Response(new ReadableStream(), { status: 200 })
          : json(200, { logged_in: true });
      }),
      setTimeout: (f, ms) => {
        waiting.set(++n, { at: at + ms, f });
        return n;
      },
      clearTimeout: (t) => void waiting.delete(t as number),
    });
    const pass = async (ms: number) => {
      const end = at + ms;
      for (;;) {
        const next = [...waiting]
          .filter(([, w]) => w.at <= end)
          .sort((a, b) => a[1].at - b[1].at)[0];
        if (!next) break;
        waiting.delete(next[0]);
        at = next[1].at;
        next[1].f();
        await flush();
      }
      at = end;
    };
    const rift = createWebRift(d);
    const seen: Connection[] = [];
    const stop = rift.subscribe(
      () => {},
      (c) => seen.push(c),
    );
    await flush();
    return { rift, net, seen, pass, stop, waiting };
  };

  it('reports the connection down once rift-server has not answered for a while, and up when it does', async () => {
    const { rift, net, seen, pass } = await flaky();
    expect(seen).toEqual(['connecting', 'up']);
    net.down = true;
    await rift.devices();
    await pass(3_900);
    expect(seen).toEqual(['connecting', 'up']);
    await pass(200);
    expect(seen).toEqual(['connecting', 'up', 'down']);
    // However long the outage, it keeps asking.
    await pass(60_000);
    net.down = false;
    await pass(3_000);
    expect(seen).toEqual(['connecting', 'up', 'down', 'up']);
  });

  it('stays up while only some requests fail', async () => {
    const { rift, net, seen, pass, waiting } = await flaky();
    for (let i = 0; i < 10; i++) {
      net.down = true;
      await rift.devices();
      net.down = false;
      await rift.devices();
      await pass(1_000);
    }
    await pass(60_000);
    expect(seen).toEqual(['connecting', 'up']);
    expect(waiting.size).toBe(0);
  });

  it('says so at once when rift-server does not answer from the start', async () => {
    const { rift, net, stop, pass } = await flaky();
    stop();
    net.down = true;
    const seen: Connection[] = [];
    rift.subscribe(
      () => {},
      (c) => seen.push(c),
    );
    await flush();
    expect(seen).toEqual(['connecting', 'down']);
    net.down = false;
    await pass(3_000);
    expect(seen).toEqual(['connecting', 'down', 'up']);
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

  it('opens a page of a device in a tab of its own, through the server', async () => {
    const tab = { go: vi.fn(), close: vi.fn() };
    const fetch = vi.fn(async (_url: string, _init?: RequestInit) =>
      Response.json({ path: '/preview/ab/x?y=1', expires_at: '' }),
    );
    const { d } = deps({ tab: () => tab, fetch });
    const rift = createWebRift(d);
    expect(
      await rift.openPreview!('box', 'http://localhost:3000/x?y=1'),
    ).toBeNull();
    expect(fetch.mock.calls[0][0]).toBe('/web/api/v1/account/server/previews');
    expect(JSON.parse(String(fetch.mock.calls[0][1]?.body))).toEqual({
      device_id: 'box',
      port: 3000,
      path: '/x?y=1',
    });
    expect(tab.go).toHaveBeenCalledWith('https://rift.test/preview/ab/x?y=1');

    fetch.mockImplementation(async () =>
      Response.json({ error: '这个端口没有服务在运行' }, { status: 502 }),
    );
    expect(await rift.openPreview!('box', 'http://localhost:3000/')).toBe(
      '这个端口没有服务在运行',
    );
    expect(tab.close).toHaveBeenCalledTimes(1);

    fetch.mockClear();
    expect(await rift.openPreview!('box', 'https://localhost/')).toContain(
      'https',
    );
    const blocked = createWebRift(deps({ fetch }).d);
    expect(await blocked.openPreview!('box', 'http://localhost/')).toContain(
      '浏览器拦住了',
    );
    expect(fetch).not.toHaveBeenCalled();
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

  it('sends a file that was picked once more, to another device', async () => {
    const to: string[] = [];
    const fetch = vi.fn(async (url: unknown) => {
      to.push(String(url));
      return json(200, {
        id: `a${to.length}`,
        name: 'a.txt',
        size: 5,
        mime: 'text/plain',
        kind: 'file',
      });
    });
    const { d } = deps({
      fetch: fetch as never,
      pickFiles: async () => [new File(['hello'], 'a.txt')],
    });
    const rift = createWebRift(d);
    const r = await rift.pickAttachments('d1', '', 5);
    const again = await rift.uploadAgain('d2', '', r?.uploaded[0].held ?? '');
    expect(again).toMatchObject({ ok: true, data: { id: 'a2' } });
    expect(to[1]).toContain('/d2/');
    expect(await rift.uploadAgain('d2', '', 'held-99')).toMatchObject({
      ok: false,
      error: '读不到这个文件了，请移除后重新添加',
    });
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
