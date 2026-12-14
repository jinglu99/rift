import { describe, expect, it } from 'vitest';
import { qrPath } from './qr';

const dark = (d: string) =>
  new Set([...d.matchAll(/M(\d+) (\d+)/g)].map((m) => `${m[1]},${m[2]}`));

describe('qrPath', () => {
  it('draws the three finder squares of a valid code', () => {
    const { size, d } = qrPath(
      'rift://join?server=http%3A%2F%2F127.0.0.1%3A8080&code=abc',
    );
    expect(size).toBeGreaterThanOrEqual(21);
    expect((size - 17) % 4).toBe(0);
    const on = dark(d);
    for (const [x, y] of [
      [0, 0],
      [6, 6],
      [size - 1, 0],
      [0, size - 1],
    ])
      expect(on.has(`${x},${y}`)).toBe(true);
    expect(on.has('1,1')).toBe(false);
  });

  it('grows with longer content', () => {
    expect(qrPath('x'.repeat(200)).size).toBeGreaterThan(qrPath('x').size);
  });
});
