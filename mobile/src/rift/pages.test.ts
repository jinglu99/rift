import type { Route } from '@shared/routes';
import { Alert, type AlertButton, Linking, Platform } from 'react-native';

import type { RiftClient } from './client';
import { local, resetLocal } from './local';
import { openPage, setViaServer } from './pages';

const mockToast = jest.fn();
jest.mock('@/components/toast', () => ({
  toast: (t: string) => void mockToast(t),
}));

const on = (os: 'android' | 'ios') => jest.replaceProperty(Platform, 'OS', os);
let opened: string[];
beforeEach(() => {
  opened = [];
  mockToast.mockReset();
  resetLocal();
  jest.spyOn(Linking, 'openURL').mockImplementation(async (url) => {
    opened.push(url);
  });
});
afterEach(() => jest.restoreAllMocks());

function client(answer: (r: Route) => unknown) {
  const run = jest.fn(async (r: Route) => answer(r));
  return { run, client: { run } as unknown as RiftClient };
}
const map = (local: number) => () => ({
  id: 'm',
  device_id: 'box',
  port: 3000,
  local_port: local,
});

it("opens another device's page in the browser once its port is reachable here", async () => {
  on('android');
  const c = client(map(3000));
  await openPage(c.client, 'box', 'http://localhost:3000/a?b=1');
  expect(c.run.mock.calls).toEqual([
    [
      {
        method: 'POST',
        path: '/v1/port-maps',
        body: { device_id: 'box', port: 3000 },
      },
    ],
  ]);
  expect(opened).toEqual(['http://localhost:3000/a?b=1']);
  expect(mockToast).not.toHaveBeenCalled();
});

it('says which task it is a page of, and that it is https', async () => {
  on('android');
  const c = client(map(3000));
  await openPage(c.client, 'box', 'https://localhost:3000/', 't1');
  expect(c.run.mock.calls[0][0].body).toEqual({
    device_id: 'box',
    port: 3000,
    task_id: 't1',
    https: true,
  });
});

it('says so when it had to take another port', async () => {
  on('android');
  await openPage(client(map(41000)).client, 'box', 'http://0.0.0.0:3000/');
  expect(opened).toEqual(['http://127.0.0.1:41000/']);
  expect(mockToast).toHaveBeenCalledWith('手机的 3000 端口被占用，改用 41000');
});

it('stays in the app and says why when the page cannot be reached', async () => {
  on('android');
  const c = client(() => {
    throw new Error('这个端口没有服务在运行');
  });
  await openPage(c.client, 'box', 'http://localhost:3000');
  expect(opened).toEqual([]);
  expect(mockToast).toHaveBeenCalledWith('这个端口没有服务在运行');
});

it('asks for nothing for pages of the network', async () => {
  const c = client(map(3000));
  for (const os of ['android', 'ios'] as const) {
    on(os);
    await openPage(c.client, 'box', 'https://example.com/');
  }
  expect(opened).toEqual(['https://example.com/', 'https://example.com/']);
  expect(c.run).not.toHaveBeenCalled();
});

describe('through the server', () => {
  const press = (label: string) =>
    jest
      .spyOn(Alert, 'alert')
      .mockImplementation((_t, _m, buttons) =>
        (buttons as AlertButton[]).find((b) => b.text === label)!.onPress!(),
      );
  const server = () => {
    const run = jest.fn(async (_r: Route) => ({
      path: '/preview/ab/a?b=1',
      expires_at: '',
    }));
    return {
      run,
      client: {
        run,
        account: async () => ({ server_url: 'https://rift.test/' }),
      } as unknown as RiftClient,
    };
  };

  it('is how iPad and iPhone open one, having said once who can see it', async () => {
    on('ios');
    const asked = press('打开');
    const c = server();
    await openPage(c.client, 'box', 'http://localhost:3000/a?b=1');
    await openPage(c.client, 'box', 'http://localhost:3000/a?b=1');
    expect(c.run.mock.calls[0]).toEqual([
      {
        method: 'POST',
        path: '/v1/account/server/previews',
        body: { device_id: 'box', port: 3000, path: '/a?b=1' },
      },
    ]);
    expect(opened).toEqual([
      'https://rift.test/preview/ab/a?b=1',
      'https://rift.test/preview/ab/a?b=1',
    ]);
    expect(asked).toHaveBeenCalledTimes(1);
  });

  it('opens nothing when that is refused, and asks again', async () => {
    on('ios');
    const asked = press('取消');
    const c = server();
    await openPage(c.client, 'box', 'http://localhost:3000/');
    await openPage(c.client, 'box', 'http://localhost:3000/');
    expect(asked).toHaveBeenCalledTimes(2);
    expect(c.run).not.toHaveBeenCalled();
    expect(opened).toEqual([]);
  });

  it('is a choice on Android', async () => {
    on('android');
    press('打开');
    const c = server();
    setViaServer(true);
    expect(local.getItem('rift.pages.server')).toBe('on');
    await openPage(c.client, 'box', 'http://localhost:3000/');
    expect(opened).toEqual(['https://rift.test/preview/ab/a?b=1']);
    setViaServer(false);
    await openPage(client(map(3000)).client, 'box', 'http://localhost:3000/');
    expect(opened[1]).toBe('http://localhost:3000/');
  });

  it('says why not, also for https pages', async () => {
    on('ios');
    press('打开');
    const c = server();
    c.run.mockRejectedValue(new Error('这台设备现在离线'));
    await openPage(c.client, 'box', 'http://localhost:3000/');
    await openPage(c.client, 'box', 'https://localhost:3000/');
    expect(mockToast.mock.calls).toEqual([
      ['这台设备现在离线'],
      ['https 的本机网页不能经服务端打开'],
    ]);
    expect(opened).toEqual([]);
  });
});
