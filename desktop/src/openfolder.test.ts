import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { folderTarget } from './openfolder';

let dir = '';
beforeEach(() => {
  dir = fs.mkdtempSync(path.join(os.tmpdir(), 'rift-folder-'));
});
afterEach(() => fs.rmSync(dir, { recursive: true, force: true }));

describe('folderTarget', () => {
  it('points at something inside, so the file manager shows the folder itself', () => {
    fs.writeFileSync(path.join(dir, '.git'), '');
    fs.writeFileSync(path.join(dir, 'b.txt'), '');
    fs.mkdirSync(path.join(dir, 'a'));
    expect(folderTarget(dir)).toBe(path.join(dir, 'a'));
  });

  it('points at the folder when there is nothing to show in it', () => {
    fs.writeFileSync(path.join(dir, '.git'), '');
    expect(folderTarget(dir)).toBe(dir);
  });

  it('says when the folder is gone', () => {
    expect(folderTarget(path.join(dir, 'none'))).toBe('');
  });
});
