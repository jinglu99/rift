import http from 'node:http';
import type {
  Device,
  DeviceSettings,
  Info,
  LocalAccount,
  LocalLoginRequest,
  UpdateStatus,
} from '../../shared/types';

// A stand-in for the local riftd's account routes, so the login page's error, account-switch and
// offline paths can be driven without a real rift-server.
export type FakeRiftd = {
  // Bodies received by POST /v1/login, in order.
  logins: LocalLoginRequest[];
  account: LocalAccount;
  // The login of the account this device used last; logging in as another asks to confirm.
  previous: string;
  // Server routes the window reached, as "METHOD rest".
  server: string[];
  info: Info;
  settings: DeviceSettings;
  // What GET /v1/update answers; without it riftd is one that has no such route. POST requests go to updates.
  update?: UpdateStatus;
  updates: string[];
  close: () => Promise<void>;
};

export const fakeServer = 'https://rift.example.com';
export const fakePassword = 'right password';

export function startFakeRiftd(socket: string): Promise<FakeRiftd> {
  const info: Info = {
    device_id: 'n-desk',
    name: 'desk',
    owner: '',
    platform: 'darwin/arm64',
    riftd_version: '0.0.0-fake',
    service: { installed: false, managed_by: 'manual' },
    protocol: 1,
    agents: [{ kind: 'claude-code', installed: true, logged_in: true }],
    workdirs: [],
    load: { cpu: 0.1, mem_used: 1, mem_total: 4, disk: 0.2, running_tasks: 0 },
  };
  const fake: Omit<FakeRiftd, 'close'> = {
    logins: [],
    account: { logged_in: false, server_online: true },
    previous: '',
    server: [],
    info,
    settings: {},
    updates: [],
  };
  const json = (res: http.ServerResponse, status: number, body: unknown) => {
    res.writeHead(status, { 'Content-Type': 'application/json' });
    res.end(JSON.stringify(body));
  };
  const read = (req: http.IncomingMessage, then: (body: unknown) => void) => {
    let text = '';
    req.on('data', (c) => (text += c));
    req.on('end', () => then(text ? JSON.parse(text) : undefined));
  };
  const login = (res: http.ServerResponse, req: LocalLoginRequest) => {
    fake.logins.push(req);
    if (req.password !== fakePassword)
      return json(res, 401, { error: '登录名或密码不对' });
    if (fake.previous && fake.previous !== req.login && !req.confirm_switch)
      return json(res, 409, {
        error: '这台设备上次登录的是别的账号',
        switch_from: fake.previous,
      });
    fake.previous = req.login ?? '';
    fake.account = {
      logged_in: true,
      server_url: req.server_url ?? fakeServer,
      account: {
        user_id: `u-${req.login}`,
        login: req.login ?? '',
        display_name: req.login ?? '',
        is_admin: false,
        must_change_password: req.login === 'reset',
      },
      device_id: 'd-desk',
      server_online: true,
      token_expires_at: new Date(Date.now() + 3600_000).toISOString(),
    };
    json(res, 200, fake.account);
  };
  const server = http.createServer((req, res) => {
    const url = req.url ?? '';
    const route = `${req.method} ${url.split('?')[0]}`;
    if (route === 'GET /v1/events') {
      res.writeHead(200, { 'Content-Type': 'text/event-stream' });
      res.write(': ok\n\n');
      return;
    }
    if (route === 'GET /v1/info') return json(res, 200, info);
    if (route === 'GET /v1/projects') return json(res, 200, []);
    if (route === 'GET /v1/chat-root')
      return json(res, 200, { path: '/fake/Rift/chats', default: true });
    if (route === 'GET /v1/worktree-root')
      return json(res, 200, { path: '/fake/Rift/worktrees', default: true });
    if (route === 'GET /v1/tasks') return json(res, 200, []);
    if (route === 'GET /v1/devices') {
      const me: Device = { info, online: true, local: true, mine: true };
      return json(res, 200, [me]);
    }
    if (route === 'GET /v1/device-settings')
      return json(res, 200, fake.settings);
    if (route === 'PUT /v1/device-settings')
      return read(req, (b) => {
        Object.assign(fake.settings, b);
        json(res, 200, fake.settings);
      });
    if (route === 'GET /v1/update' && fake.update)
      return json(res, 200, fake.update);
    if (route.startsWith('POST /v1/update/') && fake.update) {
      fake.updates.push(route);
      if (route.endsWith('/install'))
        fake.update = { ...fake.update, state: 'installing' };
      return json(res, 202, fake.update);
    }
    if (route === 'GET /v1/account') return json(res, 200, fake.account);
    if (route === 'POST /v1/login')
      return read(req, (b) => login(res, b as LocalLoginRequest));
    if (route === 'POST /v1/logout') {
      fake.account = { logged_in: false, server_online: true };
      return json(res, 200, fake.account);
    }
    const srv = '/v1/account/server/';
    if (url.startsWith(srv)) {
      const rest = url.slice(srv.length);
      fake.server.push(`${req.method} ${rest}`);
      if (req.method === 'PUT' && rest === 'password')
        return read(req, (b) => {
          const { old_password } = b as { old_password: string };
          if (old_password !== fakePassword)
            return json(res, 403, { error: '现在的密码不对' });
          fake.account.account!.must_change_password = false;
          json(res, 200, {});
        });
      if (req.method === 'GET' && rest === 'devices')
        return json(res, 200, [
          {
            device_id: 'd-desk',
            name: 'desk',
            kind: 'computer',
            platform: 'darwin/arm64',
            node_id: 'n-desk',
            created_at: new Date().toISOString(),
            last_seen_at: new Date().toISOString(),
            current: true,
          },
        ]);
      if (req.method === 'GET') return json(res, 200, []);
      return json(res, 503, { error: '服务端暂时连不上' });
    }
    json(res, 404, { error: 'not found' });
  });
  return new Promise((resolve) =>
    server.listen(socket, () =>
      resolve(
        Object.assign(fake, {
          close: () =>
            new Promise<void>((r) => {
              server.closeAllConnections();
              server.close(() => r());
            }),
        }),
      ),
    ),
  );
}
