import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { describe, expect, it, vi } from 'vitest';
import { checkNote, electronNotifier } from './notifier';
import { fileNotifier } from './filenotifier';

const note = { key: 'nB/t1', title: '修登录页', body: '已完成' };

describe('checkNote', () => {
  it('accepts a complete note', () => {
    expect(checkNote(note)).toEqual(note);
  });

  it.each([
    ['nothing', undefined],
    ['a string', 'hi'],
    ['a missing key', { title: 'a', body: 'b' }],
    ['a non-string title', { key: 'k', title: 3, body: 'b' }],
    ['an empty body', { key: 'k', title: 'a', body: '' }],
  ])('rejects %s', (_, v) => {
    expect(checkNote(v)).toBeNull();
  });

  it('cuts overlong text', () => {
    const got = checkNote({ ...note, body: 'x'.repeat(1000) });
    expect(got?.body).toHaveLength(300);
  });
});

describe('electronNotifier', () => {
  it('shows the note and runs onClick when it is clicked', () => {
    const handlers: Record<string, () => void> = {};
    const show = vi.fn();
    const make = vi.fn(() => ({
      on: (e: string, fn: () => void) => {
        handlers[e] = fn;
      },
      show,
    }));
    const onClick = vi.fn();
    electronNotifier(make)(note, onClick);
    expect(make).toHaveBeenCalledWith({ title: '修登录页', body: '已完成' });
    expect(show).toHaveBeenCalledOnce();
    expect(onClick).not.toHaveBeenCalled();
    handlers.click();
    expect(onClick).toHaveBeenCalledOnce();
  });
});

describe('fileNotifier', () => {
  it('appends one JSON line per note', () => {
    const file = path.join(
      fs.mkdtempSync(path.join(os.tmpdir(), 'notes')),
      'n.log',
    );
    const n = fileNotifier(file);
    n(note, () => {});
    n({ ...note, body: '等你处理' }, () => {});
    const lines = fs.readFileSync(file, 'utf8').trim().split('\n');
    expect(lines.map((l) => JSON.parse(l).body)).toEqual([
      '已完成',
      '等你处理',
    ]);
  });
});
