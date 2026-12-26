import { afterEach, expect, it, vi } from 'vitest';

afterEach(() => {
  vi.unstubAllGlobals();
  vi.resetModules();
});

const reading = async (...answers: (string[] | Error)[]) => {
  const query = vi.fn(async () => {
    const a = answers[query.mock.calls.length - 1] ?? [];
    if (a instanceof Error) throw a;
    return a.map((family) => ({ family }));
  });
  vi.stubGlobal('window', { queryLocalFonts: query });
  const { localFonts } = await import('./FontPicker');
  return { query, localFonts };
};

it('reads the fonts of this computer once', async () => {
  const { query, localFonts } = await reading(['B', 'A', 'B']);
  expect(await localFonts()).toEqual(['A', 'B']);
  expect(await localFonts()).toEqual(['A', 'B']);
  expect(query).toHaveBeenCalledTimes(1);
});

it('tries again after a read that gave nothing', async () => {
  const { localFonts } = await reading(new Error('no user activation'), ['A']);
  expect(await localFonts()).toEqual([]);
  expect(await localFonts()).toEqual(['A']);
});
