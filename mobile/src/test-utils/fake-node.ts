import type { Fetch } from '@/rift/client';
import type { NodeAddress, RiftNode } from '@/rift/node';

export type Reply = { status: number; body?: unknown };
type Route = (body: unknown) => Reply;

const addr: NodeAddress = { url: 'http://127.0.0.1:5', secret: 's' };

// A node whose loopback API is answered by per-route handlers the test sets up.
export function fakeNode(routes: Record<string, Route>) {
  const calls: { route: string; body: unknown }[] = [];
  const node = {
    start: jest.fn<Promise<NodeAddress>, []>(() => Promise.resolve(addr)),
    resume: jest.fn(),
  } satisfies RiftNode;
  const fetch: Fetch = async (url, init) => {
    const route = `${init.method} ${url.slice(addr.url.length)}`;
    const body = init.body ? JSON.parse(String(init.body)) : undefined;
    calls.push({ route, body });
    const h = routes[route];
    const r: Reply = h ? h(body) : { status: 404, body: { error: 'no route' } };
    const text = r.body === undefined ? '' : JSON.stringify(r.body);
    return {
      ok: r.status >= 200 && r.status < 300,
      status: r.status,
      text: async () => text,
    } as Response;
  };
  return {
    node,
    fetch,
    calls,
    sent: (route: string) =>
      calls.filter((c) => c.route === route).map((c) => c.body),
  };
}
