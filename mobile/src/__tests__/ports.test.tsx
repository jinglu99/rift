import type { Device, PortMap } from '@shared/types';
import * as Clipboard from 'expo-clipboard';
import { act, fireEvent, screen } from 'expo-router/testing-library';
import { Linking, Platform } from 'react-native';

import { RiftError } from '@/rift/client';
import { local, resetLocal } from '@/rift/local';
import { setViaServer } from '@/rift/pages';
import { dev, task } from '@/test-utils/fixtures';
import { openApp } from '@/test-utils/open-app';
import { foldable } from '@/test-utils/pages';

const box = dev('box', '客厅电脑', true);
const nas = dev('nas', '家里服务器', true);
const away: Device = { ...nas, online: false };

const map = (port: number, over: Partial<PortMap> = {}): PortMap => ({
  id: `m${port}`,
  device_id: 'box',
  port,
  local_port: port,
  closes_at: new Date(Date.now() + 22 * 60_000).toISOString(),
  ...over,
});
const busy = (port: number, over: Partial<PortMap> = {}) =>
  map(port, { connected: 1, closes_at: undefined, ...over });

let opened: string[];
beforeEach(() => {
  jest.useFakeTimers();
  resetLocal();
  jest.replaceProperty(Platform, 'OS', 'android');
  opened = [];
  jest.spyOn(Linking, 'openURL').mockImplementation(async (url) => {
    opened.push(url);
  });
});
afterEach(() => {
  jest.useRealTimers();
  jest.restoreAllMocks();
});

type P = Partial<Parameters<typeof openApp>[0] & object>;

// at opens the page with these ports open; what is closed is gone from the next answer, what is opened is back in it.
async function at(first: PortMap[], p: P = {}) {
  let maps = first;
  const f = await openApp({
    devices: [box, nas],
    url: '/devices/ports',
    ...p,
    prep: (x) => {
      x.reply('GET', '/v1/port-maps', () => maps);
      for (const m of first)
        x.reply('DELETE', `/v1/port-maps/${m.id}`, () => {
          maps = maps.filter((y) => y.id !== m.id);
          return null;
        });
      x.reply('POST', '/v1/port-maps', () => {
        const body = x.client.run.mock.calls.at(-1)![0].body;
        const m = first.find((y) => y.port === body.port)!;
        if (!maps.includes(m)) maps = [...maps, m];
        return m;
      });
      p.prep?.(x);
    },
  });
  await act(async () => {});
  return {
    ...f,
    closed: () => first.filter((m) => !maps.includes(m)).map((m) => m.port),
  };
}
const port = (n: number) =>
  screen.getByRole('button', { name: new RegExp(`^端口 ${n}，`) });
const press = async (name: string | RegExp) => {
  await fireEvent.press(screen.getByRole('button', { name }));
  await act(async () => {});
};

it('lists the ports open here, opens one in the browser and copies its address', async () => {
  const copied = jest
    .spyOn(Clipboard, 'setStringAsync')
    .mockResolvedValue(true);
  const f = await at([
    busy(5173, { task_id: 't1' }),
    map(8080, { local_port: 41926 }),
    map(4173, { device_id: 'nas' }),
  ]);
  await act(async () =>
    f.emit('box', {
      kind: 'task',
      task: { ...task('t1', 'idle'), title: '商品页' },
    }),
  );
  expect(screen.getByRole('header', { name: '客厅电脑' })).toBeOnTheScreen();
  expect(screen.getByRole('header', { name: '家里服务器' })).toBeOnTheScreen();
  expect(port(5173).props.accessibilityLabel).toContain('任务：商品页');
  expect(port(5173).props.accessibilityLabel).toContain('有网页连着');
  expect(port(8080).props.accessibilityLabel).toContain(
    '这台手机的 8080 被占用，换成了 41926',
  );
  expect(port(8080).props.accessibilityLabel).toContain('22 分钟后自动关');

  await fireEvent.press(port(8080));
  await act(async () => {});
  expect(opened).toEqual(['http://localhost:41926/']);
  await fireEvent(port(8080), 'longPress');
  expect(copied).toHaveBeenCalledWith('http://localhost:41926/');
});

it('says why a page cannot be opened, and stays', async () => {
  await at([map(5173)], {
    prep: (f) =>
      f.reply(
        'POST',
        '/v1/port-maps',
        new RiftError(502, '这个端口没有服务在运行'),
      ),
  });
  await fireEvent.press(port(5173));
  await act(async () => {});
  expect(opened).toEqual([]);
  expect(screen.getByText('没连上：这个端口没有服务在运行')).toBeOnTheScreen();
});

it('closes one at once and offers to open it again', async () => {
  const f = await at([map(5173), map(8080)]);
  await fireEvent.press(screen.getAllByRole('button', { name: '关掉' })[0]);
  await act(async () => {});
  expect(f.closed()).toEqual([5173]);
  expect(screen.getByText('已关掉')).toBeOnTheScreen();
  await press('重新打开');
  expect(f.closed()).toEqual([]);
  expect(screen.queryByText('已关掉')).toBeNull();
  // Only put back in the list: the browser is not asked for.
  expect(opened).toEqual([]);
});

it('asks before it closes all of them while a page is connected', async () => {
  const f = await at([busy(5173), map(8080)]);
  await press('全部关掉');
  expect(screen.getByText('关掉这台手机上的 2 个转发？')).toBeOnTheScreen();
  await press('取消');
  expect(f.closed()).toEqual([]);
  await press('全部关掉');
  await press('只关没连着的 1 个');
  expect(f.closed()).toEqual([8080]);
  expect(screen.queryByText(/个转发？/)).toBeNull();
  await press('全部关掉');
  await fireEvent.press(
    screen.getAllByRole('button', { name: '全部关掉' }).at(-1)!,
  );
  await act(async () => {});
  expect(f.closed()).toEqual([5173, 8080]);
});

it('closes all of them without a question when nothing is connected', async () => {
  const f = await at([map(5173), map(8080)]);
  await press('全部关掉');
  expect(f.closed()).toEqual([5173, 8080]);
});

it('opens nothing of a device that is away, and says what cannot be known of it', async () => {
  const f = await at([map(4173, { device_id: 'nas' })], {
    devices: [box, away],
    prep: (x) =>
      x.reply('GET', '/v1/devices/box/v1/port-grants', {
        grants: [],
        people: [],
      }),
  });
  expect(screen.getByText('离线')).toBeOnTheScreen();
  await fireEvent.press(port(4173));
  await act(async () => {});
  expect(opened).toEqual([]);
  expect(screen.getByText('在线的设备没有开放给别人的网页')).toBeOnTheScreen();
  expect(
    screen.getByText('家里服务器离线，看不到它开放了什么'),
  ).toBeOnTheScreen();
  await press('关掉');
  expect(f.closed()).toEqual([4173]);
});

const grant = {
  port: 3000,
  user_id: 'u2',
  user_name: '小林',
  expires_at: new Date(Date.now() + 21 * 3_600_000).toISOString(),
};

it('lists what every device has opened to others, and takes it back', async () => {
  let grants = [grant];
  const f = await at([], {
    prep: (x) => {
      x.reply('GET', '/v1/devices/box/v1/port-grants', () => ({
        grants,
        people: [],
      }));
      // nas answers 404 and no words of its own, as a riftd without them does.
      x.reply('DELETE', '/v1/devices/box/v1/port-grants/3000/u2', () => {
        grants = [];
        return { grants, people: [] };
      });
    },
  });
  expect(screen.getByText('客厅电脑的 3000')).toBeOnTheScreen();
  expect(
    screen.getByText('小林能打开，还有 21 小时自动收回'),
  ).toBeOnTheScreen();
  expect(
    screen.getByText(/家里服务器的 Rift 版本太旧，看不到/),
  ).toBeOnTheScreen();
  await press('收回');
  expect(f.client.run).toHaveBeenCalledWith({
    method: 'DELETE',
    path: '/v1/devices/box/v1/port-grants/3000/u2',
  });
  expect(screen.queryByText('客厅电脑的 3000')).toBeNull();
});

it('says what comes there when nothing has, and when it never will', async () => {
  await at([]);
  expect(screen.getByText('现在没有转发')).toBeOnTheScreen();
  expect(screen.queryByRole('button', { name: '全部关掉' })).toBeNull();
});

it('says so when the pages go through the server by choice', async () => {
  setViaServer(true);
  expect(local.getItem('rift.pages.server')).toBe('on');
  await at([]);
  expect(screen.getByText(/选了经服务端打开网页/)).toBeOnTheScreen();
});

it('says so when there is no more room', async () => {
  await at(Array.from({ length: 16 }, (_, i) => map(3000 + i)));
  expect(screen.getByText(/^16 个，已经满了/)).toBeOnTheScreen();
  expect(screen.getByRole('button', { name: '新加' })).toBeDisabled();
});

it('on an iPad or iPhone only explains, and asks for no ports', async () => {
  jest.replaceProperty(Platform, 'OS', 'ios');
  const f = await at([map(5173)]);
  expect(screen.getByText('这台设备不用端口转发')).toBeOnTheScreen();
  expect(screen.queryByText('端口 5173')).toBeNull();
  expect(screen.getByText(/这里不能手动新加/)).toBeOnTheScreen();
  expect(screen.queryByRole('button', { name: '新加' })).toBeNull();
  expect(
    f.client.run.mock.calls.filter(([r]) => r.path === '/v1/port-maps'),
  ).toEqual([]);
});

describe('asking for a port by its number', () => {
  const type = (text: string) =>
    fireEvent.changeText(screen.getByLabelText('端口'), text);
  const body = (f: Awaited<ReturnType<typeof at>>) =>
    f.client.run.mock.calls.filter(([r]) => r.method === 'POST').at(-1)?.[0]
      .body;
  // The port is not open yet: at's answer to the first request opens it.
  const shut = async (m: PortMap, devices = [box, nas]) => {
    const f = await at([m], { devices });
    await press('关掉');
    return f;
  };

  it('lists it without opening the browser, and copies an address for any program', async () => {
    const copied = jest
      .spyOn(Clipboard, 'setStringAsync')
      .mockResolvedValue(true);
    const f = await shut(map(5432, { manual: true, local_port: 40001 }));
    await press('新加');
    expect(screen.getByRole('button', { name: '转发' })).toBeDisabled();
    await type('5432');
    await press('转发');
    expect(body(f)).toEqual({ device_id: 'box', port: 5432, manual: true });
    expect(f.closed()).toEqual([]);
    expect(opened).toEqual([]);
    const row = port(5432);
    expect(row.props.accessibilityLabel).toContain('手动加的');
    await fireEvent.press(row);
    expect(copied).toHaveBeenCalledWith('localhost:40001');
    await fireEvent(row, 'longPress');
    await act(async () => {});
    expect(opened).toEqual(['http://localhost:40001/']);

    // It is offered again once it is gone.
    await press('关掉');
    await press('新加');
    await press('最近加过：客厅电脑 5432');
    await press('转发');
    expect(f.closed()).toEqual([]);
  });

  it('says why it cannot be, keeps what was typed and leads to the setting', async () => {
    let why = '这台设备不允许从其他设备打开本机网页';
    await at([], {
      prep: (f) =>
        f.reply('POST', '/v1/port-maps', () => {
          throw new RiftError(502, why);
        }),
    });
    await press('新加');
    await type('99999');
    await press('转发');
    expect(screen.getByText('端口是 1 到 65535 之间的数字')).toBeOnTheScreen();
    await type('5432');
    await press('转发');
    expect(screen.getByText(why)).toBeOnTheScreen();
    expect(screen.getByLabelText('端口').props.value).toBe('5432');
    expect(
      screen.getByRole('button', { name: '去它的设置' }),
    ).toBeOnTheScreen();
    why = '这个端口没有服务在运行';
    await press('转发');
    expect(screen.getByText(why)).toBeOnTheScreen();
    expect(screen.queryByRole('button', { name: '去它的设置' })).toBeNull();
  });

  it('marks the one that was open already', async () => {
    await at([map(5173, { task_id: 't1' })]);
    await press('新加');
    await type('5173');
    await press('转发');
    expect(screen.getByText('已经在转发了，就是这一条')).toBeOnTheScreen();
    expect(screen.queryByText(/手动加的/)).toBeNull();
  });

  it('cannot pick a device that is away', async () => {
    await at([], { devices: [away, box] });
    await press('新加');
    expect(screen.getByRole('radio', { name: '客厅电脑' })).toBeChecked();
    expect(
      screen.getByRole('radio', { name: '家里服务器，离线' }),
    ).toBeDisabled();
  });
});

describe('the way there', () => {
  it('is at the top of the devices, with how many there are', async () => {
    await at([map(5173), map(8080)], {
      url: '/devices',
      prep: (x) =>
        x.reply('GET', '/v1/devices/box/v1/port-grants', {
          grants: [grant],
          people: [],
        }),
    });
    await press('端口转发，2 个，1 个网页开放给了别人');
    expect(screen).toHavePathname('/devices/ports');
    expect(port(5173)).toBeOnTheScreen();
  });

  it('keeps the devices beside it where there is room', async () => {
    await at([map(5173)], { url: '/devices', size: foldable });
    await press('端口转发，1 个');
    expect(screen).toHavePathname('/devices/ports');
    expect(port(5173)).toBeOnTheScreen();
    expect(
      screen.getByRole('button', { name: '端口转发，1 个' }),
    ).toBeSelected();
    expect(screen.getByRole('link', { name: /^客厅电脑/ })).not.toBeSelected();
  });
});
