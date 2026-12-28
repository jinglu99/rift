import { expect, test } from '@playwright/test';
import fs from 'node:fs';
import http from 'node:http';
import type net from 'node:net';
import path from 'node:path';
import { launch, openNewTask, type Rig } from './launch';

const onePixelBase64 =
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==';

let rig: Rig | undefined;
let site: http.Server | undefined;
test.afterEach(async () => {
  await rig?.close();
  rig = undefined;
  await new Promise((r) => (site ? site.close(r) : r(null)));
  site = undefined;
});

test('paths and local addresses in a reply open in the side panels', async () => {
  site = http.createServer((_req, res) => {
    res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
    res.end('<h1>预览页</h1>');
  });
  await new Promise<void>((r) => site!.listen(0, '127.0.0.1', r));
  const local = `http://localhost:${(site.address() as net.AddressInfo).port}/`;

  rig = await launch();
  const { page, workdir } = rig;
  fs.mkdirSync(path.join(workdir, 'src'));
  fs.mkdirSync(path.join(workdir, 'docs', 'guide'), { recursive: true });
  fs.writeFileSync(
    path.join(workdir, 'src', 'main.go'),
    Array.from({ length: 120 }, (_, i) => `// 第 ${i + 1} 行`).join('\n'),
  );
  fs.writeFileSync(path.join(workdir, 'docs', 'guide', 'a.md'), '# 说明');

  await openNewTask(page);
  await page
    .getByLabel('要做的事')
    .fill(
      `改了 src/main.go:90，见 docs/guide/ 和 \`nope/x.go\`，预览 ${local}，以及（${local}）。`,
    );
  await page.getByRole('button', { name: '开始' }).click();
  const reply = page.locator('.say').last();
  await expect(reply).toContainText('收到：');

  // A missing path stays plain text.
  await expect(reply.locator('a.path-link')).toHaveCount(2);
  await expect(reply.getByText('nope/x.go')).toBeVisible();

  // A bare address ends where the address ends: a Chinese sentence has no space after it.
  const addresses = reply.getByRole('link', { name: local, exact: true });
  await expect(addresses).toHaveCount(2);
  await expect(addresses.first()).toHaveAttribute('href', local);
  await expect(reply).toContainText(`，以及（`);

  // A file opens its preview at the line.
  await reply.getByRole('link', { name: 'src/main.go:90' }).click();
  const files = page.getByRole('tabpanel', { name: '文件浏览器' });
  await expect(files.getByText('src/main.go', { exact: true })).toBeVisible();
  await expect(files.getByLabel('第 90 行')).toBeInViewport();

  // A folder expands down to itself in the tree.
  await reply.getByRole('link', { name: 'docs/guide/' }).click();
  await expect(files.getByRole('button', { name: 'guide' })).toHaveClass(/ on/);
  await expect(files.getByRole('button', { name: 'a.md' })).toBeVisible();

  // A local address opens in the side browser.
  await addresses.first().click();
  const browser = page.getByRole('tabpanel', { name: '浏览器' });
  await expect(browser.getByLabel('地址')).toHaveValue(local);
});

test('links and images stay in place while the agent thinks, and a new file becomes a link', async () => {
  rig = await launch();
  const { page, workdir } = rig;
  fs.writeFileSync(path.join(workdir, 'a.md'), '# 说明');
  fs.writeFileSync(
    path.join(workdir, 'shot.png'),
    Buffer.from(onePixelBase64, 'base64'),
  );

  await openNewTask(page);
  await page
    .getByLabel('要做的事')
    .fill('见 `a.md` 和 `later.md`，截图 ![图](shot.png)');
  await page.getByRole('button', { name: '开始' }).click();
  const reply = page.locator('.say').first();
  const link = reply.getByRole('link', { name: 'a.md' });
  await expect(link).toBeVisible();
  await expect(reply.locator('img.md-img')).toBeVisible();
  await expect(reply.getByRole('link', { name: 'later.md' })).toHaveCount(0);

  // Every new event renders the reply again; its link and image must stay the same elements.
  const kept = await reply.evaluateHandle((el) => [
    el.querySelector('a.path-link'),
    el.querySelector('img.md-img'),
  ]);
  await page.getByLabel('消息', { exact: true }).fill('[[think]]');
  await page.getByLabel('消息', { exact: true }).press('Enter');
  await expect(page.getByText('思考过程')).toBeVisible();
  expect(await kept.evaluate((els) => els.map((e) => e?.isConnected))).toEqual([
    true,
    true,
  ]);

  fs.writeFileSync(path.join(workdir, 'later.md'), '# 后来写的');
  await page.getByLabel('消息', { exact: true }).fill('[[steps]]');
  await page.getByLabel('消息', { exact: true }).press('Enter');
  await expect(reply.getByRole('link', { name: 'later.md' })).toBeVisible();
});

test('images a reply only mentions show under the paragraph', async () => {
  rig = await launch();
  const { page, workdir } = rig;
  fs.writeFileSync(
    path.join(workdir, 'pelican.svg'),
    '<svg xmlns="http://www.w3.org/2000/svg" width="40" height="20"><rect width="40" height="20" fill="teal"/></svg>',
  );
  fs.mkdirSync(path.join(workdir, 'out'));
  fs.writeFileSync(
    path.join(workdir, 'out', 'shot.png'),
    Buffer.from(onePixelBase64, 'base64'),
  );

  await openNewTask(page);
  await page
    .getByLabel('要做的事')
    .fill(
      '画好了 [pelican.svg](pelican.svg)，截图在 `out/shot.png`，缺 gone.png',
    );
  await page.getByRole('button', { name: '开始' }).click();
  const reply = page.locator('.say').last();
  await expect(reply).toContainText('收到：');

  const svg = reply.locator('img.md-img[alt="pelican.svg"]');
  await expect(svg).toBeVisible();
  expect(await svg.evaluate((el: HTMLImageElement) => el.naturalWidth)).toBe(
    40,
  );
  const png = reply.locator('img.md-img[alt="out/shot.png"]');
  await expect(png).toBeVisible();
  await expect(reply.locator('img')).toHaveCount(2);
  await expect(reply.getByRole('link', { name: 'pelican.svg' })).toBeVisible();
});

test('an image the agent rewrites shows its new content without leaving the task', async () => {
  rig = await launch();
  const { page, workdir } = rig;
  const svg = (width: number) =>
    `<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="20"><rect width="${width}" height="20" fill="teal"/></svg>`;
  fs.writeFileSync(path.join(workdir, 'pelican.svg'), svg(40));

  await openNewTask(page);
  await page.getByLabel('要做的事').fill('画好了 ![鹈鹕](pelican.svg)');
  await page.getByRole('button', { name: '开始' }).click();
  const img = page.locator('.say img.md-img[alt="鹈鹕"]').first();
  const width = () => img.evaluate((el: HTMLImageElement) => el.naturalWidth);
  await expect(img).toBeVisible();
  await expect.poll(width).toBe(40);

  fs.writeFileSync(path.join(workdir, 'pelican.svg'), svg(80));
  await page.getByLabel('消息', { exact: true }).fill('[[steps]]');
  await page.getByLabel('消息', { exact: true }).press('Enter');
  await expect(page.getByText('运行了 2 条命令，读取 1 个文件')).toBeVisible();
  await expect.poll(width).toBe(80);
});
