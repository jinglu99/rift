import { describe, expect, it } from 'vitest';
import {
  APPEARANCE_KEY,
  defaults,
  loadAppearance,
  saveAppearance,
} from './appearance';
import { contrast, palette, presets } from '../../shared/palette';

const load = (v: unknown) =>
  loadAppearance({
    getItem: (k) =>
      k === APPEARANCE_KEY
        ? typeof v === 'string'
          ? v
          : JSON.stringify(v)
        : null,
  });

describe('loadAppearance', () => {
  it('gives back what was saved', () => {
    const a = {
      font: 'Avenir Next',
      mono: 'Menlo',
      size: 16,
      zoom: 110,
      light: '#eef4ee',
      dark: '#10161f',
      width: 'wide' as const,
    };
    let kept = '';
    saveAppearance({ setItem: (_k, v) => void (kept = v) }, a);
    expect(load(kept)).toEqual(a);
  });

  it.each([
    ['{'],
    ['null'],
    ['[]'],
    ['7'],
    [{ size: 'big', zoom: null, light: 'red', width: 'huge', font: 3 }],
  ])('is the built-in look for %j', (v) => {
    expect(load(v)).toEqual(defaults);
  });

  it('keeps sizes in range and a font name from breaking out of its quotes', () => {
    expect(load({ size: 99, zoom: 1, font: 'A"; x: y' })).toMatchObject({
      size: 20,
      zoom: 80,
      font: 'A; x: y',
    });
  });

  it('is the built-in look when storage is not there', () => {
    const no = () => {
      throw new Error('no');
    };
    expect(loadAppearance({ getItem: no })).toEqual(defaults);
    expect(() => saveAppearance({ setItem: no }, defaults)).not.toThrow();
  });
});

describe('palette', () => {
  const ink = { light: '#0f0f0f', dark: '#ededed' };
  const readable = (bg: string, mode: 'light' | 'dark') => {
    const p = palette(bg, mode);
    for (const on of ['--color-bg', '--color-surface', '--color-code'])
      for (const text of [ink[mode], p['--color-ink-2'], p['--color-ink-3']])
        expect(
          contrast(text, p[on]),
          `${bg} ${mode} ${on} ${text}`,
        ).toBeGreaterThanOrEqual(4.5);
  };

  it.each(['light', 'dark'] as const)(
    'can be read on every %s preset, which stay as they are',
    (mode) => {
      for (const [, c] of presets[mode]) {
        expect(palette(c, mode)['--color-bg']).toBe(c);
        readable(c, mode);
      }
    },
  );

  it('can be read on any colour someone picks', () => {
    for (let i = 0; i < 4096; i++) {
      const c = `#${[i >> 8, (i >> 4) & 15, i & 15].map((v) => (v * 17).toString(16).padStart(2, '0')).join('')}`;
      readable(c, 'light');
      readable(c, 'dark');
    }
  });

  it('comes close to the built-in themes for their own backgrounds', () => {
    const near = (a: string, b: string) => {
      for (const i of [1, 3, 5])
        expect(
          Math.abs(
            parseInt(a.slice(i, i + 2), 16) - parseInt(b.slice(i, i + 2), 16),
          ),
          `${a} ${b}`,
        ).toBeLessThanOrEqual(8);
    };
    const l = palette('#f9f9f6', 'light');
    near(l['--color-surface'], '#fffffc');
    near(l['--color-fill'], '#eaeae6');
    near(l['--color-separator'], '#ccccc8');
    near(l['--color-ink-2'], '#4d4d4a');
    const d = palette('#121212', 'dark');
    near(d['--color-surface'], '#1e1e1e');
    near(d['--color-fill'], '#2a2a2a');
    near(d['--color-separator'], '#383838');
    near(d['--color-ink-2'], '#bdbdbd');
  });
});
