import { colors } from './tokens';

describe('colors', () => {
  it('light and dark define the same keys', () => {
    expect(Object.keys(colors.dark).sort()).toEqual(
      Object.keys(colors.light).sort(),
    );
  });

  it.each(['light', 'dark', 'status'] as const)(
    '%s uses #RRGGBB values',
    (group) => {
      for (const value of Object.values(colors[group])) {
        expect(value).toMatch(/^#[0-9A-F]{6}$/);
      }
    },
  );
});
