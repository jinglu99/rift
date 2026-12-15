import { type Fetch, httpClient, RiftError } from './client';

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
      headers: { Authorization: 'Local s3cret' },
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

  it('reports a rejected secret', async () => {
    const c = httpClient('http://x', 'wrong', reply(401, 'unauthorized\n'));
    const err = await c.devices().catch((e: RiftError) => e);
    expect(err).toBeInstanceOf(RiftError);
    expect((err as RiftError).status).toBe(401);
    expect((err as RiftError).message).toBe('unauthorized');
  });

  it('explains when the node cannot be reached', async () => {
    const f = jest.fn(async () => {
      throw new TypeError('Network request failed');
    });
    await expect(httpClient('http://x', 's', f).devices()).rejects.toThrow(
      '连不上手机里的 Rift',
    );
  });
});
