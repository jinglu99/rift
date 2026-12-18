import { expect, test } from '@playwright/test';
import fs from 'node:fs';
import path from 'node:path';
import { launch, openNewTask, type Rig } from './launch';

let rig: Rig | undefined;
test.afterEach(async () => {
  await rig?.close();
  rig = undefined;
});

const onePixel =
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==';

function fill(workdir: string) {
  const put = (rel: string, data: string | Buffer) => {
    fs.mkdirSync(path.dirname(path.join(workdir, rel)), { recursive: true });
    fs.writeFileSync(path.join(workdir, rel), data);
  };
  put('src/main.go', 'package main\n\nfunc main() {\n\tprintln("hi")\n}\n');
  put('docs/guide.md', '# 使用指南\n\n- 第一步\n- **第二步**\n');
  put('assets/logo.png', Buffer.from(onePixel, 'base64'));
  put('data.bin', Buffer.from([1, 2, 0, 3]));
  put('big.log', 'x'.repeat(1024 * 1024 + 1));
  put('.git/config', '[core]\n');
  for (let i = 0; i < 600; i++)
    put(`node_modules/p${String(i).padStart(3, '0')}/index.js`, 'x');
}

test('the file browser expands folders and previews code, images and Markdown', async () => {
  rig = await launch();
  const { page } = rig;
  fill(rig.workdir);
  await openNewTask(page);
  await expect(
    page.getByRole('button', { name: '项目', exact: true }),
  ).toHaveAttribute('title', rig.workdir);
  await page.getByLabel('要做的事').fill('看看项目');
  await page.getByLabel('要做的事').press('Enter');
  await expect(page.locator('.head .title:visible')).toHaveText('看看项目');

  await page.getByRole('button', { name: '右侧栏' }).click();
  await page
    .getByRole('region', { name: '添加面板' })
    .getByRole('button', { name: /^文件浏览器/ })
    .click();
  const panel = page.getByRole('tabpanel', { name: '文件浏览器' });
  const tree = panel.getByLabel('项目文件');
  await expect(tree.getByRole('button', { name: 'src' })).toBeVisible();
  await expect(tree.getByRole('button', { name: '.git' })).toHaveCount(0);

  // A huge folder opens at once with only its first entries.
  await tree.getByRole('button', { name: 'node_modules' }).click();
  await expect(tree.getByText('文件太多，只显示前 500 项')).toBeVisible();
  await tree.getByRole('button', { name: 'node_modules' }).click();
  await expect(tree.getByRole('button', { name: 'p000' })).toHaveCount(0);

  const src = tree.getByRole('button', { name: 'src' });
  await expect(src).toHaveAttribute('aria-expanded', 'false');
  await src.click();
  await expect(src).toHaveAttribute('aria-expanded', 'true');
  await tree.getByRole('button', { name: /^main\.go/ }).click();
  const code = panel.getByLabel('代码');
  await expect(code.locator('.fsrc')).toContainText('println("hi")');
  await expect(code.locator('.fln')).toHaveText('1\n2\n3\n4\n5');
  await expect(panel.locator('.adhead')).toContainText('src/main.go');

  // Back to the tree, src is still open.
  await panel.getByRole('button', { name: '返回列表' }).click();
  await expect(tree.getByRole('button', { name: /^main\.go/ })).toBeVisible();

  await tree.getByRole('button', { name: 'docs' }).click();
  await tree.getByRole('button', { name: /^guide\.md/ }).click();
  const md = panel.getByLabel('Markdown 预览');
  await expect(md.getByRole('heading', { name: '使用指南' })).toBeVisible();
  await expect(md.locator('strong')).toHaveText('第二步');
  await panel.getByRole('button', { name: '返回列表' }).click();

  await tree.getByRole('button', { name: 'assets' }).click();
  await tree.getByRole('button', { name: /^logo\.png/ }).click();
  const img = panel.getByRole('img', { name: 'assets/logo.png' });
  await expect(img).toBeVisible();
  expect(await img.evaluate((el: HTMLImageElement) => el.naturalWidth)).toBe(1);
  await panel.getByRole('button', { name: '返回列表' }).click();

  await tree.getByRole('button', { name: /^data\.bin/ }).click();
  await expect(panel.getByLabel('文件预览')).toContainText(
    '这是二进制文件（4 字节），不能预览',
  );
  await panel.getByRole('button', { name: '返回列表' }).click();
  await tree.getByRole('button', { name: /^big\.log/ }).click();
  await expect(panel.getByLabel('文件预览')).toContainText(
    '文件太大（1.0 MB），不预览',
  );
});
