import type { WebPreferences } from 'electron';
import { describe, expect, it, vi } from 'vitest';
import {
  browserPartition,
  guardGuest,
  hardenWebview,
  partitionFor,
} from './webview';

describe('hardenWebview', () => {
  it('drops the preload and forces isolation whatever the renderer asked for', () => {
    const prefs: WebPreferences = {
      preload: '/app/preload.cjs',
      nodeIntegration: true,
      nodeIntegrationInSubFrames: true,
      nodeIntegrationInWorker: true,
      contextIsolation: false,
      sandbox: false,
      webSecurity: false,
      allowRunningInsecureContent: true,
      partition: 'persist:main',
    };
    const params: Record<string, string> = {
      src: 'http://localhost:3000',
      preload: 'file:///app/preload.cjs',
      partition: 'persist:main',
    };
    expect(hardenWebview(prefs, params)).toBe(true);
    expect(prefs).toEqual({
      nodeIntegration: false,
      nodeIntegrationInSubFrames: false,
      nodeIntegrationInWorker: false,
      contextIsolation: true,
      sandbox: true,
      webSecurity: true,
      allowRunningInsecureContent: false,
      partition: browserPartition,
    });
    expect(params).toEqual({
      src: 'http://localhost:3000',
      partition: browserPartition,
    });
  });

  it.each([
    [partitionFor('d_Ab-1'), 'persist:rift-browser-d_Ab-1'],
    [partitionFor(''), browserPartition],
    ['persist:rift-browser-../x', browserPartition],
    ['persist:rift-browser2', browserPartition],
    ['persist:main', browserPartition],
    ['', browserPartition],
  ])('partition %j becomes %j', (asked, got) => {
    const prefs: WebPreferences = {};
    const params: Record<string, string> = {
      src: 'http://localhost:3000',
      partition: asked,
    };
    expect(hardenWebview(prefs, params)).toBe(true);
    expect([prefs.partition, params.partition]).toEqual([got, got]);
  });

  it.each([
    ['file:///etc/passwd'],
    ['javascript:alert(1)'],
    ['about:blank'],
    [''],
    [undefined],
  ])('refuses to attach %j', (src) => {
    const params: Record<string, string> = {};
    if (src !== undefined) params.src = src;
    expect(hardenWebview({}, params)).toBe(false);
  });
});

function fakeGuest() {
  const listeners: Record<
    string,
    (e: { preventDefault: () => void; url: string }) => void
  > = {};
  let open: ((d: { url: string }) => { action: string }) | undefined;
  const loadURL = vi.fn(() => Promise.resolve());
  guardGuest({
    on: (event, l) => {
      listeners[event] = l;
    },
    loadURL,
    setWindowOpenHandler: (h) => {
      open = h as unknown as typeof open;
    },
  });
  const nav = (event: string, url: string) => {
    const e = { url, preventDefault: vi.fn() };
    listeners[event](e);
    return e.preventDefault.mock.calls.length > 0;
  };
  return { nav, open: (url: string) => open!({ url }), loadURL };
}

describe('guardGuest', () => {
  it('lets a page move between http(s) addresses and blocks other schemes', () => {
    const g = fakeGuest();
    for (const event of ['will-navigate', 'will-redirect']) {
      expect(g.nav(event, 'http://localhost:3000/b')).toBe(false);
      expect(g.nav(event, 'https://example.com/')).toBe(false);
      expect(g.nav(event, 'file:///etc/passwd')).toBe(true);
      expect(g.nav(event, 'rift://x')).toBe(true);
    }
  });

  it('opens new windows in the same panel, never as windows', () => {
    const g = fakeGuest();
    expect(g.open('http://localhost:3000/new')).toEqual({ action: 'deny' });
    expect(g.loadURL).toHaveBeenCalledWith('http://localhost:3000/new');
    expect(g.open('file:///etc/passwd')).toEqual({ action: 'deny' });
    expect(g.loadURL).toHaveBeenCalledTimes(1);
  });
});
