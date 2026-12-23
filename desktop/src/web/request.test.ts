import { describe, expect, it, vi } from 'vitest';
import { routes } from '../../../shared/routes';
import { WebClient, webUrl } from './request';

const json = (status: number, body: unknown) =>
  new Response(body === undefined ? null : JSON.stringify(body), { status });

describe('webUrl', () => {
  it.each([
    ['/v1/account', '/web/api/v1/account'],
    ['/v1/login', '/web/api/v1/login'],
    ['/v1/devices', '/web/api/v1/devices'],
    ['/v1/account/server/users', '/web/api/v1/account/server/users'],
    ['/v1/devices/d1/v1/tasks?x=1', '/web/api/v1/devices/d1/v1/tasks?x=1'],
    ['/v1/info', null],
    ['/v1/projects', null],
    ['/v1/workdirs', null],
    ['/v1/providers', null],
    ['/v1/tasks/t1/messages', null],
    ['/v1/account/direct', null],
  ])('%s', (path, want) => expect(webUrl(path)).toBe(want));
});

describe('WebClient', () => {
  it('sends writes with the anti-forgery header and JSON body', async () => {
    const f = vi.fn(async () => json(200, { id: 't1' }));
    const c = new WebClient(f);
    const r = await c.request(
      routes.send('d1', 't1', { text: 'hi', client_msg_id: 'm' }),
    );
    expect(r).toEqual({ ok: true, status: 200, data: { id: 't1' } });
    expect(f).toHaveBeenCalledWith(
      '/web/api/v1/devices/d1/v1/tasks/t1/messages',
      {
        credentials: 'same-origin',
        method: 'POST',
        headers: { 'X-Rift-Web': '1', 'Content-Type': 'application/json' },
        body: JSON.stringify({ text: 'hi', client_msg_id: 'm' }),
      },
    );
  });

  it('sends reads without the header', async () => {
    const f = vi.fn(async () => json(200, []));
    await new WebClient(f).request(routes.devices());
    expect(f).toHaveBeenCalledWith('/web/api/v1/devices', {
      credentials: 'same-origin',
      method: 'GET',
      headers: {},
      body: undefined,
    });
  });

  it('answers this-computer routes itself without asking the server', async () => {
    const f = vi.fn();
    const r = await new WebClient(f).request(routes.projects(''));
    expect(r.ok).toBe(false);
    expect(r.status).toBe(404);
    expect(f).not.toHaveBeenCalled();
  });

  it('passes on the error riftd or the gateway gave', async () => {
    const c = new WebClient(async () =>
      json(403, { error: '只有设备主人能这样做' }),
    );
    expect(await c.request(routes.interrupt('d1', 't1'))).toEqual({
      ok: false,
      status: 403,
      error: '只有设备主人能这样做',
      data: { error: '只有设备主人能这样做' },
    });
    const bad = new WebClient(
      async () => new Response('bad gateway', { status: 502 }),
    );
    expect(await bad.request(routes.devices())).toEqual({
      ok: false,
      status: 502,
      error: '服务端 502: bad gateway',
    });
  });

  it('reports whether rift-server answers', async () => {
    const seen: boolean[] = [];
    let fail = true;
    const c = new WebClient(
      async () => {
        if (fail) throw new TypeError('Failed to fetch');
        return json(204, undefined);
      },
      (up) => seen.push(up),
    );
    expect(await c.request(routes.logout())).toEqual({
      ok: false,
      status: 0,
      error: '连不上 Rift 服务端',
    });
    fail = false;
    expect(await c.request(routes.logout())).toEqual({
      ok: true,
      status: 204,
      data: undefined,
    });
    expect(seen).toEqual([false, true]);
  });

  it('uploads a file as multipart form data', async () => {
    const f = vi.fn(async (_url: string, _init?: RequestInit) =>
      json(200, { id: 'a1' }),
    );
    await new WebClient(f).upload(routes.attachmentUpload('d1', ''), {
      name: 'a.txt',
      mime: 'text/plain',
      data: new TextEncoder().encode('hello'),
    });
    const [url, init] = f.mock.calls[0];
    expect(url).toBe('/web/api/v1/devices/d1/v1/attachments');
    expect(init?.headers).toEqual({ 'X-Rift-Web': '1' });
    const file = (init!.body as FormData).get('file') as File;
    expect(file.name).toBe('a.txt');
    expect(await file.text()).toBe('hello');
  });

  it('downloads bytes with their type', async () => {
    const c = new WebClient(
      async () =>
        new Response(new Uint8Array([1, 2]), {
          status: 200,
          headers: { 'Content-Type': 'image/png' },
        }),
    );
    const r = await c.download(routes.readAttachment('d1', 't1', 'a1').path);
    expect(r).toEqual({
      ok: true,
      status: 200,
      data: { mime: 'image/png', data: new Uint8Array([1, 2]) },
    });
  });
});
