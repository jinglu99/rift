import { expect, type Page, test } from '@playwright/test';
import fs from 'node:fs';
import path from 'node:path';
import { launch, riftdCall, type Rig } from './launch';

let rig: Rig | undefined;
test.afterEach(async () => {
  await rig?.close();
  rig = undefined;
});

async function startTask(page: Page, prompt: string, project?: string) {
  await page.getByRole('button', { name: /^新建任务/ }).click();
  if (project) {
    await page.getByRole('button', { name: '项目', exact: true }).click();
    await page.getByRole('option', { name: project }).click();
  }
  await page.getByLabel('要做的事').fill(prompt);
  await page.getByLabel('要做的事').press('Enter');
  await expect(page.getByText(`收到：${prompt}`)).toBeVisible();
}

const tasks = (page: Page) => page.getByRole('navigation', { name: '任务' });
const dialog = (page: Page) => page.getByRole('dialog', { name: '搜索任务' });
const results = (page: Page) =>
  dialog(page).getByRole('listbox', { name: '搜索结果' }).getByRole('option');

test('⌘K finds a task by what was said in it, opens it and jumps to that message', async () => {
  rig = await launch();
  const { page } = rig;
  await startTask(page, '香蕉暗号');
  // Enough conversation after the match that it scrolls out of view.
  const filler = Array.from({ length: 12 }, (_, i) => `第 ${i} 行`).join('\n');
  for (let i = 0; i < 6; i++) {
    await page.getByLabel('消息').fill(`补充 ${i}\n${filler}`);
    await page.getByLabel('消息').press('Enter');
    await expect(page.getByText(`收到：补充 ${i}`)).toBeVisible();
  }
  const first = page.locator('.me', { hasText: '香蕉暗号' });
  await expect(first).not.toBeInViewport();
  await startTask(page, '别的事');

  await page.keyboard.press('Meta+k');
  await expect(dialog(page)).toBeVisible();
  await dialog(page).getByLabel('搜索内容').fill('没有这句话');
  await expect(dialog(page)).toContainText('没有找到相关任务');
  await dialog(page).getByLabel('搜索内容').fill('暗号');
  await expect(results(page)).toHaveCount(1);
  const hit = results(page).first();
  await expect(hit).toContainText('本机 · proj');
  await expect(hit.locator('mark').first()).toHaveText('暗号');
  await hit.click();

  await expect(dialog(page)).toHaveCount(0);
  await expect(page.locator('.head .title')).toHaveText('香蕉暗号');
  await expect(first).toBeInViewport();
  await expect(page.getByRole('button', { name: '回到最新' })).toBeVisible();

  // The sidebar button opens it too, and Esc closes it.
  await page.getByRole('button', { name: /^搜索任务/ }).click();
  await expect(dialog(page)).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(dialog(page)).toHaveCount(0);
});

test('search from a project menu covers only that project until the limit is removed', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  const site = path.join(path.dirname(r.workdir), 'site');
  fs.mkdirSync(site);
  expect(
    (
      await riftdCall(r.socket, 'POST', '/v1/workdirs', {
        path: fs.realpathSync(site),
      })
    ).status,
  ).toBe(200);
  await startTask(page, '共同的词 甲', 'proj');
  await startTask(page, '共同的词 乙', 'site');

  const dir = tasks(page).getByRole('region', { name: r.workdir });
  await dir.getByRole('button', { name: 'proj', exact: true }).hover();
  await dir.getByRole('button', { name: 'proj 的更多操作' }).click();
  await page.getByRole('menuitem', { name: '搜索任务' }).click();
  await expect(dialog(page)).toContainText('只搜 proj');
  await dialog(page).getByLabel('搜索内容').fill('共同的词');
  await expect(results(page)).toHaveCount(1);
  await expect(results(page).first()).toContainText('共同的词 甲');

  await dialog(page).getByRole('button', { name: '搜索全部任务' }).click();
  await expect(dialog(page)).not.toContainText('只搜 proj');
  await expect(results(page)).toHaveCount(2);
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('Enter');
  await expect(page.locator('.head .title')).toHaveText('共同的词 甲');
});
