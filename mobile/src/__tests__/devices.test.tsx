import type { Device } from '@shared/types';
import { act, fireEvent, screen } from 'expo-router/testing-library';
import { Linking, Platform } from 'react-native';

import { task } from '@/test-utils/fixtures';
import { openApp } from '@/test-utils/open-app';
import { foldable } from '@/test-utils/pages';

function dev(name: string, over: Partial<Device> = {}): Device {
  return {
    online: true,
    local: false,
    info: {
      device_id: `n-${name}`,
      name,
      owner: 'jinglu',
      platform: 'linux/amd64',
      riftd_version: '0.1.1',
      service: { installed: false, managed_by: 'manual' },
      protocol: 1,
      agents: [
        {
          kind: 'claude-code',
          installed: true,
          version: '2.3.1',
          logged_in: true,
        },
        { kind: 'agy', installed: true, logged_in: false },
      ],
      workdirs: [],
      load: {
        cpu: 91,
        mem_used: 18,
        mem_total: 36,
        disk: 61,
        running_tasks: 2,
      },
    },
    ...over,
  };
}

const box = dev('box', { path: 'server_relay' });
const zeta = dev('zeta', {
  online: false,
  last_seen: new Date().toISOString(),
});

const names = () =>
  screen
    .getAllByRole('link')
    .map((l) => String(l.props.accessibilityLabel).split('，')[0]);

beforeEach(() => void jest.useFakeTimers());
afterEach(() => void jest.useRealTimers());

describe('the list', () => {
  it('says how each device is reached and what it is at', async () => {
    const mei = dev('mei-mac', { mine: false, owner_name: '小林' });
    mei.info.load.running_tasks = 0;
    await openApp({ devices: [zeta, box, mei], url: '/devices' });
    expect(screen.getByText('2 台在线，2 个任务在跑')).toBeOnTheScreen();
    expect(names()).toEqual(['box', 'zeta', 'mei-mac']);
    expect(screen.getByText('经服务端中转，2 个任务运行中')).toBeOnTheScreen();
    expect(screen.getByText('离线，刚刚在线')).toBeOnTheScreen();
    expect(screen.getByText('别人分享给你')).toBeOnTheScreen();
    expect(screen.getByText('小林的，空闲')).toBeOnTheScreen();
  });

  it('does not say that no agent is signed in', async () => {
    const out = dev('box', { path: 'server_relay' });
    out.info.load.running_tasks = 0;
    out.info.agents = [
      { kind: 'claude-code', installed: true, logged_in: false },
      { kind: 'agy', installed: true, logged_in: false },
    ];
    await openApp({ devices: [out], url: '/devices' });
    expect(screen.getByText('经服务端中转，空闲')).toBeOnTheScreen();
  });

  it('keeps the last list and shows the error when a refresh fails', async () => {
    const f = await openApp({ devices: [box], url: '/devices' });
    f.devices.mockRejectedValue(
      new Error('连不上手机里的 Rift，请重新打开 App'),
    );
    await act(async () => jest.advanceTimersByTime(5_000));
    expect(screen.getByRole('alert')).toHaveTextContent(
      '连不上手机里的 Rift，请重新打开 App',
    );
    expect(names()).toEqual(['box']);
  });

  it('says so when the first load fails', async () => {
    await openApp({
      url: '/devices',
      prep: (f) =>
        f.client.devices.mockRejectedValue(new Error('服务端不可用')),
    });
    expect(screen.getByText('没能读取设备')).toBeOnTheScreen();
    expect(screen.getByRole('alert')).toHaveTextContent('服务端不可用');
  });

  it('explains an empty list', async () => {
    await openApp({ devices: [], url: '/devices' });
    expect(screen.getByText(/还没有设备/)).toBeOnTheScreen();
  });
});

describe('one device', () => {
  it('shows its load and what is running on it', async () => {
    const f = await openApp({ devices: [box], url: '/devices' });
    await act(async () => {
      f.emit('n-box', { kind: 'task', task: task('t1', 'running') });
      f.emit('n-box', { kind: 'task', task: task('t2', 'idle') });
    });
    await fireEvent.press(screen.getByRole('link', { name: /^box/ }));
    expect(screen).toHavePathname('/devices/n-box');
    expect(screen.getByText('Linux，服务端中转')).toBeOnTheScreen();
    expect(screen.getByLabelText('CPU 91%')).toBeOnTheScreen();
    expect(screen.getByLabelText('内存 18/36G')).toBeOnTheScreen();
    // Whether its agents are signed in is said with the model providers (decision 0201).
    expect(screen.queryByText(/已登录|未登录/)).toBeNull();
    expect(screen.queryByText('Antigravity')).toBeNull();
    expect(screen.queryByText('任务 t2')).toBeNull();
    await fireEvent.press(screen.getByText('任务 t1'));
    expect(screen).toHavePathname('/task/n-box/t1');
    await fireEvent.press(screen.getByLabelText('返回'));
    await fireEvent.press(screen.getByLabelText('返回'));
    expect(screen).toHavePathname('/devices');
  });

  it('shows no load of one that is offline, and says when one is gone', async () => {
    const f = await openApp({ devices: [zeta], url: '/devices/n-zeta' });
    expect(screen.getByText('离线，最后在线 刚刚')).toBeOnTheScreen();
    expect(screen.queryByText('CPU')).toBeNull();
    await f.setDevices([box]);
    expect(screen.getByText(/找不到这台设备/)).toBeOnTheScreen();
  });

  it('is beside the list where there is room, the first when none was chosen', async () => {
    await openApp({ devices: [box, zeta], url: '/devices', size: foldable });
    expect(screen.getByLabelText('CPU 91%')).toBeOnTheScreen();
    expect(screen.getByRole('link', { name: /^box/ })).toBeSelected();
    await fireEvent.press(screen.getByRole('link', { name: /^zeta/ }));
    expect(screen.queryByLabelText('CPU 91%')).toBeNull();
    expect(screen.getByRole('link', { name: /^zeta/ })).toBeSelected();
    await fireEvent.press(screen.getByLabelText('返回'));
    expect(screen).toHavePathname('/');
  });
});

describe("someone else's device", () => {
  it('lists the pages opened to this user, and opens one', async () => {
    const f = await openApp({
      devices: [dev('mei-mac', { mine: false, owner_name: '小林' })],
      url: '/devices/n-mei-mac',
      prep: (f) => {
        f.reply('GET', '/v1/devices/n-mei-mac/v1/port-grants', {
          grants: [
            {
              port: 3000,
              user_id: 'me',
              user_name: '我',
              expires_at: new Date(Date.now() + 7_200_000).toISOString(),
            },
          ],
        });
        f.reply('POST', '/v1/port-maps', {
          id: 'm',
          device_id: 'n-mei-mac',
          port: 3000,
          local_port: 3000,
        });
      },
    });
    jest.replaceProperty(Platform, 'OS', 'android');
    const browser = jest.spyOn(Linking, 'openURL').mockResolvedValue();
    expect(screen.getByText('还有 2 小时自动收回')).toBeOnTheScreen();
    await fireEvent.press(screen.getByText('localhost:3000'));
    await act(async () => {});
    expect(f.sent('POST /v1/port-maps')).toEqual([
      { device_id: 'n-mei-mac', port: 3000 },
    ]);
    expect(browser).toHaveBeenCalledWith('http://localhost:3000/');
    jest.restoreAllMocks();
  });
});
