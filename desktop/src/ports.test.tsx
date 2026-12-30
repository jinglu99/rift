import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import {
  addable,
  addAgain,
  addFirst,
  closeAllAsk,
  copyText,
  loadAdded,
  movedText,
  openedBy,
  openedNone,
  openers,
  portAddress,
  portGroups,
  saveAdded,
  stateText,
} from '../../shared/ports';
import type { Device, PortMap } from '../../shared/types';
import { AddPort, OpenedToOthers, PortsButton, PortsPanel } from './PortsPanel';

const now = new Date('2026-12-30T12:00:00Z');
const at = (minutes: number) =>
  new Date(now.getTime() + minutes * 60_000).toISOString();
const map = (port: number, over: Partial<PortMap> = {}): PortMap => ({
  id: `m${port}`,
  device_id: 'box',
  port,
  local_port: port,
  closes_at: at(22),
  ...over,
});
const used = (port: number) =>
  map(port, { connected: 1, closes_at: undefined });
const dev = (id: string, name: string, over: Partial<Device> = {}): Device =>
  ({
    info: { device_id: id, name },
    online: true,
    local: false,
    kind: 'computer',
    ...over,
  }) as Device;
const none = async () => {};

describe('the ports open here', () => {
  it('stand below their devices, those just closed in their old place until opened again', () => {
    const devices = [
      dev('nas', '家里服务器', { kind: 'server', online: false }),
      dev('box', '客厅电脑'),
      dev('lin', 'mac', { mine: false, owner_name: '小林' }),
    ];
    const groups = portGroups(
      [
        map(8080),
        map(4173, { device_id: 'nas' }),
        map(3000, { device_id: 'lin' }),
      ],
      [map(5173), map(8080, { id: 'old' })],
      devices,
    );
    const said = Object.fromEntries(
      groups.map((g) => [
        g.name,
        [
          g.online,
          ...g.rows.map((r) => `${r.map.port}${r.closed ? ' 关' : ''}`),
        ],
      ]),
    );
    expect(said).toEqual({
      客厅电脑: [true, '5173 关', '8080'],
      家里服务器: [false, '4173'],
      '小林的 mac': [true, '3000'],
    });
    expect(portGroups([map(1, { device_id: 'gone' })], [], devices)).toEqual([
      expect.objectContaining({ name: 'gone', online: false }),
    ]);
  });

  it('say whether they are used, when they close and where they are', () => {
    expect(stateText(used(1), now)).toBe('有网页连着，不会自动关');
    expect(stateText(map(1), now)).toBe('现在没有连接，22 分钟后自动关');
    expect(stateText(map(1, { closes_at: at(-1) }), now)).toContain('马上');
    // An older riftd tells neither: nothing is made up.
    expect(stateText(map(1, { closes_at: undefined }), now)).toBe('');
    expect(portAddress(map(8080, { local_port: 52814 }))).toBe(
      'http://localhost:52814/',
    );
    expect(portAddress(map(443, { https: true }))).toBe(
      'https://localhost:443/',
    );
    expect(movedText(map(8080), '这台电脑')).toBe('');
    expect(movedText(map(8080, { local_port: 52814 }), '这台手机')).toBe(
      '这台手机的 8080 被占用，换成了 52814',
    );
  });

  it('are closed all at once without a question only when nothing is connected', () => {
    const title = (m: PortMap) => (m.port === 5173 ? '商品页' : undefined);
    expect(closeAllAsk([map(1), map(2)], title, '这台电脑')).toBeNull();
    const ask = closeAllAsk([used(5173), map(2)], title, '这台电脑')!;
    expect(ask.title).toBe('关掉这台电脑上的 2 个转发？');
    expect(ask.body).toContain('「商品页」的网页正连着');
    expect(ask.idle.map((m) => m.port)).toEqual([2]);
    const many = closeAllAsk(
      [used(5173), used(1), used(2), used(3)],
      title,
      '这台手机',
    )!;
    expect(many.body).toContain('「商品页」的网页、端口 1 等 4 个正连着');
    expect(many.idle).toEqual([]);
    // One that does not tell may be in use.
    expect(
      closeAllAsk([map(1, { closes_at: undefined })], title, '这台电脑')?.idle,
    ).toEqual([]);
  });
});

describe('what is opened to others', () => {
  it('is asked of the own computers and servers, and not telling is not none', () => {
    const list = openers([
      dev('me', '书房电脑', { local: true }),
      dev('box', '客厅电脑', { online: false }),
      dev('old', '旧笔记本'),
      dev('odd', '服务器', { error: '版本不能一起用' }),
      dev('ph', '手机', { kind: 'phone' }),
      dev('lin', 'mac', { mine: false }),
    ]);
    expect(list.map((o) => o.device).sort()).toEqual(['', 'box', 'odd', 'old']);
    const by = (id: string) => list.find((o) => o.device === id)!;
    const grants = [
      { port: 3000, user_id: 'u', user_name: '小林', expires_at: at(60) },
    ];
    expect(openedBy(by(''), { ok: true, data: { grants } })).toEqual({
      device: '',
      name: '书房电脑',
      grants,
    });
    expect(openedBy(by('box'), null).why).toBe(
      '客厅电脑离线，看不到它开放了什么',
    );
    expect(
      openedBy(by('old'), { ok: false, status: 404, error: 'x' }).why,
    ).toContain('旧笔记本的 Rift 版本太旧');
    expect(openedBy(by('odd'), null).why).toContain('版本不能一起用');
    expect(
      openedBy(by('old'), { ok: false, status: 502, error: '连不上' }).why,
    ).toContain('连不上');
    expect(openedNone([openedBy(by('box'), null)])).toContain('在线的设备');
    expect(openedNone([])).toBe('没有开放给别人的网页');
  });

  it('is listed with whom and for how long, or said to be none', () => {
    const html = renderToStaticMarkup(
      <OpenedToOthers
        opened={[
          {
            device: '',
            name: '书房电脑',
            grants: [
              {
                port: 3000,
                user_id: 'u',
                user_name: '小林',
                expires_at: at(21 * 60),
              },
            ],
          },
          { device: 'box', name: '客厅电脑', grants: [], why: '看不到它' },
        ]}
        now={now}
        onLoad={none}
      />,
    );
    expect(html).toContain('书房电脑的 3000');
    expect(html).toContain('小林能打开，还有 21 小时自动收回');
    expect(html).toContain('看不到它');
    expect(
      renderToStaticMarkup(
        <OpenedToOthers opened={[]} now={now} onLoad={none} />,
      ),
    ).toContain('没有开放给别人的网页');
  });
});

describe('the panel', () => {
  const panel = (maps: PortMap[], devices = [dev('box', '客厅电脑')]) =>
    renderToStaticMarkup(
      <PortsPanel
        maps={maps}
        opened={[]}
        devices={devices}
        now={now}
        titleOf={(m) => (m.task_id ? '商品页加上评论' : undefined)}
        onTask={() => {}}
        onDevice={() => {}}
        onLoad={none}
        onLoadOpened={none}
        onClose={() => {}}
        above
      />,
    );
  const off = (html: string, label: string) =>
    new RegExp(`<button[^>]*aria-label="${label}"[^>]*>`)
      .exec(html)![0]
      .includes('disabled');

  it('says what comes there when nothing has', () => {
    const html = panel([]);
    expect(html).toContain('现在没有转发');
    expect(html).toContain('只列这台电脑上的');
    expect(html).not.toContain('全部关掉');
  });

  it('names the task when it is known, and why a port could not be reached', () => {
    const html = panel([
      map(5173, { task_id: 't1', error: '这个端口没有服务在运行' }),
      map(8080),
    ]);
    expect(html.match(/任务：/g)).toHaveLength(1);
    expect(html).toContain('没连上：这个端口没有服务在运行');
    expect(html).toContain('全部关掉');
    expect(html).not.toContain('已经满了');
    expect(off(html, '打开 5173')).toBe(false);
  });

  it('opens nothing of a device that is away, which can still be closed', () => {
    const html = panel(
      [map(5173)],
      [dev('box', '客厅电脑', { online: false })],
    );
    expect(html).toContain('离线');
    expect(off(html, '打开 5173')).toBe(true);
    expect(off(html, '关掉 5173')).toBe(false);
  });

  it('has the address to copy first for one asked for by its number', () => {
    const html = panel([map(5432, { manual: true })]);
    expect(html).toContain('手动加的');
    expect(html).toContain('>复制地址<');
    expect(html).toContain('aria-label="在浏览器打开 5432"');
    expect(html).not.toContain('aria-label="打开 5432"');
    // Once a task's page is there it is that.
    expect(panel([map(5432, { manual: true, task_id: 't1' })])).toContain(
      'aria-label="打开 5432"',
    );
  });

  it('says so when there is no more room', () => {
    const full = Array.from({ length: 16 }, (_, i) => map(3000 + i));
    expect(panel(full)).toContain('16 个，已经满了');
    expect(panel(full)).toMatch(/<button[^>]*disabled[^>]*>.*?新加/);
  });
});

describe('asking for a port by its number', () => {
  const kept = () => {
    const m = new Map<string, string>();
    return {
      getItem: (k: string) => m.get(k) ?? null,
      setItem: (k: string, v: string) => void m.set(k, v),
    };
  };
  const list = addable([
    dev('me', '书房电脑', { local: true }),
    dev('nas', '家里服务器', { kind: 'server' }),
    dev('box', '客厅电脑'),
    dev('off', '旧笔记本', { online: false }),
    dev('ph', '手机', { kind: 'phone' }),
    dev('lin', 'mac', { mine: false }),
  ]);

  it('is for the own other computers and servers, starting with the last one used', () => {
    expect(list.map((d) => d.id).sort()).toEqual(['box', 'nas', 'off']);
    const k = kept();
    expect(['box', 'nas']).toContain(addFirst(loadAdded(k), list));
    saveAdded(k, { device: 'nas', port: 6379 });
    saveAdded(k, { device: 'box', port: 5432 });
    expect(addFirst(loadAdded(k), list)).toBe('box');
    saveAdded(k, { device: 'off', port: 1 });
    // Away, so not that one.
    expect(addFirst(loadAdded(k), list)).not.toBe('off');
    expect(addFirst([], [])).toBe('');
  });

  it('offers the latest one that is not open now', () => {
    const k = kept();
    expect(addAgain(loadAdded(k), list, [])).toBeUndefined();
    saveAdded(k, { device: 'nas', port: 6379 });
    saveAdded(k, { device: 'box', port: 5432 });
    saveAdded(k, { device: 'off', port: 1 });
    expect(addAgain(loadAdded(k), list, [])).toMatchObject({ port: 5432 });
    expect(addAgain(loadAdded(k), list, [map(5432)])).toEqual({
      device: 'nas',
      name: '家里服务器',
      port: 6379,
    });
    for (let i = 1; i < 30; i++) saveAdded(k, { device: 'box', port: i });
    saveAdded(k, { device: 'box', port: 29 });
    expect(loadAdded(k)).toHaveLength(8);
    k.setItem('rift.ports.added', '{"a":1}');
    expect(loadAdded(k)).toEqual([]);
    k.setItem('rift.ports.added', 'x');
    expect(loadAdded(k)).toEqual([]);
  });

  it('gives a program the address without http, and speaks of programs', () => {
    const m = map(5432, { manual: true, local_port: 52901 });
    expect(copyText(m)).toBe('localhost:52901');
    expect(copyText({ ...m, task_id: 't1' })).toBe('http://localhost:52901/');
    expect(stateText({ ...m, connected: 1 }, now)).toBe(
      '有程序连着，不会自动关',
    );
  });

  it('cannot pick a device that is away, and says what to do without any', () => {
    const form = (devices: Device[]) => {
      const had = globalThis.window;
      Object.assign(globalThis, { window: { localStorage: kept() } });
      try {
        return renderToStaticMarkup(
          <AddPort
            devices={devices}
            maps={[]}
            onAdded={none}
            onDevice={() => {}}
          />,
        );
      } finally {
        Object.assign(globalThis, { window: had });
      }
    };
    const html = form([
      dev('box', '客厅电脑'),
      dev('off', '旧笔记本', { online: false }),
    ]);
    expect(html).toMatch(/<option[^>]*disabled=""[^>]*>旧笔记本（离线）/);
    expect(html).toContain('没设密码的，用完记得关');
    expect(form([])).toContain('还没有其他电脑或服务器');
  });
});

it('the button always stands there, with numbers only when there is something', () => {
  const button = (count: number, shared: number) =>
    renderToStaticMarkup(
      <PortsButton
        count={count}
        shared={shared}
        open={false}
        toggle={() => {}}
      />,
    );
  expect(button(0, 0)).toContain('aria-label="端口转发"');
  expect(button(3, 1)).toContain(
    'aria-label="端口转发，3 个，1 个网页开放给了别人"',
  );
});
