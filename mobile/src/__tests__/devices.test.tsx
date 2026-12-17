import { act, render, screen } from '@testing-library/react-native';

import type { Device } from '@shared/types';
import type { RiftClient } from '@/rift/client';
import { RiftContext } from '@/rift/context';
import DevicesScreen from '@/app/devices';
import { fakeClient } from '@/test-utils/fake-client';

jest.mock('react-native-safe-area-context', () => {
  const { View } = require('react-native');
  return { SafeAreaView: View };
});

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

async function show(c: Pick<RiftClient, 'devices'> | null) {
  const client = c && { ...fakeClient(c.devices).client, devices: c.devices };
  await render(
    <RiftContext.Provider value={client}>
      <DevicesScreen />
    </RiftContext.Provider>,
  );
}

beforeEach(() => jest.useFakeTimers());
afterEach(() => jest.useRealTimers());

describe('DevicesScreen', () => {
  it('lists online and offline devices with load and agents', async () => {
    const devices = jest.fn(async () => [
      dev('zeta', { online: false, last_seen: new Date().toISOString() }),
      dev('box', { path: 'server_relay' }),
    ]);
    await show({ devices });

    expect(await screen.findByText('2 台设备，1 台在线')).toBeTruthy();
    expect(screen.getByText('我的设备 2')).toBeTruthy();
    expect(screen.getByText('Linux · 2 个任务运行中')).toBeTruthy();
    expect(screen.getByText('中转')).toBeTruthy();
    expect(screen.getByText('91%')).toBeTruthy();
    expect(screen.getByText('18/36G')).toBeTruthy();
    expect(screen.getByText('2.3.1')).toBeTruthy();
    expect(screen.getByText('未登录')).toBeTruthy();
    expect(screen.getByText('离线 · 最后在线 刚刚')).toBeTruthy();
    // Offline cards show no meters, so only box's CPU is on screen.
    expect(screen.getAllByText('CPU')).toHaveLength(1);
  });

  it('keeps the last list and shows the error when a refresh fails', async () => {
    const devices = jest
      .fn<Promise<Device[]>, []>()
      .mockResolvedValueOnce([dev('box')])
      .mockRejectedValueOnce(new Error('连不上手机里的 Rift，请重新打开 App'));
    await show({ devices });
    expect(await screen.findByText('box')).toBeTruthy();

    await act(async () => {
      jest.advanceTimersByTime(5_000);
    });
    expect(screen.getByRole('alert')).toHaveTextContent(
      '连不上手机里的 Rift，请重新打开 App',
    );
    expect(screen.getByText('box')).toBeTruthy();
  });

  it('says so when the first load fails', async () => {
    await show({
      devices: jest.fn(async () => Promise.reject(new Error('服务端不可用'))),
    });
    expect(await screen.findByText('没能读取设备')).toBeTruthy();
    expect(screen.getByRole('alert')).toHaveTextContent('服务端不可用');
  });

  it('explains an empty list', async () => {
    await show({ devices: jest.fn(async () => []) });
    expect(await screen.findByText(/还没有设备/)).toBeTruthy();
  });

  it('does not poll before the app has joined', async () => {
    await show(null);
    expect(screen.getByText('正在读取设备…')).toBeTruthy();
  });
});
