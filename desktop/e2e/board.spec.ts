import { expect, test } from '@playwright/test';
import { launch, openSettings, taskGroup } from './launch';

let close: (() => Promise<void>) | undefined;
test.afterEach(async () => {
  await close?.();
  close = undefined;
});

test('something goes over the board: added, agreed to, done by a task, talked about, sent back and done', async () => {
  const rig = await launch();
  close = rig.close;
  const { page } = rig;
  await page.getByRole('button', { name: /^任务板/ }).click();
  const board = page.getByRole('main', { name: '任务板' });
  await expect(board.getByRole('heading', { name: '还没有事' })).toBeVisible();

  await board.getByRole('button', { name: '加一件事' }).click();
  const form = page.getByRole('alertdialog');
  await expect(form.getByLabel('什么事')).toBeFocused();
  await form.getByLabel('什么事').fill('登录改成手机号');
  await form.getByLabel('哪个项目').selectOption({ label: 'proj' });
  await form.getByLabel('开始前要我同意').check();
  await form.getByRole('button', { name: '加上' }).click();
  await expect(
    board.getByRole('heading', { name: '有 1 件事等你' }),
  ).toBeVisible();
  await expect(page.getByLabel('1 件等你')).toBeVisible();

  // Asking has nothing done.
  await board.getByRole('button', { name: '不做会怎样？' }).click();
  await expect(board.getByText('问题：不做会怎样？')).toBeVisible({
    timeout: 20_000,
  });

  await board.getByRole('button', { name: '同意', exact: true }).click();
  await board.getByRole('button', { name: '开始做', exact: true }).click();
  // It begins at once, and the user stays on the board.
  await expect(
    board.getByRole('heading', { name: '有 1 件事等你' }),
  ).toBeVisible({ timeout: 20_000 });
  await expect(taskGroup(page, 'proj').locator('.ic.done')).toHaveCount(1, {
    timeout: 20_000,
  });

  await page.getByRole('button', { name: /^任务板/ }).click();
  await board.getByRole('radio', { name: '卡片' }).click();
  const you = board.getByRole('region', { name: '等你' });
  await you.getByRole('button', { name: '还有问题', exact: true }).click();
  await page.getByLabel('哪里不对').fill('还要验证码');
  await page.getByRole('button', { name: '退回去改' }).click();
  await expect(
    you.getByRole('button', { name: '没问题', exact: true }),
  ).toBeVisible({
    timeout: 20_000,
  });
  await you.getByRole('button', { name: '没问题', exact: true }).click();
  await board.getByRole('button', { name: /^做完了/ }).click();
  await board.getByLabel('搜索做完的事').fill('手机号');
  await expect(
    board.getByRole('button', { name: /^登录改成手机号/ }),
  ).toContainText('还要验证码');
});

test('a category is told to begin by itself, and paused from the board', async () => {
  const rig = await launch();
  close = rig.close;
  const { page } = rig;
  await openSettings(page, '总管');
  const on = page.getByRole('switch', { name: /空闲时自己找活干$/ });
  await expect(on).not.toBeChecked();
  await on.click();
  await page.getByRole('button', { name: /^增大.*每天最多几件/ }).click();
  await page.getByRole('button', { name: '返回任务' }).click();
  await page.getByRole('button', { name: /^任务板/ }).click();
  const board = page.getByRole('main', { name: '任务板' });
  await expect(board).toContainText('今天做了 0 件，最多 6 件');
  await board.getByRole('button', { name: '暂停' }).click();
  await expect(board).not.toContainText('今天做了');
  await openSettings(page, '总管');
  await expect(on).not.toBeChecked();
});
