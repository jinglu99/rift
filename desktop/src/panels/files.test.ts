import { describe, expect, it } from 'vitest';
import type { FileContent } from '../../../shared/types';
import {
  childPath,
  folders,
  gutter,
  preview,
  revealFolders,
  sizeText,
} from '../../../shared/files';

const file = (f: Partial<FileContent>): FileContent => ({
  path: 'a.txt',
  size: 1,
  kind: 'text',
  ...f,
});

describe('preview', () => {
  it.each([
    [file({ path: 'main.go', text: 'x' }), { as: 'code', text: 'x' }],
    [
      file({ path: 'docs/README.md', text: '# t' }),
      { as: 'markdown', text: '# t' },
    ],
    [file({ path: 'NOTES.MARKDOWN', text: '' }), { as: 'markdown', text: '' }],
    [file({ path: 'md', text: 'x' }), { as: 'code', text: 'x' }],
    [
      file({ path: 'a.png', kind: 'image', mime: 'image/png', data: 'QUJD' }),
      { as: 'image', src: 'data:image/png;base64,QUJD' },
    ],
    [file({ path: 'big.md', kind: 'too_large' }), { as: 'too_large' }],
    [file({ path: 'a.bin', kind: 'binary' }), { as: 'binary' }],
  ])('%o', (f, want) => {
    expect(preview(f)).toEqual(want);
  });
});

describe('gutter', () => {
  it.each([
    ['', '1'],
    ['a', '1'],
    ['a\n', '1'],
    ['a\nb', '1\n2'],
    ['a\n\nb\n', '1\n2\n3'],
  ])('%j', (text, want) => {
    expect(gutter(text)).toBe(want);
  });
});

it('joins child paths from the root', () => {
  expect(childPath('', 'src')).toBe('src');
  expect(childPath('src', 'a.ts')).toBe('src/a.ts');
});

it('formats sizes', () => {
  expect(sizeText(7)).toBe('7 字节');
  expect(sizeText(2048)).toBe('2 KB');
  expect(sizeText(1.5 * 1024 * 1024)).toBe('1.5 MB');
});

describe('revealFolders', () => {
  it('opens the folders above a file, and a folder itself', () => {
    expect(folders('a/b/c')).toEqual(['a', 'a/b', 'a/b/c']);
    expect(folders('')).toEqual([]);
    expect(revealFolders({ rel: 'a/b/c.go', kind: 'file' })).toEqual([
      'a',
      'a/b',
    ]);
    expect(revealFolders({ rel: 'top.go', kind: 'file' })).toEqual([]);
    expect(revealFolders({ rel: 'a/b', kind: 'dir' })).toEqual(['a', 'a/b']);
  });
});
