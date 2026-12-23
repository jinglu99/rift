import { describe, expect, it } from 'vitest';
import { boot } from './startup';
import type { ServiceState } from './service';

const at = (
  service: ServiceState,
  o: Partial<Parameters<typeof boot>[0]> = {},
) =>
  boot({
    web: false,
    service,
    connection: 'connecting',
    everConnected: false,
    accountKnown: false,
    now: 10_000,
    ...o,
  });

const install = { reason: 'outdated', version: '0.1.1', since: 6_000 } as const;

describe('boot', () => {
  it('goes away once the event stream has answered', () => {
    expect(
      at({ state: 'ready', managed: true }, { everConnected: true }),
    ).toBeNull();
    // Later drops are shown inside the app, not by the startup page.
    expect(
      at(
        { state: 'ready', managed: true },
        { everConnected: true, connection: 'down' },
      ),
    ).toBeNull();
  });

  it('first checks for the service', () => {
    const b = at({ state: 'starting' });
    expect(b?.failed).toBe(false);
    expect(b?.steps.map((s) => [s.label, s.state])).toEqual([
      ['找到后台服务', 'active'],
      ['连接本机', 'pending'],
    ]);
  });

  it.each([
    ['missing', '安装后台服务', '第一次在这台电脑上用 Rift，正在安装后台服务'],
    ['moved', '重新登记后台服务', 'Rift 换了安装位置，正在重新登记后台服务'],
    ['stopped', '启动后台服务', '后台服务没在运行，正在启动它'],
    [
      'outdated',
      '换成新版后台服务',
      'Rift 刚升级到 0.1.1，正在换上新版后台服务',
    ],
  ] as const)('says why it installs when %s', (reason, label, subtitle) => {
    const b = at({ state: 'starting', install: { ...install, reason } });
    expect(b?.subtitle).toBe(subtitle);
    expect(b?.steps).toEqual([
      { label: '找到后台服务', state: 'done' },
      { label, state: 'active', note: '已等待 4 秒' },
      { label: '连接本机', state: 'pending' },
    ]);
  });

  it('counts the wait only after the first second', () => {
    const b = at({ state: 'starting', install }, { now: 6_900 });
    expect(b?.steps[1].note).toBeUndefined();
  });

  it('marks the install step failed with how long it waited and why', () => {
    const b = at({
      state: 'failed',
      message: '后台服务还是旧版本 0.1.0，应为 0.1.1',
      install: { ...install, waited: 20_000 },
    });
    expect(b).toEqual({
      failed: true,
      title: '后台服务没能启动',
      subtitle: 'Rift 要靠这台电脑上的后台服务运行任务',
      steps: [
        { label: '找到后台服务', state: 'done' },
        { label: '换成新版后台服务', state: 'failed', note: '等了 20 秒' },
        { label: '连接本机', state: 'pending' },
      ],
      detail: '后台服务还是旧版本 0.1.0，应为 0.1.1',
    });
  });

  it('waits on the connection after the service is ready, and fails when it is refused', () => {
    expect(
      at({ state: 'ready', managed: true })?.steps.map((s) => s.state),
    ).toEqual(['done', 'active']);
    const down = at({ state: 'ready', managed: true }, { connection: 'down' });
    expect(down?.failed).toBe(true);
    expect(down?.steps[1]).toEqual({ label: '连接本机', state: 'failed' });
    expect(down?.detail).toBe('现在连不上它，Rift 会自动重连。');
  });

  it('stays on the web until the account is known, so the app does not flash before the login page', () => {
    const web = {
      web: true,
      everConnected: true,
      connection: 'up',
    } as const;
    const ready = { state: 'ready', managed: false } as const;
    expect(at(ready, web)?.title).toBe('正在连接 Rift');
    expect(at(ready, { ...web, accountKnown: true })).toBeNull();
    expect(
      at(ready, { ...web, accountKnown: true, connection: 'down' }),
    ).toBeNull();
  });

  it('only talks about the server on the web', () => {
    const web = { web: true };
    expect(at({ state: 'starting' }, web)).toEqual({
      failed: false,
      title: '正在连接 Rift',
      subtitle: '',
      steps: [],
    });
    expect(
      at({ state: 'ready', managed: false }, { ...web, connection: 'down' })
        ?.title,
    ).toBe('连不上 Rift 服务端');
  });
});
