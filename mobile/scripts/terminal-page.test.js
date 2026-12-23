const page = require('./terminal-page.cjs');

it('is the page made from the installed xterm.js', () => {
  expect(require('../assets/terminal/page.json').html === page()).toBe(true);
});

it('can load nothing and run nothing from elsewhere', () => {
  expect(page()).toContain("default-src 'none'");
  expect(page()).not.toMatch(/<script[^>]+src=/);
  expect(page()).not.toMatch(/<link/);
});
