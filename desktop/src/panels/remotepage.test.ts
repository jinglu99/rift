import { describe, expect, it, vi } from 'vitest';
import {
  hereUrl,
  isLocalUrl,
  portOf,
  thereUrl,
} from '../../../shared/localpage';
import type { PortMap } from '../../../shared/types';
import { openHere, shownUrl } from './remotepage';

describe('isLocalUrl', () => {
  it.each([
    ['http://localhost:5173/', true],
    ['https://localhost/', true],
    ['http://app.localhost:3000/x', true],
    ['http://127.0.0.1:8080', true],
    ['http://[::1]:8080/', true],
    ['http://0.0.0.0:3000', true],
    ['https://example.com/', false],
    ['http://localhost.example.com/', false],
    ['http://10.0.0.2:3000/', false],
    ['file:///etc/hosts', false],
    ['not a url', false],
  ])('%s → %s', (url, want) => {
    expect(isLocalUrl(url)).toBe(want);
  });
});

const map = (port: number, local_port: number): PortMap => ({
  id: 'm',
  device_id: 'box',
  port,
  local_port,
});

describe('hereUrl and thereUrl', () => {
  it.each([
    ['http://localhost:3000/a?b=1#c', 3000, 'http://localhost:41000/a?b=1#c'],
    ['http://app.localhost:3000/', 3000, 'http://app.localhost:41000/'],
    ['http://0.0.0.0:3000/', 3000, 'http://127.0.0.1:41000/'],
    ['http://127.0.0.2:3000/', 3000, 'http://127.0.0.1:41000/'],
    ['http://[::1]:3000/', 3000, 'http://[::1]:41000/'],
    ['http://localhost/', 80, 'http://localhost:41000/'],
    ['https://localhost/', 443, 'https://localhost:41000/'],
  ])('%s', (url, port, here) => {
    expect(portOf(url)).toBe(port);
    expect(hereUrl(url, map(port, 41000))).toBe(here);
  });

  it('gives back the address the page has on its device', () => {
    expect(thereUrl('http://localhost:41000/a', map(3000, 41000))).toBe(
      'http://localhost:3000/a',
    );
    expect(thereUrl('http://localhost:41000/', map(80, 41000))).toBe(
      'http://localhost/',
    );
  });
});

describe('openHere', () => {
  it('asks for a port only for a local page of another device', async () => {
    const openPort = vi.fn(async () => ({
      ok: true as const,
      status: 200,
      data: map(3000, 41000),
    }));
    expect(await openHere(openPort, '', 'http://localhost:3000/')).toEqual({
      ok: true,
      url: 'http://localhost:3000/',
    });
    expect(await openHere(openPort, 'box', 'https://example.com/')).toEqual({
      ok: true,
      url: 'https://example.com/',
    });
    expect(openPort).not.toHaveBeenCalled();
    expect(
      await openHere(openPort, 'box', 'http://localhost:3000/x'),
    ).toMatchObject({ ok: true, url: 'http://localhost:41000/x' });
    expect(openPort).toHaveBeenCalledWith('box', 3000, { https: false });
    await openHere(openPort, 'box', 'https://localhost:3000/x', 't1');
    expect(openPort).toHaveBeenLastCalledWith('box', 3000, {
      task: 't1',
      https: true,
    });
  });

  it('passes on why it cannot be opened', async () => {
    const openPort = async () => ({
      ok: false as const,
      status: 502,
      error: '这个端口没有服务在运行',
    });
    expect(await openHere(openPort, 'box', 'http://localhost:3000')).toEqual({
      ok: false,
      error: '这个端口没有服务在运行',
    });
  });

  it('tells when there is no more room, which the user can make', async () => {
    const openPort = async () => ({
      ok: false as const,
      status: 429,
      error: '打开的网页太多，最多 16 个，请先关掉几个',
    });
    expect(
      await openHere(openPort, 'box', 'http://localhost:3000'),
    ).toMatchObject({ ok: false, full: true });
  });
});

describe('shownUrl', () => {
  const maps = [map(3000, 41000), map(8080, 8080)];
  it.each([
    ['', 'http://localhost:9/', 'http://localhost:9/'],
    ['box', 'https://example.com/', 'https://example.com/'],
    ['box', 'http://localhost:41000/a', 'http://localhost:3000/a'],
    ['box', 'http://localhost:8080/', 'http://localhost:8080/'],
    // Not reachable here yet, even though that is the number of a port that is.
    ['box', 'http://localhost:3000/', null],
  ])('%s %s', (device, url, want) => {
    expect(shownUrl(device, url, maps)).toBe(want);
  });
});
