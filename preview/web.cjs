// web.cjs <out dir>: the conversation in the web app, in every look
const root = process.env.ROOT || require('child_process').execSync('git rev-parse --show-toplevel', { cwd: __dirname }).toString().trim(); const url = `http://127.0.0.1:${process.env.PREVIEW_PORT || 18991}/`;
const { chromium } = require(root + '/desktop/node_modules/playwright-core');
const fs = require('fs');
const out = process.argv[2] || __dirname + '/out/shots';
fs.mkdirSync(out, { recursive: true });
(async () => {
  const b = await chromium.launch();
  const looks = [
    ['light', 1440, 1000, 'light', 1], ['dark', 1440, 1000, 'dark', 1],
    ['big', 1440, 1000, 'light', 1.5], ['narrow', 860, 900, 'light', 1], ['narrowbig', 700, 900, 'dark', 1.3], ['phone', 390, 844, 'light', 1],
  ].filter((l) => !process.env.LOOKS || process.env.LOOKS.split(' ').includes(l[0]));
  for (const [name, w, h, scheme, zoom] of looks) {
    const c = await b.newContext({ viewport: { width: Math.round(w / zoom), height: Math.round(h / zoom) }, deviceScaleFactor: 2 * zoom, colorScheme: scheme, locale: 'zh-CN' });
    const p = await c.newPage();
    p.on('pageerror', (e) => console.log(name, 'error', e.message));
    await p.goto(url);
    await p.getByLabel('登录名').fill('tester');
    await p.getByLabel('密码').fill('correct horse');
    await p.keyboard.press('Enter');
    await p.waitForTimeout(2500);
    const boss = p.locator('.boss-row .item').first();
    if (!(await boss.isVisible())) { const s = p.getByRole('button', { name: /展开左侧栏/ }).first(); if (await s.isVisible()) await s.click(); await p.waitForTimeout(500); }
    await boss.click();
    await p.waitForTimeout(2500);
    const wide = await p.evaluate(() => { const f = document.querySelector('.feed'); return f && [f.scrollWidth, f.clientWidth]; });
    console.log(name, 'lines', await p.locator('.progress').count(), 'marks', await p.locator('.reply-mark').allTextContents(), 'overflow', wide);
    await p.screenshot({ path: `${out}/${name}-end.png` });
    await p.evaluate(() => { document.querySelector('.feed').dispatchEvent(new WheelEvent('wheel')); document.querySelector('.feed').scrollTop = 0; });
    await p.waitForTimeout(400);
    await p.screenshot({ path: `${out}/${name}-top.png` });
    await p.locator('.progress-h').first().click();
    await p.waitForTimeout(300);
    await p.screenshot({ path: `${out}/${name}-open.png` });
    await p.getByTitle('看这一轮的原文').first().click();
    await p.waitForTimeout(300);
    await p.screenshot({ path: `${out}/${name}-whole.png` });
    await c.close();
  }
  await b.close();
})();
