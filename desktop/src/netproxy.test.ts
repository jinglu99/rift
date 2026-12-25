import { describe, expect, it } from 'vitest';
import {
  knowsProxies,
  proxyDraft,
  proxyProblem,
  proxySetting,
  proxySummary,
  proxyText,
  sendingDevices,
} from '../../shared/netproxy';
import {
  checkProviderForm,
  emptyProviderForm,
  probeReady,
  probeRequest,
} from '../../shared/providers';
import type { Device, ProviderView, RouteMode } from '../../shared/types';

const custom = (url: string) => ({ mode: 'custom' as const, url });

describe('proxyProblem', () => {
  it.each([
    '127.0.0.1:7890',
    ' http://127.0.0.1:7890/ ',
    'https://me:p%40ss@proxy.corp:8443',
    'socks5://[::1]:1080',
  ])('takes %s', (url) => expect(proxyProblem(custom(url))).toBe(''));

  it.each([
    ['', '请填写代理地址'],
    ['ftp://h:1', '开头'],
    ['http://127.0.0.1', '端口'],
    ['http://a b:80', '端口'],
  ])('refuses %j', (url, why) =>
    expect(proxyProblem(custom(url))).toContain(why),
  );

  it('lets no password be typed on the web, and minds only the way chosen', () => {
    const url = 'http://me:secret@h:1';
    expect(proxyProblem(custom(url), true)).toContain('网页版不能填写代理密码');
    expect(proxyProblem(custom('http://me@h:1'), true)).toBe('');
    expect(proxyProblem({ mode: 'none', url: 'nonsense' })).toBe('');
  });
});

it('says what each device uses, without the user name', () => {
  const a = { name: 'mbp', set: custom('socks5://me@10.0.0.2:1080') };
  const b = { name: 'box' };
  expect(proxyText(a.set)).toBe('经 10.0.0.2:1080');
  expect(proxySummary([])).toBe('跟随启动环境');
  expect(proxySummary([b, { name: 'c' }])).toBe('跟随启动环境');
  expect(proxySummary([a])).toBe('经 10.0.0.2:1080');
  expect(proxySummary([a, b])).toBe('mbp 经 10.0.0.2:1080；其他跟随启动环境');
  expect(proxySummary([a, { name: 'box', set: { mode: 'none' } }])).toBe(
    'mbp 经 10.0.0.2:1080；box 不用代理',
  );
});

it('sends only what the way chosen needs', () => {
  expect(proxySetting({ mode: 'none', url: 'http://h:1' })).toEqual({
    mode: 'none',
  });
  expect(proxySetting(custom(' h:1 '))).toEqual(custom('h:1'));
  expect(proxyDraft(undefined)).toEqual({ mode: 'follow', url: '' });
});

it('tells a riftd from before proxies', () => {
  expect(knowsProxies({})).toBe(false);
  expect(knowsProxies({ proxies: null })).toBe(false);
  expect(knowsProxies({ proxies: {} })).toBe(true);
});

it('is set where requests leave: own devices online that go direct', () => {
  const dev = (id: string, over: Partial<Device> = {}) =>
    ({
      online: true,
      local: false,
      info: { device_id: id, name: id },
      ...over,
    }) as unknown as Device;
  const st = (device_id: string, mode: RouteMode) => ({ device_id, mode });
  const v = (...d: ReturnType<typeof st>[]) =>
    ({ self: d[0], devices: d }) as unknown as ProviderView;
  const all = [
    dev('a', { local: true }),
    dev('b'),
    dev('c'),
    dev('off', { online: false }),
    dev('mei', { mine: false }),
  ];
  const ids = (x: ProviderView) =>
    sendingDevices(x, all).map((d) => d.info.device_id);
  expect(
    ids(
      v(st('a', 'via'), st('b', 'direct'), st('c', 'off'), st('off', 'direct')),
    ),
  ).toEqual(['b']);
  expect(ids(v(st('a', 'direct'), st('mei', 'direct')))).toEqual(['a']);
  // Nobody logged in: the provider is this computer's own.
  expect(ids(v(st('local', 'direct')))).toEqual(['a']);
});

describe('the proxy of a provider being added', () => {
  const f = {
    ...emptyProviderForm(),
    name: 'x',
    baseUrl: 'https://a.example',
    apiKey: 'k',
    models: ['m'],
  };
  it('goes with fetching and testing, and holds them while it is half typed', () => {
    expect(probeRequest(f, null)).not.toHaveProperty('proxy');
    expect(
      probeRequest({ ...f, proxy: { mode: 'follow', url: '' } }, null),
    ).not.toHaveProperty('proxy');
    const good = { ...f, proxy: custom('h:1') };
    expect(probeRequest(good, null).proxy).toEqual(custom('h:1'));
    expect(probeReady(good, null)).toBe('ok');
    expect(checkProviderForm(good, true)).toBe('');
    const half = { ...f, proxy: custom('http://h') };
    expect(probeReady(half, null)).toBe('url');
    expect(checkProviderForm(half, true)).toContain('端口');
  });
});
