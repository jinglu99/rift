import fs from 'node:fs';
import path from 'node:path';
import { describe, expect, it } from 'vitest';
import { webIcons } from '../../webicons';

const desktop = path.resolve(import.meta.dirname, '../..');
const page = fs.readFileSync(path.join(desktop, 'web.html'), 'utf8');
const icons = (html: string) =>
  [...html.matchAll(/<link\s[^>]*icon"[^>]*href="([^"]+)"/g)].map((m) => m[1]);
const sizeOf = (file: string) =>
  fs.readFileSync(path.join(desktop, file)).readUInt32BE(16);

describe('the web page icons', () => {
  it.each([
    [undefined, 'icon-'],
    ['test', 'icon-test-'],
  ])('edition %s has a tab, home screen and iPhone icon', (edition, prefix) => {
    const found = icons(webIcons(page, edition));
    expect(found).toEqual(
      [16, 32, 192, 180].map((s) => `/assets/web/${prefix}${s}.png`),
    );
    expect(found.map(sizeOf)).toEqual([16, 32, 192, 180]);
  });
});
