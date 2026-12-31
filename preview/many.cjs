const root = process.env.ROOT || require('child_process').execSync('git rev-parse --show-toplevel', { cwd: __dirname }).toString().trim(); const url = `http://127.0.0.1:${process.env.PREVIEW_PORT || 18991}/`; const { chromium } = require(root + '/desktop/node_modules/playwright-core'); const fs = require('fs');
const out = process.argv[2] || __dirname + '/out/shots-many'; fs.mkdirSync(out, { recursive: true });
(async () => {
  const b = await chromium.launch();
  for (const [name, w, h, scheme] of [['light', 1300, 1000, 'light'], ['dark', 1300, 1000, 'dark'], ['narrow', 640, 900, 'light']]) {
    const c = await b.newContext({ viewport: { width: w, height: h }, deviceScaleFactor: 2, colorScheme: scheme, locale: 'zh-CN' }); const p = await c.newPage(); p.on('pageerror', (e) => console.log('error', e.message));
    await p.goto(url); await p.getByLabel('登录名').fill('tester'); await p.getByLabel('密码').fill('correct horse'); await p.keyboard.press('Enter'); await p.waitForTimeout(3000);
    await p.locator('.boss-row .item').first().click(); await p.waitForTimeout(2500);
    const shot = (n) => p.screenshot({ path: `${out}/${name}-${n}.png` });
    await shot('1-seven'); const line = p.locator('.progress').first(); await line.scrollIntoViewIfNeeded(); await p.waitForTimeout(300); await shot('2-line');
    await p.locator('.progress-h').first().click(); await p.waitForTimeout(300); await line.scrollIntoViewIfNeeded(); await shot('3-five');
    await p.locator('.progress-more').click(); await p.waitForTimeout(300); await shot('4-all'); await p.locator('.progress-more').click();
    await p.locator('.reply-rest').click(); await p.waitForTimeout(300); await p.locator('.reply').last().scrollIntoViewIfNeeded(); await shot('5-rest');
    console.log(name, 'wide', await p.evaluate(() => { const f = document.querySelector('.feed'); return [f.scrollWidth, f.clientWidth]; })); await c.close();
  }
  await b.close();
})();
