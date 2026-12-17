import { fireEvent } from '@testing-library/react-native';
import { Stack } from 'expo-router';
import { renderRouter, screen, within } from 'expo-router/testing-library';

import type { AccountDevice, Device } from '@shared/types';
import LoginScreen from '@/app/login';
import SettingsScreen from '@/app/settings';
import { RiftProvider } from '@/rift/session';
import { loggedIn } from '@/test-utils/fake-client';
import { fakeNode, type Reply } from '@/test-utils/fake-node';

jest.mock('react-native-safe-area-context', () => {
  const actual = jest.requireActual('react-native-safe-area-context');
  const { View } = require('react-native');
  return { ...actual, SafeAreaView: View };
});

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
    mine('MacBook', 'computer'),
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

async function open(p: ReturnType<typeof fakeNode>, initialUrl = '/settings') {
  const Layout = () => (
    <RiftProvider node={p.node} fetch={p.fetch}>
      <Stack screenOptions={{ headerShown: false }} />
    </RiftProvider>
  );
  await renderRouter(
    {
      _layout: Layout,
      index: () => null,
      login: LoginScreen,
      settings: SettingsScreen,
    },
    { initialUrl },
  );
}

const row = (name: string) => within(screen.getByLabelText(name));

describe('SettingsScreen', () => {
  it('shows the account and my devices', async () => {
    await open(phone());
    expect(await screen.findByText('景路')).toBeOnTheScreen();
    expect(screen.getByText('登录名 jinglu')).toBeOnTheScreen();
    expect(row('Pixel').getByText('手机 · 这部手机')).toBeOnTheScreen();
    expect(row('MacBook').getByText('电脑 · 在线')).toBeOnTheScreen();
    expect(row('box').getByText('服务器 · 3 小时前在线')).toBeOnTheScreen();
    expect(row('Pixel').queryByText('移除')).toBeNull();
    expect(row('box').getByText('移除')).toBeOnTheScreen();
  });

  it('removes another device only after confirming', async () => {
    const p = phone();
    await open(p);
    await fireEvent.press(await row('box').findByText('移除'));
    expect(row('box').getByText(/马上和你的其他设备断开/)).toBeOnTheScreen();
    await fireEvent.press(row('box').getByText('取消'));
    expect(p.sent('DELETE /v1/account/server/devices/d-box')).toHaveLength(0);
    await fireEvent.press(row('box').getByText('移除'));
    await fireEvent.press(row('box').getByText('确定移除'));
    expect(p.sent('DELETE /v1/account/server/devices/d-box')).toHaveLength(1);
    expect(screen.queryByLabelText('box')).toBeNull();
    expect(screen.getByLabelText('MacBook')).toBeOnTheScreen();
  });

  it('shows why a removal failed and keeps the device', async () => {
    const p = phone({
      'DELETE /v1/account/server/devices/d-box': () => ({
        status: 503,
        body: { error: '服务端暂时连不上，稍后再移除' },
      }),
    });
    await open(p);
    await fireEvent.press(await row('box').findByText('移除'));
    await fireEvent.press(row('box').getByText('确定移除'));
    expect(screen.getByRole('alert')).toHaveTextContent(
      '服务端暂时连不上，稍后再移除',
    );
    expect(screen.getByLabelText('box')).toBeOnTheScreen();
  });

  it('logs out after confirming and returns to the login screen', async () => {
    const p = phone();
    await open(p);
    await fireEvent.press(await screen.findByText('退出登录'));
    await fireEvent.press(screen.getByText('取消'));
    expect(p.sent('POST /v1/logout')).toHaveLength(0);
    await fireEvent.press(screen.getByText('退出登录'));
    await fireEvent.press(screen.getByText('确定退出'));
    expect(p.sent('POST /v1/logout')).toHaveLength(1);
    expect(screen).toHavePathname('/login');
  });
});
