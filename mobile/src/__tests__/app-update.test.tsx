import type { UpdateStatus } from '@shared/types';
import { act, fireEvent, screen } from 'expo-router/testing-library';

import type { Updater } from '@/rift/node';
import { fakeAppState } from '@/test-utils/app-state';
import { later, openApp } from '@/test-utils/open-app';
import { foldable } from '@/test-utils/pages';

beforeEach(() => void jest.useFakeTimers());
afterEach(() => void jest.useRealTimers());

const updater = (over: Partial<Updater> = {}): Updater => ({
  mayInstall: jest.fn(() => true),
  askToInstall: jest.fn(),
  install: jest.fn(async () => {}),
  ...over,
});
const ready: UpdateStatus = {
  state: 'ready',
  version: '0.1.4',
  latest: '0.1.5',
  size: 52_012_559,
};
type Page = Parameters<typeof openApp>[0];
const open = (u: Updater | undefined, st: UpdateStatus, more?: Page) =>
  openApp({
    updater: u,
    prep: (f) => f.reply('GET', '/v1/update', st),
    ...more,
  });
const button = (name: string) =>
  fireEvent.press(screen.getByRole('button', { name }));

describe('on the first page', () => {
  it('says that a new version is there, and installs it', async () => {
    const done = later<void>();
    const u = updater({ install: jest.fn(() => done.answer) });
    await open(u, ready);
    expect(screen.getByText('新版本 0.1.5 已准备好')).toBeOnTheScreen();
    await button('安装');
    expect(u.install).toHaveBeenCalledTimes(1);
    expect(screen.getByRole('button', { name: '安装' })).toBeBusy();
    // The user said no to the system: nothing went wrong, and it can be done later.
    await done.done(undefined);
    expect(screen.getByRole('button', { name: '安装' })).not.toBeBusy();
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it.each([
    'checking',
    'current',
    'available',
    'downloading',
    'failed',
  ] as const)('keeps quiet while %s', async (state) => {
    await open(updater(), { ...ready, state, error: 'x' });
    expect(screen.queryByText(/新版本/)).toBeNull();
    expect(screen.queryByRole('button', { name: '安装' })).toBeNull();
  });

  it('finds out while it is open', async () => {
    const f = await open(updater(), { ...ready, state: 'downloading' });
    f.reply('GET', '/v1/update', ready);
    await act(async () => jest.advanceTimersByTime(30_000));
    expect(screen.getByText('新版本 0.1.5 已准备好')).toBeOnTheScreen();
  });

  it('is over the list where that is beside a task', async () => {
    await open(updater(), ready, { size: foldable, url: '/task/nA/t1' });
    expect(screen.getByText('新版本 0.1.5 已准备好')).toBeOnTheScreen();
  });

  it('explains what the system wants first, and goes there', async () => {
    const u = updater({ mayInstall: jest.fn(() => false) });
    await open(u, ready);
    await button('安装');
    expect(screen.getByText('先允许 Rift 安装应用')).toBeOnTheScreen();
    expect(u.askToInstall).not.toHaveBeenCalled();
    await button('去设置');
    expect(u.askToInstall).toHaveBeenCalledTimes(1);
    expect(u.install).not.toHaveBeenCalled();
    // Back from there.
    jest.mocked(u.mayInstall).mockReturnValue(true);
    await button('安装');
    expect(u.install).toHaveBeenCalledTimes(1);
  });

  it('can be tried again when the system never says what came of it', async () => {
    const app = fakeAppState();
    const u = updater({ install: jest.fn(() => new Promise<void>(() => {})) });
    await open(u, ready);
    await button('安装');
    expect(screen.getByRole('button', { name: '安装' })).toBeBusy();
    // The user has left the system's question for the home screen, and comes back.
    await app.set('background');
    await app.set('active');
    expect(screen.getByRole('button', { name: '安装' })).not.toBeBusy();
    await button('安装');
    expect(u.install).toHaveBeenCalledTimes(2);
    app.restore();
  });

  it('says why it did not work', async () => {
    const u = updater({
      install: async () => {
        throw new Error(
          'Call to function RiftNode.installUpdate has been rejected.\n→ Caused by: 手机空间不够，清理一些再试',
        );
      },
    });
    await open(u, ready);
    await button('安装');
    expect(screen.getByRole('alert')).toHaveTextContent(
      '手机空间不够，清理一些再试',
    );
  });
});

describe('in the settings', () => {
  const about = { url: '/settings/about' };

  it.each([
    [{ ...ready, state: 'current' }, '0.1.4，已是最新', '检查更新'],
    [ready, '0.1.4，0.1.5 已准备好', '安装'],
    [
      { ...ready, state: 'failed', error: '更新包校验没通过' },
      '0.1.4，更新包校验没通过',
      '重试',
    ],
  ] as const)('%j', async (st, text, action) => {
    await open(updater(), st, about);
    expect(screen.getByText(text)).toBeOnTheScreen();
    expect(screen.getByRole('button', { name: action })).toBeOnTheScreen();
  });

  it('downloads over a network that costs something only when told to', async () => {
    const f = await open(updater(), { ...ready, state: 'available' }, about);
    f.reply('POST', '/v1/update/check', { ...ready, state: 'checking' });
    expect(
      screen.getByText('0.1.4，有新版本 0.1.5（52 MB）'),
    ).toBeOnTheScreen();
    await button('下载');
    expect(f.sent('POST /v1/update/check')).toEqual([{ download: true }]);
  });

  it('checks without a word about downloading', async () => {
    const f = await open(updater(), { ...ready, state: 'current' }, about);
    f.reply('POST', '/v1/update/check', { ...ready, state: 'checking' });
    await button('检查更新');
    expect(f.sent('POST /v1/update/check')).toEqual([undefined]);
    expect(screen.getByText('0.1.4，正在检查')).toBeOnTheScreen();
  });

  it.each([
    ['a phone that cannot', undefined, ready],
    ['a build that does not', updater(), { state: 'off', version: '0.1.4' }],
  ] as const)('shows only the version on %s', async (_, u, st) => {
    await open(u, st, about);
    expect(screen.getByText('手机端版本')).toBeOnTheScreen();
    expect(screen.queryByText(/已准备好/)).toBeNull();
    expect(
      screen.queryByRole('button', { name: /检查更新|安装|重试/ }),
    ).toBeNull();
  });
});
