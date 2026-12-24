import { expect, type Page, test } from '@playwright/test';
import fs from 'node:fs';
import http from 'node:http';
import type net from 'node:net';
import path from 'node:path';
import {
  groups,
  launch,
  openNewTask,
  openSettings,
  reloadToTasks,
  riftdCall,
  type Rig,
  pick,
} from './launch';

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
  const { page, workdir } = rig;
  await openNewTask(page);
  await expect(
    page.getByRole('button', { name: '项目', exact: true }),
  ).toHaveAttribute('title', workdir);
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
  await openNewTask(page);
  await page.getByLabel('要做的事').fill('别的');
  await page.getByLabel('要做的事').press('Enter');
  await expect(page.getByText('收到：别的')).toBeVisible();
  const other = await openBrowser(page);
  await expect(other.getByLabel('地址')).toHaveValue('');
  await expect(other.locator('webview')).toHaveCount(0);

  await reloadToTasks(page);
  await groups(page).getByText('预览').click();
  const again = page.getByRole('tabpanel', { name: '浏览器' });
  await expect(again.getByLabel('地址')).toHaveValue(`http://${host}/`);
  await expect.poll(pageText(page)).toContain('第一页');
});

test('a page served on another device opens in the panel under its own address', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  const box = await r.network!.addDevice('box');
  const workdir = path.join(box.home, 'proj');
  fs.mkdirSync(workdir);
  const real = fs.realpathSync(workdir);
  expect(
    (await riftdCall(box.socket, 'POST', '/v1/workdirs', { path: real }))
      .status,
  ).toBe(200);
  await openSettings(page, '设备');
  await expect(page.getByRole('region', { name: 'box' })).toContainText(
    '空闲',
    { timeout: 20_000 },
  );
  await openNewTask(page);
  await pick(page, '执行设备', 'box');
  await expect(
    page.getByRole('button', { name: '项目', exact: true }),
  ).toHaveAttribute('title', real);
  await page.getByLabel('要做的事').fill('在 box 上');
  await page.getByLabel('要做的事').press('Enter');
  await expect(page.getByText('收到：在 box 上')).toBeVisible();

  const panel = await openBrowser(page);
  const address = panel.getByLabel('地址');
  await address.fill('localhost:1');
  await address.press('Enter');
  await expect(panel.getByRole('alert')).toContainText('没有服务在运行');
  await expect(panel.locator('webview')).toHaveCount(0);

  const host = await startSite();
  await address.fill(host);
  await address.press('Enter');
  await expect.poll(pageText(page)).toContain('访问 1 次');
  await expect(panel.getByRole('alert')).toHaveCount(0);
  await expect(address).toHaveValue(`http://${host}/`);
  // Both devices are this machine, so the page's own port is taken here.
  const port = host.split(':')[1];
  await expect(panel.getByRole('status')).toContainText('来自 box');
  await expect(panel.getByRole('status')).toContainText(`${port} 端口被占用`);
  expect(await inPage(page, 'location.port')).not.toBe(port);
  await expect(panel.locator('webview')).toHaveAttribute(
    'partition',
    /^persist:rift-browser-./,
  );

  await inPage(page, "document.querySelector('a').click()");
  await expect.poll(pageText(page)).toContain('第二页');
  await expect(address).toHaveValue(`http://${host}/two`);

  await reloadToTasks(page);
  await page
    .getByRole('navigation', { name: '任务' })
    .getByText('在 box 上')
    .first()
    .click();
  await expect(address).toHaveValue(`http://${host}/two`);
  await expect.poll(pageText(page)).toContain('第二页');

  // Turned off on that device: what is open is cut and it says why.
  expect(
    (
      await riftdCall(box.socket, 'PUT', '/v1/device-settings', {
        remote_ports: false,
      })
    ).status,
  ).toBe(200);
  await panel.getByRole('button', { name: '刷新' }).click();
  await expect(panel.getByRole('alert')).toContainText(
    '不允许从其他设备打开本机网页',
  );
});
