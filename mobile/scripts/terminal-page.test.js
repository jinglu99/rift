const page = require('./terminal-page.cjs');

it('is the page made from the installed xterm.js', () => {
  expect(require('../assets/terminal/page.json').html === page()).toBe(true);
});

it('can load nothing and run nothing from elsewhere', () => {
  expect(page()).toContain("default-src 'none'");
  expect(page()).not.toMatch(/<script[^>]+src=/);
  expect(page()).not.toMatch(/<link/);
});

describe('the last link on the screen', () => {
  const rows = (...lines) =>
    lines.map((l) =>
      Array.isArray(l)
        ? { text: l[0], wrapped: true }
        : { text: l, wrapped: false },
    );
  it.each([
    ['nothing there', rows('$ ls', 'a b'), ''],
    [
      'one of two',
      rows('see https://a.example/1', 'or https://b.example/2 .'),
      'https://b.example/2',
    ],
    [
      'broken by the terminal',
      rows('https://a.exa', ['mple/x?y=1'], '$'),
      'https://a.example/x?y=1',
    ],
    [
      'broken by the program',
      rows('https://a.exa', 'mple/x?y=1', '', 'Paste code'),
      'https://a.example/x?y=1',
    ],
    [
      'not going on after a full line',
      rows('https://a.exa', ' next'),
      'https://a.exa',
    ],
  ])('%s', (_, r, url) => {
    expect(page.lastLink(r, 13)).toBe(url);
  });
});
