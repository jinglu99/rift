import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it, vi } from 'vitest';
import { routes } from '../../shared/routes';
import type { UpdateStatus } from '../../shared/types';
import {
  autoUpdates,
  busyText,
  stillUpdating,
  updateAction,
  updateText,
} from '../../shared/update';
import { AppVersionView, UpdateBannerView } from './AppUpdate';
import { UpdateRows } from './UpdateBlock';
import type { AppUpdate } from './updater';
import { createWebRift } from './web/webrift';

const u = (over: Partial<UpdateStatus>): UpdateStatus => ({
  state: 'current',
  latest: '0.1.5',
  ...over,
});

describe('what an update says', () => {
  it.each([
    [u({ state: 'off' }), '0.1.4', null],
    [u({ state: 'checking' }), '0.1.4 · 正在检查', null],
    [u({ state: 'current' }), '0.1.4 · 已是最新', 'check'],
    [u({ state: 'available' }), '0.1.4 · 有新版本 0.1.5', 'download'],
    [
      u({ state: 'available', size: 52_012_559 }),
      '0.1.4 · 有新版本 0.1.5（52 MB）',
      'download',
    ],
    [u({ state: 'downloading' }), '0.1.4 · 正在下载 0.1.5', null],
    [
      u({ state: 'waiting', busy: { tasks: 1 } }),
      '0.1.4 · 0.1.5 已准备好，等手上的事做完',
      'install',
    ],
    [u({ state: 'waiting' }), '0.1.4 · 0.1.5 已准备好', 'install'],
    // Set to manual it waits for the user, whatever the device is doing.
    [
      u({ state: 'ready', busy: { tasks: 1 } }),
      '0.1.4 · 0.1.5 已准备好',
      'install',
    ],
    [u({ state: 'installing' }), '0.1.4 · 正在更新到 0.1.5', null],
    [
      u({ state: 'failed', error: '没能替换程序：磁盘满了' }),
      '0.1.4 · 没能替换程序：磁盘满了',
      'retry',
    ],
  ] as const)('%j', (st, text, action) => {
    expect(updateText('0.1.4', st)).toBe(text);
    expect(updateAction(st)).toBe(action);
  });

  it('names a state it does not know by the version alone', () => {
    const st = u({ state: 'paused' as never });
    expect(updateText('0.1.4', st)).toBe('0.1.4');
    expect(updateAction(st)).toBeNull();
  });

  it.each([
    [{ tasks: 2 }, '2 个任务没做完'],
    [{ background: 1 }, '1 个后台命令或子 Agent 在运行'],
    [{ side_questions: 1 }, '1 个侧边追问还没答完'],
    [{ hosted: 1 }, '其他设备正在用这台的 Agent'],
    [{ relays: 3 }, '正在替其他设备转发模型请求'],
    [{ installs: 1 }, '正在安装 Agent'],
    [{ clones: 2 }, '2 个仓库正在下载'],
    [{ terminals: 1 }, '1 个终端开着'],
    [{ tasks: 2, terminals: 1 }, '2 个任务没做完，1 个终端开着'],
    [{}, ''],
  ])('busy with %j', (b, text) => expect(busyText(b)).toBe(text));

  it('updates by itself unless set to manual', () => {
    expect(autoUpdates({})).toBe(true);
    expect(autoUpdates({ auto_update: true })).toBe(true);
    expect(autoUpdates({ auto_update: false })).toBe(false);
  });

  it('is updating until the new version answers, for two minutes at most', () => {
    const at = { to: '0.1.5', since: 1_000 };
    expect(stillUpdating(null, '0.1.4', 1_000)).toBe(false);
    expect(stillUpdating(at, '0.1.4', 60_000)).toBe(true);
    expect(stillUpdating(at, '0.1.5', 60_000)).toBe(false);
    expect(stillUpdating(at, '0.1.4', 121_001)).toBe(false);
  });
});

describe('the rows on the device page', () => {
  const rows = (over: Partial<Parameters<typeof UpdateRows>[0]> = {}) =>
    renderToStaticMarkup(
      <UpdateRows
        version="0.1.4"
        service={{ installed: true, managed_by: 'script' }}
        update={u({ state: 'waiting' })}
        auto
        updating={false}
        error=""
        onAct={() => {}}
        onAuto={() => {}}
        {...over}
      />,
    );

  it('offers the way to update and the update itself where the install script put riftd', () => {
    const html = rows();
    expect(html).toContain('后台服务 0.1.4 · 0.1.5 已准备好');
    expect(html).toContain('安装脚本安装 · 已设为开机自启');
    expect(html).toMatch(/<button[^>]*>立即更新<\/button>/);
    expect(html).toMatch(/<option value="auto" selected="">空闲时自动更新</);
    expect(html).toMatch(/<option value="manual">手动更新</);
    expect(rows({ auto: false })).toMatch(
      /<option value="manual" selected="">手动更新</,
    );
  });

  it('believes the device about its version', () => {
    expect(
      rows({ update: u({ state: 'current', version: '0.1.5' }) }),
    ).toContain('后台服务 0.1.5 · 已是最新');
  });

  it('cannot change the way to update before the settings are read', () => {
    expect(rows({ auto: undefined })).toMatch(/<select[^>]*disabled=""/);
  });

  it('leaves a riftd that came with the desktop app to that app', () => {
    const html = rows({ service: { installed: true, managed_by: 'desktop' } });
    expect(html).toContain('随桌面端更新');
    expect(html).not.toContain('更新方式');
    expect(html).not.toContain('立即更新');
    expect(html).not.toContain('已准备好');
  });

  it.each([
    ['one started by hand', { installed: false, managed_by: 'manual' }],
    ['one too old to say', undefined],
  ] as const)('shows only the version of %s', (_, service) => {
    const html = rows({ service, update: null });
    expect(html).toContain('后台服务 0.1.4');
    expect(html).not.toContain('更新方式');
    expect(html).not.toContain('<button');
  });

  it('shows only the version of a riftd that cannot update yet', () => {
    const html = rows({ update: null });
    expect(html).toContain('后台服务 0.1.4');
    expect(html).not.toContain('更新方式');
    expect(html).not.toContain('<button');
  });

  it('says it is updating while the device is away, not that something failed', () => {
    const html = rows({ updating: true, error: '这台设备现在离线' });
    expect(html).toContain('正在更新到 0.1.5');
    expect(html).not.toContain('这台设备现在离线');
    expect(html).not.toContain('<button');
  });

  it('shows what went wrong', () => {
    expect(rows({ error: '还没有下载好的新版本' })).toMatch(
      /role="alert"[^>]*>还没有下载好的新版本/,
    );
  });
});

describe('the requests', () => {
  it('go to the device itself or through this one', () => {
    expect(routes.update('')).toEqual({ method: 'GET', path: '/v1/update' });
    expect(routes.update('n1')).toEqual({
      method: 'GET',
      path: '/v1/devices/n1/v1/update',
    });
    expect(routes.checkUpdate('n1')).toEqual({
      method: 'POST',
      path: '/v1/devices/n1/v1/update/check',
    });
    expect(routes.installUpdate('n1')).toEqual({
      method: 'POST',
      path: '/v1/devices/n1/v1/update/install',
    });
    expect(
      routes.setDeviceSettings('n1', { auto_update: false }),
    ).toMatchObject({ body: { auto_update: false } });
    expect(
      routes.setDeviceSettings('n1', { auto_update: 'no' as never }),
    ).toMatchObject({ body: {} });
  });

  it('work the same on the web, where there is no device of its own', async () => {
    const fetch = vi.fn(
      async () =>
        new Response('{"state":"current"}', {
          headers: { 'Content-Type': 'application/json' },
        }),
    );
    const rift = createWebRift({ fetch } as never);
    expect(await rift.update('')).toMatchObject({ ok: false, status: 404 });
    expect(await rift.update('n1')).toMatchObject({
      ok: true,
      data: { state: 'current' },
    });
    await rift.checkUpdate('n1');
    await rift.installUpdate('n1');
    expect(
      fetch.mock.calls.map((c: unknown[]) => [
        c[0],
        (c[1] as RequestInit).method,
      ]),
    ).toEqual([
      ['/web/api/v1/devices/n1/v1/update', 'GET'],
      ['/web/api/v1/devices/n1/v1/update/check', 'POST'],
      ['/web/api/v1/devices/n1/v1/update/install', 'POST'],
    ]);
  });
});

describe("this app's own update", () => {
  const banner = (status: AppUpdate, error = '') =>
    renderToStaticMarkup(
      <UpdateBannerView
        status={status}
        error={error}
        onInstall={() => {}}
        onCheck={() => {}}
        onPage={() => {}}
      />,
    );
  const about = (status: AppUpdate) =>
    renderToStaticMarkup(
      <AppVersionView
        name="桌面端"
        version="0.1.4"
        status={status}
        error=""
        onInstall={() => {}}
        onCheck={() => {}}
        onPage={() => {}}
      />,
    );

  it('is told of beside the tasks once it only takes a restart', () => {
    expect(banner({ state: 'ready', latest: '0.1.5' })).toMatch(
      /新版本 0\.1\.5 已准备好.*<button[^>]*>重启更新<\/button>/,
    );
    // What came of pressing it is said where it was pressed.
    expect(
      banner(
        { state: 'failed', latest: '0.1.5', error: '没能换上' },
        '没能换上',
      ),
    ).toMatch(/没能换上.*<button[^>]*>重试<\/button>/);
    expect(
      banner({
        state: 'failed',
        latest: '0.1.5',
        error: '先把 Rift 拖进“应用程序”文件夹',
        manual: true,
      }),
    ).toMatch(/有新版本 0\.1\.5.*先把 Rift.*<button[^>]*>打开下载页<\/button>/);
    const now = banner({ state: 'installing', latest: '0.1.5' });
    expect(now).toContain('正在更新到 0.1.5');
    expect(now).not.toContain('<button');
    for (const state of [
      'off',
      'checking',
      'current',
      'downloading',
      'failed',
    ] as const)
      expect(banner({ state })).toBe('');
  });

  it.each([
    [{ state: 'off' }, '>0.1.4<', null],
    [{ state: 'current' }, '0.1.4 · 已是最新', '检查更新'],
    [{ state: 'ready', latest: '0.1.5' }, '0.1.5 已准备好', '重启更新'],
    [{ state: 'failed', error: '不行' }, '0.1.4 · 不行', '重试'],
    [
      { state: 'failed', error: '先拖进去', manual: true },
      '先拖进去',
      '打开下载页',
    ],
  ] as const)('is in the settings: %j', (status, text, button) => {
    const html = about(status);
    expect(html).toContain(text);
    if (button) expect(html).toContain(`>${button}</button>`);
    else expect(html).not.toContain('<button');
  });
});
