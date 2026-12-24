import { routes } from '@shared/routes';

import { type Fetch, httpClient, RiftError, type UploadXhr } from './client';

const reply = (status: number, body: string) =>
  jest.fn(
    async (..._a: Parameters<typeof fetch>) => new Response(body, { status }),
  );

describe('httpClient', () => {
  it('sends the launch secret and returns the device list', async () => {
    const f = reply(200, '[{"online":true}]');
    const list = await httpClient('http://127.0.0.1:9', 's3cret', f).devices();
    expect(list).toEqual([{ online: true }]);
    expect(f.mock.calls[0][0]).toBe('http://127.0.0.1:9/v1/devices');
    expect(f.mock.calls[0][1]).toEqual({
      method: 'GET',
      headers: { Authorization: 'Local s3cret' },
      body: undefined,
    });
  });

  it('surfaces the error message from the node', async () => {
    const c = httpClient(
      'http://x',
      's',
      reply(502, '{"error":"服务端不可用"}'),
    );
    await expect(c.devices()).rejects.toEqual(
      new RiftError(502, '服务端不可用'),
    );
  });

  describe('uploading', () => {
    const setup = () => {
      const xhr = {
        status: 0,
        responseText: '',
        upload: { onprogress: null },
        onload: null,
        onerror: null,
        onabort: null,
        open: jest.fn(),
        setRequestHeader: jest.fn(),
        send: jest.fn(),
        abort: jest.fn(),
      } as unknown as jest.Mocked<UploadXhr>;
      const c = httpClient(
        'http://x',
        's',
        reply(200, ''),
        undefined,
        () => xhr,
      );
      const file = {
        uri: 'file:///a',
        name: "图 1('a').png",
        mime: '',
        size: 3,
      };
      return { xhr, c, file };
    };

    it('sends the file itself with its name, and says how far it is', async () => {
      const { xhr, c, file } = setup();
      const parts: number[] = [];
      const got = c.upload('n/A', 't1', file, {
        onProgress: (p) => parts.push(p),
      });
      expect(xhr.open).toHaveBeenCalledWith(
        'POST',
        'http://x/v1/devices/n%2FA/v1/tasks/t1/attachments',
      );
      expect(xhr.setRequestHeader.mock.calls).toEqual([
        ['Authorization', 'Local s'],
        ['Content-Type', 'application/octet-stream'],
        [
          'Content-Disposition',
          "attachment; filename*=UTF-8''%E5%9B%BE%201%28%27a%27%29.png",
        ],
        ['X-Filename', "图 1('a').png"],
      ]);
      expect(xhr.send).toHaveBeenCalledWith({ uri: 'file:///a' });
      xhr.upload.onprogress!({ loaded: 1, total: 4 });
      xhr.upload.onprogress!({ loaded: 1, total: 0 });
      expect(parts).toEqual([0.25]);
      xhr.status = 200;
      xhr.responseText = '{"id":"a1"}';
      xhr.onload!();
      await expect(got).resolves.toEqual({ id: 'a1' });
    });

    it('goes ahead of a task to where the next one finds it', () => {
      const { xhr, c, file } = setup();
      void c.upload('nA', '', file);
      expect(xhr.open).toHaveBeenCalledWith(
        'POST',
        'http://x/v1/devices/nA/v1/attachments',
      );
    });

    it('fails with what the device says, and when it is cut off or called off', async () => {
      const a = setup();
      const refused = a.c.upload('nA', 't1', a.file);
      a.xhr.status = 413;
      a.xhr.responseText = '{"error":"图片不能超过 5 MB"}';
      a.xhr.onload!();
      await expect(refused).rejects.toEqual(
        new RiftError(413, '图片不能超过 5 MB'),
      );
      const b = setup();
      const cut = b.c.upload('nA', 't1', b.file);
      b.xhr.onerror!();
      await expect(cut).rejects.toThrow('上传中断了');
      const d = setup();
      const stop = new AbortController();
      void d.c.upload('nA', 't1', d.file, { signal: stop.signal });
      stop.abort();
      expect(d.xhr.abort).toHaveBeenCalled();
    });
  });

  it('reports a rejected secret', async () => {
    const c = httpClient('http://x', 'wrong', reply(401, 'unauthorized\n'));
    const err = await c.devices().catch((e: RiftError) => e);
    expect(err).toBeInstanceOf(RiftError);
    expect((err as RiftError).status).toBe(401);
    expect((err as RiftError).message).toBe('unauthorized');
  });

  it('says that a device is too old for what it has never heard of', async () => {
    const old = httpClient('http://x', 's', reply(404, '404 page not found\n'));
    await expect(old.run(routes.rewindOptions('nA', 't1', 3))).rejects.toEqual(
      new RiftError(404, '这台设备的 Rift 版本太旧，更新后才能用'),
    );
    const gone = httpClient(
      'http://x',
      's',
      reply(404, '{"error":"没有这个任务"}'),
    );
    await expect(gone.run(routes.rewindOptions('nA', 't1', 3))).rejects.toThrow(
      '没有这个任务',
    );
  });

  it('explains when the node cannot be reached', async () => {
    const f = jest.fn(async () => {
      throw new TypeError('Network request failed');
    });
    await expect(httpClient('http://x', 's', f).devices()).rejects.toThrow(
      '连不上手机里的 Rift',
    );
  });

  it("loads a task's history from its device with the secret", async () => {
    const f = reply(200, 'null');
    const c = httpClient('http://x', 's', f, () => {
      throw new Error('no stream in this test');
    });
    await c
      .events(
        'n/A',
        () => {},
        () => {},
      )
      .loadHistory('t 1');
    expect(f.mock.calls[0][0]).toBe(
      'http://x/v1/devices/n%2FA/v1/tasks/t%201/events?before=0&limit=100&carry=1',
    );
    expect(f.mock.calls[0][1]).toMatchObject({
      method: 'GET',
      headers: { Authorization: 'Local s' },
    });
    await c
      .events(
        'n/A',
        () => {},
        () => {},
      )
      .loadEarlier('t 1', 42);
    expect(f.mock.calls[1][0]).toBe(
      'http://x/v1/devices/n%2FA/v1/tasks/t%201/events?before=42&limit=100',
    );
    const denied = httpClient(
      'http://x',
      's',
      reply(403, '{"error":"没有权限"}'),
    );
    await expect(
      denied
        .events(
          'nA',
          () => {},
          () => {},
        )
        .loadHistory('t1'),
    ).rejects.toThrow('没有权限');
  });

  it('answers a permission request on the right device and task', async () => {
    const f = reply(200, '{"decision":"allow","reason":"user"}');
    const c = httpClient('http://x', 's', f);
    const res = await c.respond('n/A', 't 1', 'r1', { decision: 'allow' });
    expect(res).toEqual({ decision: 'allow', reason: 'user' });
    expect(f.mock.calls[0][0]).toBe(
      'http://x/v1/devices/n%2FA/v1/tasks/t%201/permissions/r1',
    );
    expect(f.mock.calls[0][1]).toEqual({
      method: 'POST',
      headers: { Authorization: 'Local s', 'Content-Type': 'application/json' },
      body: '{"decision":"allow"}',
    });
  });

  it('sends a message and an interrupt to the task on its device', async () => {
    const f = reply(202, '{}');
    const c = httpClient('http://x', 's', f);
    await c.send('nA', 't1', { text: '再跑一遍测试', client_msg_id: 'm1' });
    await c.interrupt('nA', 't1');
    expect(f.mock.calls.map((x) => [x[0], x[1]?.method, x[1]?.body])).toEqual([
      [
        'http://x/v1/devices/nA/v1/tasks/t1/messages',
        'POST',
        '{"text":"再跑一遍测试","client_msg_id":"m1"}',
      ],
      ['http://x/v1/devices/nA/v1/tasks/t1/interrupt', 'POST', undefined],
    ]);
  });

  it('renames, controls steps, manages the queue of and archives a task on its device', async () => {
    const f = reply(200, '{}');
    const c = httpClient('http://x', 's', f);
    await c.setTitle('nA', 't1', '新名字');
    await c.stepAction('nA', 't1', 'u/1', 'stop');
    await c.stepAction('nA', 't1', 'u1', 'background');
    await c.queued('nA', 't1', 'q1', { edit: '改过' });
    await c.queued('nA', 't1', 'q1', 'steer');
    await c.queued('nA', 't1', 'q1', 'withdraw');
    await c.resumeQueue('nA', 't1');
    await c.projects('nA');
    await c.archive('nA', 't1');
    const t = 'http://x/v1/devices/nA/v1/tasks/t1';
    expect(f.mock.calls.map((x) => [x[0], x[1]?.method, x[1]?.body])).toEqual([
      [`${t}/title`, 'PUT', '{"title":"新名字"}'],
      [`${t}/steps/u%2F1/stop`, 'POST', undefined],
      [`${t}/steps/u1/background`, 'POST', undefined],
      [`${t}/queue/q1`, 'PUT', '{"text":"改过"}'],
      [`${t}/queue/q1/steer`, 'POST', undefined],
      [`${t}/queue/q1`, 'DELETE', undefined],
      [`${t}/queue/resume`, 'POST', undefined],
      ['http://x/v1/devices/nA/v1/projects', 'GET', undefined],
      [`${t}/archive`, 'POST', '{"delete_chat_folder":true}'],
    ]);
  });

  it('pins, unarchives and deletes a task on its device', async () => {
    const f = reply(200, '{}');
    const c = httpClient('http://x', 's', f);
    await c.setPinned('nA', 't1', true);
    await c.setPinned('nA', 't1', false);
    await c.unarchive('nA', 't1');
    await c.deleteTask('nA', 't 1');
    await c.deleteTask('nA', 't1', { stopBackground: true });
    await c.worktreeStatus('nA', 't1');
    const t = 'http://x/v1/devices/nA/v1/tasks/t1';
    expect(f.mock.calls.map((x) => [x[0], x[1]?.method, x[1]?.body])).toEqual([
      [`${t}/pinned`, 'PUT', '{"pinned":true}'],
      [`${t}/pinned`, 'PUT', '{"pinned":false}'],
      [`${t}/unarchive`, 'POST', undefined],
      ['http://x/v1/devices/nA/v1/tasks/t%201', 'DELETE', undefined],
      [`${t}?stop_background=1`, 'DELETE', undefined],
      [`${t}/worktree-status`, 'GET', undefined],
    ]);
  });

  it('asks the server which devices the account can reach', async () => {
    const f = reply(200, '[{"device_id":"nA"}]');
    const list = await httpClient('http://x', 's', f).accessibleDevices();
    expect(list).toEqual([{ device_id: 'nA' }]);
    expect(f.mock.calls[0][0]).toBe(
      'http://x/v1/account/server/accessible-devices',
    );
  });

  it('reads workdirs and creates a task on the chosen device', async () => {
    const f = jest
      .fn<Promise<Response>, Parameters<Fetch>>()
      .mockResolvedValueOnce(new Response('["/w/rift"]', { status: 200 }))
      .mockResolvedValueOnce(
        new Response('{"id":"t9","status":"running"}', { status: 200 }),
      );
    const c = httpClient('http://x', 's', f);
    expect(await c.workdirs('nA')).toEqual(['/w/rift']);
    const req = {
      workdir: '/w/rift',
      agent: 'claude-code' as const,
      permission_mode: 'ask' as const,
      prompt: '修 bug',
      client_msg_id: 'm1',
    };
    expect(await c.createTask('nA', req)).toMatchObject({ id: 't9' });
    expect(f.mock.calls.map((x) => [x[0], x[1]?.method, x[1]?.body])).toEqual([
      ['http://x/v1/devices/nA/v1/workdirs', 'GET', undefined],
      ['http://x/v1/devices/nA/v1/tasks', 'POST', JSON.stringify(req)],
    ]);
  });

  it('keeps the earlier decision when an answer comes too late', async () => {
    const c = httpClient(
      'http://x',
      's',
      reply(409, '{"decision":"deny","reason":"user","error":"已经处理过了"}'),
    );
    const err = (await c
      .respond('n', 't', 'r', { decision: 'allow' })
      .catch((e: unknown) => e)) as RiftError;
    expect(err.status).toBe(409);
    expect(err.message).toBe('已经处理过了');
    expect(err.body).toEqual({
      decision: 'deny',
      reason: 'user',
      error: '已经处理过了',
    });
  });
});
