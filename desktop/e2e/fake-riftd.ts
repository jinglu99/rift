import http from 'node:http';
import type { Device, Info } from '../../shared/types';

// A stand-in for the local riftd's join flow, so the settings page can be driven without a
// real rift-server. It answers only what the window asks for on the way to joining.
export type FakeRiftd = {
  // Links received by POST /v1/join, in order.
  joins: string[];
  close: () => Promise<void>;
};

export const fakeServer = 'https://rift.example.com';
export const goodLink = `${fakeServer}#GOOD-CODE`;

export function startFakeRiftd(socket: string): Promise<FakeRiftd> {
  const info: Info = {
    device_id: '',
    name: 'desk',
    owner: '',
    platform: 'darwin/arm64',
    riftd_version: '0.0.0-fake',
    protocol: 1,
    agents: [{ kind: 'claude-code', installed: true, logged_in: true }],
    workdirs: [],
    load: { cpu: 0.1, mem_used: 1, mem_total: 4, disk: 0.2, running_tasks: 0 },
  };
  const joins: string[] = [];
  const json = (res: http.ServerResponse, status: number, body: unknown) => {
    res.writeHead(status, { 'Content-Type': 'application/json' });
    res.end(JSON.stringify(body));
  };
  const server = http.createServer((req, res) => {
    const route = `${req.method} ${req.url?.split('?')[0]}`;
    if (route === 'GET /v1/events') {
      res.writeHead(200, { 'Content-Type': 'text/event-stream' });
      res.write(': ok\n\n');
      return;
    }
    if (route === 'GET /v1/info') return json(res, 200, info);
    if (route === 'GET /v1/workdirs') return json(res, 200, []);
    if (route === 'GET /v1/devices') {
      const me: Device = { info, online: true, local: true };
      return json(res, 200, [me]);
    }
    if (route === 'POST /v1/join') {
      let text = '';
      req.on('data', (c) => (text += c));
      req.on('end', () => {
        const link = (JSON.parse(text) as { link: string }).link;
        joins.push(link);
        if (info.server_url)
          return json(res, 409, { error: `这台设备已经加入过 ${fakeServer}` });
        if (link !== goodLink)
          return json(res, 422, {
            error: '加入码无效或已过期，请重新生成',
          });
        info.server_url = fakeServer;
        json(res, 200, info);
      });
      return;
    }
    json(res, 404, { error: 'not found' });
  });
  return new Promise((resolve) =>
    server.listen(socket, () =>
      resolve({
        joins,
        close: () =>
          new Promise((r) => {
            server.closeAllConnections();
            server.close(() => r());
          }),
      }),
    ),
  );
}
