import { expect, type Page, test } from '@playwright/test';
import fs from 'node:fs';
import http from 'node:http';
import type net from 'node:net';
import path from 'node:path';
import { launch, riftdCall, type Rig } from './launch';

let rig: Rig | undefined;
let site: http.Server | undefined;
test.afterEach(async () => {
  await rig?.close();
  rig = undefined;
  await new Promise((r) => (site ? site.close(r) : r(null)));
  site = undefined;
});

// A local preview with two pages; the first counts its visits so a reload is visible.
async function startSite(): Promise<string> {
  let visits = 0;
  site = http.createServer((req, res) => {
    res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
    if (req.url === '/two') return res.end('<h1>第二页</h1>');
    visits += 1;
    res.end(
      `<h1>第一页</h1><p>访问 ${visits} 次</p><a href="/two">去第二页</a>`,
    );
  });
  await new Promise<void>((r) => site!.listen(0, '127.0.0.1', r));
  return `127.0.0.1:${(site.address() as net.AddressInfo).port}`;
}

// Runs in the web page inside the panel, the only way into it from the window. As a user
// gesture, so Chromium does not mark the page it leaves as skippable for 后退.
const inPage = (page: Page, code: string) =>
  page.evaluate(
    (c) =>
      (
        document.querySelector('webview') as unknown as {
          executeJavaScript(c: string, userGesture: boolean): Promise<unknown>;
        }
      ).executeJavaScript(c, true),
    code,
  );
const pageText = (page: Page) => () =>
  inPage(page, 'document.body.innerText').catch(() => '');

async function openBrowser(page: Page) {
  await page.getByRole('button', { name: '右侧栏' }).click();
  await page
    .getByRole('region', { name: '添加面板' })
    .getByRole('button', { name: /^浏览器/ })
    .click();
  return page.getByRole('tabpanel', { name: '浏览器' });
}

test('opens a local page in the browser panel: address bar, back, forward, reload, kept per task', async () => {
  const host = await startSite();
  rig = await launch();
  const { page } = rig;
  await page.getByRole('button', { name: /^新建任务/ }).click();
  await page.getByLabel('要做的事').fill('预览');
  await page.getByLabel('要做的事').press('Enter');
  await expect(page.getByText('收到：预览')).toBeVisible();

  const panel = await openBrowser(page);
  await expect(page.getByRole('tab', { name: '浏览器' })).toHaveAttribute(
    'aria-selected',
    'true',
  );
  const address = panel.getByLabel('地址');
  const back = panel.getByRole('button', { name: '后退' });
  const forward = panel.getByRole('button', { name: '前进' });
  await expect(back).toBeDisabled();
  await expect(panel.getByRole('button', { name: '刷新' })).toBeDisabled();

  await address.fill('file:///etc/passwd');
  await address.press('Enter');
  await expect(panel.getByRole('alert')).toHaveText(
    '只能打开 http 或 https 网页',
  );
  await expect(panel.locator('webview')).toHaveCount(0);

  await address.fill(host);
  await address.press('Enter');
  await expect(panel.getByRole('alert')).toHaveCount(0);
  await expect.poll(pageText(page)).toContain('访问 1 次');
  await expect(address).toHaveValue(`http://${host}/`);

  // The page gets no preload: Rift's bridge, Node and require are all missing in it.
  expect(await page.evaluate(() => typeof window.rift)).toBe('object');
  expect(
    await inPage(
      page,
      '[typeof window.rift, typeof require, typeof process, typeof module].join()',
    ),
  ).toBe('undefined,undefined,undefined,undefined');

  await inPage(page, "document.querySelector('a').click()");
  await expect.poll(pageText(page)).toContain('第二页');
  await expect(address).toHaveValue(`http://${host}/two`);
  await expect(back).toBeEnabled();
  await expect(forward).toBeDisabled();

  await back.click();
  await expect.poll(pageText(page)).toContain('第一页');
  await expect(address).toHaveValue(`http://${host}/`);
  await expect(forward).toBeEnabled();
  await forward.click();
  await expect.poll(pageText(page)).toContain('第二页');
  await back.click();
  await expect.poll(pageText(page)).toContain('第一页');

  const before = Number(
    /访问 (\d+) 次/.exec(String(await pageText(page)()))?.[1],
  );
  await panel.getByRole('button', { name: '刷新' }).click();
  await expect.poll(pageText(page)).toContain(`访问 ${before + 1} 次`);

  // A task the browser was never opened in starts empty; the first one comes back to its page.
  await page.getByRole('button', { name: /^新建任务/ }).click();
  await page.getByLabel('要做的事').fill('别的');
  await page.getByLabel('要做的事').press('Enter');
  await expect(page.getByText('收到：别的')).toBeVisible();
  const other = await openBrowser(page);
  await expect(other.getByLabel('地址')).toHaveValue('');
  await expect(other.locator('webview')).toHaveCount(0);

  await page.reload();
  await page
    .getByRole('navigation', { name: '任务' })
    .getByText('预览')
    .click();
  const again = page.getByRole('tabpanel', { name: '浏览器' });
  await expect(again.getByLabel('地址')).toHaveValue(`http://${host}/`);
  await expect.poll(pageText(page)).toContain('第一页');
});

test('the browser panel of a task on another device says it only opens pages of local tasks', async () => {
  const r = await launch({ network: true });
  rig = r;
  const { page } = r;
  const box = await r.network!.addDevice(r.socket, 'box');
  const workdir = path.join(box.home, 'proj');
  fs.mkdirSync(workdir);
  const real = fs.realpathSync(workdir);
  expect(
    (await riftdCall(box.socket, 'POST', '/v1/workdirs', { path: real }))
      .status,
  ).toBe(200);
  await page.getByRole('button', { name: '设置', exact: true }).click();
  await expect(page.getByRole('region', { name: 'box' })).toContainText(
    '空闲',
    { timeout: 20_000 },
  );
  await page.getByRole('button', { name: /^新建任务/ }).click();
  await page.getByLabel('执行设备').selectOption({ label: 'box' });
  await expect(
    page.getByRole('button', { name: '项目', exact: true }),
  ).toHaveAttribute('title', real);
  await page.getByLabel('要做的事').fill('在 box 上');
  await page.getByLabel('要做的事').press('Enter');
  await expect(page.getByText('收到：在 box 上')).toBeVisible();

  const panel = await openBrowser(page);
  await expect(panel.getByRole('status')).toContainText(
    '暂时只能打开本机任务的网页',
  );
  await expect(panel.getByLabel('地址')).toHaveCount(0);
  await expect(panel.locator('webview')).toHaveCount(0);
});
