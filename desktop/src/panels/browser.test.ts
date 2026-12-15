import { describe, expect, it } from 'vitest';
import {
  browserKey,
  browserUrl,
  isLocalUrl,
  loadAddress,
  saveAddress,
} from './browser';

describe('browserUrl', () => {
  it.each([
    ['http://localhost:3000', 'http://localhost:3000/'],
    ['localhost:3000', 'http://localhost:3000/'],
    ['  localhost:3000/a?b=1 ', 'http://localhost:3000/a?b=1'],
    ['localhost', 'http://localhost/'],
    ['app.localhost:5173', 'http://app.localhost:5173/'],
    ['127.0.0.1:8080', 'http://127.0.0.1:8080/'],
    ['0.0.0.0:8000/x', 'http://0.0.0.0:8000/x'],
    ['[::1]:3000', 'http://[::1]:3000/'],
    ['example.com', 'https://example.com/'],
    ['example.com:8443/a', 'https://example.com:8443/a'],
    ['https://example.com/a', 'https://example.com/a'],
    ['javascript:alert(1)', null],
    ['file:///etc/passwd', null],
    ['data:text/html,hi', null],
    ['mailto:a@b.c', null],
    ['ftp://example.com', null],
    ['hello world', null],
    ['', null],
    ['   ', null],
  ])('%s', (input, want) => {
    expect(browserUrl(input)).toBe(want);
  });
});

function memory(init: Record<string, string> = {}) {
  const data = { ...init };
  return {
    data,
    getItem: (k: string) => data[k] ?? null,
    setItem: (k: string, v: string) => {
      data[k] = v;
    },
  };
}

describe('remembered address', () => {
  it('is kept per device and task', () => {
    const s = memory();
    saveAddress(s, browserKey('', 't1'), 'http://localhost:3000/');
    saveAddress(s, browserKey('nB', 't1'), 'https://example.com/');
    expect(loadAddress(s, browserKey('', 't1'))).toBe('http://localhost:3000/');
    expect(loadAddress(s, browserKey('nB', 't1'))).toBe('https://example.com/');
    expect(loadAddress(s, browserKey('', 't2'))).toBeNull();
  });

  it.each([['javascript:alert(1)'], ['file:///etc/passwd'], ['{"x":1}'], ['']])(
    'ignores %j',
    (v) => {
      expect(loadAddress(memory({ k: v }), 'k')).toBeNull();
    },
  );

  it('survives storage that throws', () => {
    const broken = {
      getItem: () => {
        throw new Error('no storage');
      },
      setItem: () => {
        throw new Error('full');
      },
    };
    expect(loadAddress(broken, 'k')).toBeNull();
    expect(() => saveAddress(broken, 'k', 'http://x/')).not.toThrow();
  });
});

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
