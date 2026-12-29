import { expect, type Page, test } from '@playwright/test';
import { launch, openSettings, taskGroup } from './launch';

let close: (() => Promise<void>) | undefined;
test.afterEach(async () => {
  await close?.();
  close = undefined;
});

const say = async (page: Page, text: string) => {
  const box = page.getByLabel('消息', { exact: true });
  await box.fill(text);
  await box.press('Enter');
};

test('a boss runs a command once the user agrees, and without asking when its tasks need not ask either', async () => {
  const rig = await launch();
  close = rig.close;
  const { page } = rig;
  await openSettings(page, '总管');
  await page.getByRole('button', { name: '让小北开始工作' }).click();
  await expect(page.locator('.head .title')).toHaveText('小北');

  await say(page, '[[bash touch asked.txt]]');
  const card = page.getByRole('region', { name: '权限确认' });
  await expect(card.getByText('想执行命令')).toBeVisible();
  await expect(card).toContainText('touch asked.txt');
  await card.locator('.btn.primary').click();
  await expect(card).toHaveCount(0);
  await expect(page.getByText('运行 touch asked.txt')).toBeVisible();

  await openSettings(page, '总管');
  await page
    .getByRole('radiogroup', { name: '派出去的权限' })
    .getByRole('radio', { name: '完全放行' })
    .click();
  await expect(page.getByText(/总管自己运行命令也按这个/)).toBeVisible();
  await page.getByRole('button', { name: '返回任务' }).click();
  await taskGroup(page, '总管')
    .locator('.boss-row .item')
    .filter({ hasText: '小北' })
    .click();
  await say(page, '[[bash touch free.txt]]');
  await page.getByText('运行 touch free.txt').click();
  await expect(
    page.getByText('ok: touch free.txt', { exact: true }),
  ).toBeVisible();
  await expect(card).toHaveCount(0);
});
