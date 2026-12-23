import { describe, expect, it } from 'vitest';
import type { DirListing } from '../../shared/types';
import {
  existsLoader,
  findPaths,
  pathRef,
  remarkPathLinks,
} from '../../shared/pathlinks';

const W = '/w/proj';

describe('pathRef', () => {
  it.each([
    ['internal/api/api.go', { rel: 'internal/api/api.go', dir: false }],
    [
      'internal/api/api.go:42',
      { rel: 'internal/api/api.go', dir: false, line: 42 },
    ],
    [
      'internal/api/api.go:42:7',
      { rel: 'internal/api/api.go', dir: false, line: 42 },
    ],
    ['cmd/main.go#L12', { rel: 'cmd/main.go', dir: false, line: 12 }],
    ['cmd/main.go#L12-L20', { rel: 'cmd/main.go', dir: false, line: 12 }],
    ['README.md', { rel: 'README.md', dir: false }],
    ['main.go:3', { rel: 'main.go', dir: false, line: 3 }],
    ['docs/', { rel: 'docs', dir: true }],
    ['./desktop/src/', { rel: 'desktop/src', dir: true }],
    ['/w/proj/a/b.ts', { rel: 'a/b.ts', dir: false }],
    ['file:///w/proj/a/b.ts:9', { rel: 'a/b.ts', dir: false, line: 9 }],
    ['a/../b.ts', { rel: 'b.ts', dir: false }],
  ])('%s', (raw, want) => {
    expect(pathRef(raw, W)).toEqual({ line: undefined, ...want });
  });

  it.each([
    'https://x.com/a.go',
    'http://localhost:5173',
    'mailto:a@b.c',
    'javascript:alert(1)',
    '~/a.go',
    '/etc/passwd',
    '/w/projX/a.go',
    '../outside.go',
    'Makefile',
    'v1.2.3',
    'notes.abcdefghijk',
    'hello',
    'a b.go',
    '//host/a.go',
    '.',
    '',
  ])('rejects %s', (raw) => {
    expect(pathRef(raw, W)).toBeNull();
  });
});

describe('findPaths', () => {
  const words = (t: string) => findPaths(t, W).map(([s, e]) => t.slice(s, e));
  it('finds paths in prose and trims punctuation around them', () => {
    expect(
      words(
        '改了 internal/api/api.go:42，还有 (docs/README.md)。看 desktop/src/ 和 main.go.',
      ),
    ).toEqual([
      'internal/api/api.go:42',
      'docs/README.md',
      'desktop/src/',
      'main.go',
    ]);
  });
  it('leaves URLs, emails, home paths and plain words alone', () => {
    expect(
      words(
        '见 https://a.com/b.go 或 x@y.com 或 ~/a/b.go 以及 hello world v1.2',
      ),
    ).toEqual([]);
  });
});

type Node = { type: string; value?: string; url?: string; children?: Node[] };
const run = (tree: Node) => {
  remarkPathLinks(W)()(tree);
  return tree;
};

describe('remarkPathLinks', () => {
  it('links paths in text and inline code, and skips links and code blocks', () => {
    const tree = run({
      type: 'root',
      children: [
        {
          type: 'paragraph',
          children: [
            { type: 'text', value: '看 a/b.go 和 ' },
            { type: 'inlineCode', value: 'c.ts:3' },
            { type: 'inlineCode', value: 'npm test' },
            {
              type: 'link',
              url: 'https://x',
              children: [{ type: 'text', value: 'd/e.go' }],
            },
          ],
        },
        { type: 'code', value: 'a/b.go' },
      ],
    });
    const p = tree.children?.[0].children ?? [];
    expect(p.map((n) => n.type)).toEqual([
      'text',
      'link',
      'text',
      'link',
      'inlineCode',
      'link',
    ]);
    expect(p[1]).toEqual({
      type: 'link',
      url: 'a/b.go',
      children: [{ type: 'text', value: 'a/b.go' }],
    });
    expect(p[3].url).toBe('c.ts:3');
    expect(p[3].children?.[0].type).toBe('inlineCode');
    expect(p[5].children?.[0].value).toBe('d/e.go');
    expect(tree.children?.[1]).toEqual({ type: 'code', value: 'a/b.go' });
  });
});

describe('existsLoader', () => {
  const listing = (entries: DirListing['entries']): DirListing => ({
    path: '',
    entries,
    truncated: false,
  });
  it('lists each folder once and tells files from folders', async () => {
    const calls: string[] = [];
    const l = existsLoader(async (rel) => {
      calls.push(rel);
      if (rel === 'a')
        return listing([
          { name: 'b.go', kind: 'file', size: 1 },
          { name: 'c', kind: 'dir', size: 0 },
          { name: 'l', kind: 'other', size: 0 },
        ]);
      if (rel === '') return listing([{ name: 'a', kind: 'dir', size: 0 }]);
      return null;
    });
    expect(await l.check('a/b.go')).toBe('file');
    expect(await l.check('a/c')).toBe('dir');
    expect(await l.check('a/l')).toBeNull();
    expect(await l.check('a/x.go')).toBeNull();
    expect(await l.check('a')).toBe('dir');
    expect(await l.check('z/y.go')).toBeNull();
    expect(l.peek('a/b.go')).toBe('file');
    expect(l.peek('q')).toBeUndefined();
    expect(calls).toEqual(['a', '', 'z']);
  });
  it('looks again for missing paths once the agent may have changed files, and keeps found ones', async () => {
    const calls: string[] = [];
    let names = ['a.md'];
    const l = existsLoader(async (rel) => {
      calls.push(rel);
      return listing(names.map((name) => ({ name, kind: 'file', size: 1 })));
    });
    expect(await l.check('docs/a.md', 1)).toBe('file');
    expect(await l.check('docs/new.md', 1)).toBeNull();
    expect(calls).toEqual(['docs']);

    names = ['new.md'];
    expect(await l.check('docs/new.md', 1)).toBeNull();
    const again = l.check('docs/new.md', 2);
    expect(l.peek('docs/new.md')).toBeNull();
    expect(await again).toBe('file');
    expect(await l.check('docs/a.md', 2)).toBe('file');
    expect(await l.check('docs/other.md', 2)).toBeNull();
    expect(calls).toEqual(['docs', 'docs']);
  });
  it('does not let a slow older listing replace a newer result', async () => {
    const answers: Array<(l: DirListing) => void> = [];
    const l = existsLoader(() => new Promise((r) => answers.push(r)));
    const older = l.check('new.md', 1);
    const newer = l.check('new.md', 2);
    answers[1](listing([{ name: 'new.md', kind: 'file', size: 1 }]));
    expect(await newer).toBe('file');
    answers[0](listing([]));
    expect(await older).toBe('file');
    expect(l.peek('new.md')).toBe('file');
  });
  it('treats a failed listing as missing', async () => {
    const l = existsLoader(() => Promise.reject(new Error('offline')));
    expect(await l.check('a/b.go')).toBeNull();
  });
});
