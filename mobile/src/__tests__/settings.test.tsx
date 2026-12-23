import { fireEvent } from '@testing-library/react-native';
import { screen } from 'expo-router/testing-library';

import type { AccountDevice, Device } from '@shared/types';
import { RiftProvider } from '@/rift/session';
import { loggedIn } from '@/test-utils/fake-client';
import { fakeNode, type Reply } from '@/test-utils/fake-node';
import { openPages, tablet } from '@/test-utils/pages';

// The event streams of the devices, which say nothing here.
class Silent {
  open() {}
  setRequestHeader() {}
  send() {}
  abort() {}
}
beforeAll(() => Object.assign(globalThis, { XMLHttpRequest: Silent }));

function mine(
  name: string,
  kind: AccountDevice['kind'],
  over: Partial<AccountDevice> = {},
): AccountDevice {
  return {
    device_id: `d-${name}`,
    name,
    kind,
    platform: 'linux/amd64',
    node_id: `n-${name}`,
    created_at: '2026-12-01T00:00:00Z',
    last_seen_at: new Date(Date.now() - 3 * 3600_000).toISOString(),
    current: false,
    ...over,
  };
}

function seen(nodeId: string): Device {
  return {
    online: true,
    local: false,
    info: {
      device_id: nodeId,
      name: nodeId,
      owner: 'jinglu',
      platform: 'linux/amd64',
      riftd_version: '0.1.1',
      service: { installed: false, managed_by: 'manual' },
      protocol: 1,
      agents: [],
      workdirs: [],
      load: { cpu: 0, mem_used: 0, mem_total: 0, disk: 0, running_tasks: 0 },
    },
  };
}

function phone(routes: Record<string, (body: unknown) => Reply> = {}) {
  let list = [
    mine('Pixel', 'phone', { current: true }),
    mine('MacBook', 'computer', { device_id: 'n-MacBook' }),
    mine('box', 'server'),
  ];
  let account = loggedIn;
  const p = fakeNode({
    'GET /v1/account': () => ({ status: 200, body: account }),
    'GET /v1/devices': () => ({ status: 200, body: [seen('n-MacBook')] }),
    'GET /v1/account/server/devices': () => ({ status: 200, body: list }),
    'DELETE /v1/account/server/devices/d-box': () => {
      list = list.filter((d) => d.name !== 'box');
      return { status: 204 };
    },
    'POST /v1/logout': () => {
      account = { logged_in: false, server_online: false };
      return { status: 204 };
    },
    ...routes,
  });
  return p;
}

const open = (
  p: ReturnType<typeof fakeNode>,
  url: string,
  size?: readonly [number, number],
) =>
  openPages(
    ({ children }) => (
      <RiftProvider node={p.node} fetch={p.fetch}>
        {children}
      </RiftProvider>
    ),
    { url, size },
  );

describe('settings', () => {
  it('leads from the list to each page and back', async () => {
    await open(phone(), '/settings');
    await fireEvent.press(screen.getByRole('link', { name: '账号，景路' }));
    expect(screen).toHavePathname('/settings/account');
    expect(screen.getByText('jinglu')).toBeOnTheScreen();
    expect(screen.getByText('https://rift.example.com')).toBeOnTheScreen();
    await fireEvent.press(screen.getByLabelText('返回'));
    await fireEvent.press(screen.getByRole('link', { name: /关于/ }));
    expect(screen).toHavePathname('/settings/about');
    await fireEvent.press(screen.getByLabelText('返回'));
    await fireEvent.press(screen.getByLabelText('返回'));
    expect(screen).toHavePathname('/');
  });

  it('shows the list and a page side by side where there is room', async () => {
    await open(phone(), '/settings', tablet);
    // The account is open when nothing was chosen.
    expect(screen.getByText('退出登录')).toBeOnTheScreen();
    expect(screen.getByRole('link', { name: '账号，景路' })).toBeSelected();
    await fireEvent.press(screen.getByRole('link', { name: '通用' }));
    expect(screen.getByText('新任务的默认权限')).toBeOnTheScreen();
    expect(screen.getByRole('link', { name: '通用' })).toBeSelected();
    expect(screen.queryByText('退出登录')).toBeNull();
    // One step leads out, however many pages were looked at.
    await fireEvent.press(screen.getByLabelText('返回'));
    expect(screen).toHavePathname('/');
  });
});

describe('the devices of the account', () => {
  const url = '/devices';
  const row = (name: string) => screen.getByRole('button', { name });

  it('are listed with how each is when no task can be on them', async () => {
    await open(phone(), url);
    expect(row('Pixel')).toBeDisabled();
    expect(screen.getByText('手机，这台设备')).toBeOnTheScreen();
    expect(screen.getByText('服务器，3 小时前在线')).toBeOnTheScreen();
    // It is in the list above.
    expect(screen.queryByRole('button', { name: 'MacBook' })).toBeNull();
    expect(screen.getAllByText('移除')).toHaveLength(1);
  });

  it('are removed only after confirming', async () => {
    const p = phone();
    await open(p, url);
    await fireEvent.press(screen.getByText('移除'));
    expect(screen.getByText(/马上和你的其他设备断开/)).toBeOnTheScreen();
    await fireEvent.press(screen.getByText('取消'));
    expect(p.sent('DELETE /v1/account/server/devices/d-box')).toHaveLength(0);
    await fireEvent.press(screen.getByText('移除'));
    await fireEvent.press(screen.getByText('确定移除'));
    expect(p.sent('DELETE /v1/account/server/devices/d-box')).toHaveLength(1);
    expect(screen.queryByText('服务器，3 小时前在线')).toBeNull();
    expect(row('Pixel')).toBeOnTheScreen();
  });

  it('stay when a removal failed, which says why', async () => {
    const p = phone({
      'DELETE /v1/account/server/devices/d-box': () => ({
        status: 503,
        body: { error: '服务端暂时连不上，稍后再移除' },
      }),
    });
    await open(p, url);
    await fireEvent.press(screen.getByText('移除'));
    await fireEvent.press(screen.getByText('确定移除'));
    expect(screen.getByRole('alert')).toHaveTextContent(
      '服务端暂时连不上，稍后再移除',
    );
    expect(row('box')).toBeOnTheScreen();
  });

  it('get a server added by a command that is made once', async () => {
    const p = phone({
      'POST /v1/account/server/login-codes': () => ({
        status: 200,
        body: { code: 'c', command: 'curl … | sh' },
      }),
    });
    await open(p, url);
    await fireEvent.press(screen.getByRole('button', { name: '添加服务器' }));
    expect(screen.getByText('curl … | sh')).toBeOnTheScreen();
    expect(screen.getByText(/只能用一次/)).toBeOnTheScreen();
  });
});

describe('logging out', () => {
  it('asks first, and leads to the login screen', async () => {
    const p = phone();
    await open(p, '/settings/account');
    await fireEvent.press(screen.getByText('退出登录'));
    await fireEvent.press(screen.getByText('取消'));
    expect(p.sent('POST /v1/logout')).toHaveLength(0);
    await fireEvent.press(screen.getByText('退出登录'));
    await fireEvent.press(screen.getByText('确定退出'));
    expect(p.sent('POST /v1/logout')).toHaveLength(1);
    expect(screen).toHavePathname('/login');
  });

  it('says why it did not work', async () => {
    const p = phone({
      'POST /v1/logout': () => ({ status: 500, body: { error: '磁盘满了' } }),
    });
    await open(p, '/settings/account');
    await fireEvent.press(screen.getByText('退出登录'));
    await fireEvent.press(screen.getByText('确定退出'));
    expect(screen.getByRole('alert')).toHaveTextContent('磁盘满了');
    expect(screen).toHavePathname('/settings/account');
  });
});
