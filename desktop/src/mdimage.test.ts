import { describe, expect, it, vi } from 'vitest';
import type { Event, FileContent } from '../../shared/types';
import {
  attachmentId,
  cachedLoader,
  fileGeneration,
  imageLoader,
  projectImagePath,
} from '../../shared/mdimage';

describe('projectImagePath', () => {
  it.each([
    ['shot.png', 'shot.png'],
    ['./out/shot.png', 'out/shot.png'],
    ['out/../shot.png', 'shot.png'],
    ['/w/out/shot.png', 'out/shot.png'],
    ['/w/', ''],
    ['file:///w/out/shot.png', 'out/shot.png'],
    ['file:///w/my%20shot.png', 'my shot.png'],
    ['my%20shot.png', 'my shot.png'],
    ['/w2/shot.png', ''],
    ['/etc/passwd', ''],
    ['../shot.png', ''],
    ['out/../../shot.png', ''],
    ['file:///etc/x.png', ''],
    ['https://x/a.png', ''],
    ['http://x/a.png', ''],
    ['data:image/png;base64,AAAA', ''],
    ['//x/a.png', ''],
    ['~/a.png', ''],
    ['%zz.png', ''],
    ['', ''],
  ])('%s', (src, want) => {
    expect(projectImagePath(src, '/w')).toBe(want);
  });

  it('works with a trailing slash on the project and without a project', () => {
    expect(projectImagePath('/w/a.png', '/w/')).toBe('a.png');
    expect(projectImagePath('a.png', '')).toBe('');
  });
});

describe('imageLoader', () => {
  const img: FileContent = {
    path: 'a.png',
    size: 3,
    kind: 'image',
    mime: 'image/png',
    data: 'AAA=',
  };

  it('reads each path once and keeps the data URL', async () => {
    const read = vi.fn(async () => ({ ok: true as const, data: img }));
    const l = imageLoader(read);
    expect(l.peek('a.png')).toBeUndefined();
    const [a, b] = await Promise.all([l.load('a.png'), l.load('a.png')]);
    expect(a).toBe('data:image/png;base64,AAA=');
    expect(b).toBe(a);
    expect(l.peek('a.png')).toBe(a);
    expect(read).toHaveBeenCalledTimes(1);
  });

  it('gives null for failures, non-images and files too large', async () => {
    const replies = {
      err: { ok: false as const, error: '只有设备主人能浏览项目文件' },
      text: { ok: true as const, data: { ...img, kind: 'text' as const } },
      big: {
        ok: true as const,
        data: { path: 'b', size: 9, kind: 'too_large' as const },
      },
    };
    const l = imageLoader(async (rel) => replies[rel as keyof typeof replies]);
    for (const rel of Object.keys(replies)) {
      expect(await l.load(rel)).toBeNull();
      expect(l.peek(rel)).toBeNull();
    }
  });

  it('gives null when reading throws', async () => {
    const l = imageLoader(async () => {
      throw new Error('offline');
    });
    expect(await l.load('a.png')).toBeNull();
  });
});

describe('cachedLoader', () => {
  it('keeps what went wrong', async () => {
    const l = cachedLoader(async (key) => {
      if (key === 'a') throw new Error('设备不在线');
      return null;
    });
    expect(l.why?.('a')).toBe('');
    expect(await l.load('a')).toBeNull();
    expect(await l.load('b')).toBeNull();
    expect(l.why?.('a')).toBe('设备不在线');
    expect(l.why?.('b')).toBe('');
  });

  it('reads again for a newer generation and shows the old result meanwhile', async () => {
    let version = 'v1';
    const fetch = vi.fn((key: string) => Promise.resolve(`${key}@${version}`));
    const l = cachedLoader(fetch);
    expect(await l.load('a.png', 0)).toBe('a.png@v1');
    expect(await l.load('a.png', 0)).toBe('a.png@v1');
    expect(fetch).toHaveBeenCalledTimes(1);

    version = 'v2';
    const next = l.load('a.png', 1);
    expect(l.peek('a.png')).toBe('a.png@v1');
    expect(await next).toBe('a.png@v2');
    expect(await l.load('a.png', 1)).toBe('a.png@v2');
    expect(await l.load('a.png', 0)).toBe('a.png@v2');
    expect(fetch).toHaveBeenCalledTimes(2);
  });
});

describe('fileGeneration', () => {
  it('counts the tool results, since any step may rewrite a file', () => {
    const ev = (seq: number, type: Event['type']): Event => ({
      task_id: 't1',
      seq,
      ts: '',
      type,
    });
    expect(fileGeneration([])).toBe(0);
    expect(
      fileGeneration([
        ev(1, 'user_message'),
        ev(2, 'tool_call'),
        ev(3, 'tool_result'),
        ev(4, 'assistant_text'),
        ev(5, 'tool_result'),
      ]),
    ).toBe(2);
  });
});

describe('attachmentId', () => {
  it.each([
    ['rift-attachment://a_12ab', 'a_12ab'],
    ['rift-attachment://', ''],
    ['rift-attachment://a/../b', ''],
    ['rift-attachment://a?x=1', ''],
    ['https://rift-attachment://a_1', ''],
    ['a_1', ''],
  ])('%s → %s', (src, want) => {
    expect(attachmentId(src)).toBe(want);
  });
});
