import { expect, type Page, test } from '@playwright/test';
import {
  launch,
  launchWeb,
  loginWeb,
  openNewTask,
  openSettings,
  type Rig,
  type WebRig,
} from './launch';

let rig: Rig | WebRig | undefined;
test.afterEach(async () => {
  await rig?.close();
  rig = undefined;
});

const back = (page: Page) =>
  page.getByRole('button', { name: '后退', exact: true });
const forward = (page: Page) =>
  page.getByRole('button', { name: '前进', exact: true });
const message = (page: Page) => page.getByLabel('消息', { exact: true });
const what = (page: Page) => page.getByLabel('要做的事');
const title = (page: Page) => page.locator('.main > .head .title');
const shot = (page: Page, name: string) =>
  page.screenshot({ path: test.info().outputPath(`${name}.png`) });

async function talk(page: Page, workdir: string, prompt: string) {
  await openNewTask(page);
  await expect(
    page.getByRole('button', { name: '项目', exact: true }),
  ).toHaveAttribute('title', workdir, { timeout: 20_000 });
  await what(page).fill(prompt);
  await what(page).press('Enter');
  await expect(page.locator('.turn-end')).toHaveCount(1, { timeout: 15_000 });
  await expect(title(page)).toHaveText(prompt);
}

test('back and forward lead through conversations, the board and settings, beside the window buttons', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  await expect(back(page)).toBeDisabled();
  await expect(forward(page)).toBeDisabled();
  await talk(page, r.workdir, '第一段');
  await talk(page, r.workdir, '第二段');
  await page.getByRole('button', { name: /^任务板/ }).click();
  await expect(page.getByRole('main', { name: '任务板' })).toBeVisible();
  await openSettings(page, '界面');
  await shot(page, 'settings');

  await back(page).click();
  await expect(page.locator('.snav-i.on')).toHaveText(/通用/);
  await back(page).click();
  await expect(page.getByRole('main', { name: '任务板' })).toBeVisible();
  await back(page).click();
  await expect(title(page)).toHaveText('第二段');
  await shot(page, 'open');
  await back(page).click();
  await expect(what(page)).toBeVisible();
  await back(page).click();
  await expect(title(page)).toHaveText('第一段');

  await forward(page).click();
  await forward(page).click();
  await expect(title(page)).toHaveText('第二段');
  // Going somewhere else drops what was ahead.
  await page.locator('.side .item', { hasText: '第一段' }).first().click();
  await expect(title(page)).toHaveText('第一段');
  await expect(forward(page)).toBeDisabled();

  // They stay where they are with the sidebar folded.
  const at = await back(page).boundingBox();
  const toggle = await page
    .getByRole('button', { name: '收起左侧栏' })
    .boundingBox();
  await page.getByRole('button', { name: '收起左侧栏' }).click();
  const unfold = page.getByRole('button', { name: '展开左侧栏' });
  await expect(unfold).toBeVisible();
  expect(await back(page).boundingBox()).toEqual(at);
  expect(await unfold.boundingBox()).toEqual(toggle);
  await shot(page, 'folded');
  await back(page).click();
  await expect(title(page)).toHaveText('第二段');
  await page.getByRole('button', { name: /^任务板/ }).waitFor({
    state: 'hidden',
  });
  await unfold.click();

  // A deleted conversation is passed over.
  await page.locator('.side .item', { hasText: '第一段' }).first().click();
  await page.getByRole('button', { name: '更多操作' }).last().click();
  await page.getByRole('menuitem', { name: /删除/ }).click();
  await page
    .getByRole('alertdialog')
    .getByRole('button', { name: /删除/ })
    .click();
  await expect(what(page)).toBeVisible();
  await back(page).click();
  await expect(title(page)).toHaveText('第二段');
});

test('what is written stays in each conversation and on the new-task page, wherever the user goes', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  await talk(page, r.workdir, '第一段');
  await talk(page, r.workdir, '第二段');
  const open = (name: string) =>
    page.locator('.side .item', { hasText: name }).first().click();

  await message(page).fill('第二段没写完');
  await message(page).evaluate((el) => {
    const data = new DataTransfer();
    data.items.add(new File(['内容'], '说明.txt', { type: 'text/plain' }));
    el.dispatchEvent(
      new ClipboardEvent('paste', { clipboardData: data, bubbles: true }),
    );
  });
  const files = page.getByRole('list', { name: '待发送附件' });
  await expect(files).toContainText('说明.txt');
  await open('第一段');
  await expect(message(page)).toHaveValue('');
  await expect(files).toHaveCount(0);
  await message(page).fill('第一段没写完');
  await back(page).click();
  await expect(message(page)).toHaveValue('第二段没写完');
  await expect(files).toContainText('说明.txt');

  await page.getByRole('button', { name: /^任务板/ }).click();
  await back(page).click();
  await expect(message(page)).toHaveValue('第二段没写完');
  await openSettings(page, '界面');
  await page.getByRole('button', { name: '关闭设置' }).click();
  await expect(message(page)).toHaveValue('第二段没写完');
  await expect(message(page)).toBeFocused();

  await openNewTask(page);
  await what(page).fill('新任务没写完');
  await open('第一段');
  await expect(message(page)).toHaveValue('第一段没写完');
  await openNewTask(page);
  await expect(what(page)).toHaveValue('新任务没写完');

  // Sent, it is gone for good, and at no moment is the page there beside the conversation.
  await page.evaluate(() => {
    const count = () =>
      document.querySelectorAll('.main > .head .title').length;
    new MutationObserver(() => {
      const { most = '0' } = document.body.dataset;
      document.body.dataset.most = `${Math.max(Number(most), count())}`;
    }).observe(document.body, { childList: true, subtree: true });
  });
  await what(page).press('Enter');
  await expect(
    page.locator('.main > .head .title', { hasText: '新任务没写完' }),
  ).toBeVisible();
  await expect(page.locator('body')).toHaveAttribute('data-most', '1');
  await openNewTask(page);
  await expect(what(page)).toHaveValue('');
  await open('第二段');
  await message(page).press('Enter');
  await expect(message(page)).toHaveValue('');
  await expect(files).toHaveCount(0);
  await open('第一段');
  await open('第二段');
  await expect(message(page)).toHaveValue('');
});

// pressed is whether the page took ⌘ and the key for itself, rather than leave it to the browser.
const pressed = (page: Page, key: string, isComposing = false) =>
  page.evaluate(
    ({ key, isComposing }) =>
      !(document.activeElement ?? document.body).dispatchEvent(
        new KeyboardEvent('keydown', {
          key,
          isComposing,
          metaKey: true,
          bubbles: true,
          cancelable: true,
        }),
      ),
    { key, isComposing },
  );

test('⌘[ and ⌘] do what the buttons do, also while something is being written', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  await expect(back(page)).toHaveAttribute('title', '后退（⌘[）');
  await expect(forward(page)).toHaveAttribute('title', '前进（⌘]）');
  await talk(page, r.workdir, '第一段');
  await page.getByRole('button', { name: /^任务板/ }).click();
  await page.locator('.side .item', { hasText: '第一段' }).first().click();
  await message(page).fill('没写完');

  // Not while a word is being picked, and not from under a menu.
  expect(await pressed(page, '[', true)).toBe(true);
  await page.getByRole('button', { name: '更多操作' }).last().click();
  await expect(page.getByRole('menu')).toBeVisible();
  await page.keyboard.press('Meta+[');
  await expect(page.getByRole('menu')).toBeVisible();
  await expect(title(page)).toHaveText('第一段');
  await page.keyboard.press('Escape');

  const board = page.getByRole('main', { name: '任务板' });
  await message(page).press('Meta+[');
  await expect(board).toBeVisible();
  await page.keyboard.press('Meta+[');
  await expect(title(page)).toHaveText('第一段');
  await expect(message(page)).toHaveValue('没写完');
  await message(page).press('Meta+[');
  await expect(what(page)).toBeVisible();
  await expect(back(page)).toBeDisabled();
  await what(page).press('Meta+[');
  await expect(what(page)).toBeVisible();
  await expect(what(page)).toHaveValue('');

  await page.keyboard.press('Meta+]');
  await expect(message(page)).toHaveValue('没写完');
  await page.keyboard.press('Meta+]');
  await expect(board).toBeVisible();
  await page.keyboard.press('Meta+]');
  await expect(message(page)).toHaveValue('没写完');
  await expect(forward(page)).toBeDisabled();
  await page.keyboard.press('Meta+]');
  await expect(message(page)).toHaveValue('没写完');
});

test('on the web ⌘[ and ⌘] go through the pages of Rift and never leave it', async () => {
  const r = await launchWeb();
  rig = r;
  const { page } = r;
  // Before the login there is nothing to go through, and the browser does as always.
  expect(await pressed(page, '[')).toBe(false);
  await loginWeb(page);
  await expect(back(page)).toBeDisabled();
  expect(await pressed(page, '[')).toBe(true);
  expect(await pressed(page, ']')).toBe(true);
  await expect(what(page)).toBeVisible();

  const url = page.url();
  await openSettings(page, '界面');
  await page.keyboard.press('Meta+[');
  await expect(page.locator('.snav-i.on')).toHaveText(/通用/);
  await page.keyboard.press('Meta+[');
  await expect(what(page)).toBeVisible();
  await page.keyboard.press('Meta+]');
  await expect(page.locator('.snav-i.on')).toHaveText(/通用/);
  expect(page.url()).toBe(url);
});

test('an answer half written on a question card is still there', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  await openNewTask(page);
  await expect(
    page.getByRole('button', { name: '项目', exact: true }),
  ).toHaveAttribute('title', r.workdir, { timeout: 20_000 });
  await what(page).fill('[[ask]]');
  await what(page).press('Enter');
  const card = page.getByRole('region', { name: '提问' });
  await card.getByText('自己写一句').first().click();
  await card.getByPlaceholder('写下你的回答').fill('两个都行');
  await openSettings(page, '界面');
  await page.getByRole('button', { name: '关闭设置' }).click();
  await expect(card.getByPlaceholder('写下你的回答')).toHaveValue('两个都行');
});

test('the board comes back at the thing it was left at, and what it sets up joins what is written', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  const board = page.getByRole('main', { name: '任务板' });
  await openNewTask(page);
  await what(page).fill('我自己写的');
  await page.getByRole('button', { name: /^任务板/ }).click();
  for (const name of ['甲事', '乙事']) {
    await board.getByRole('button', { name: '加一件事' }).click();
    const form = page.getByRole('alertdialog');
    await form.getByLabel('什么事').fill(name);
    await form.getByLabel('哪个项目').selectOption({ label: 'proj' });
    await form.getByRole('button', { name: '加上' }).click();
    await expect(form).toHaveCount(0);
  }
  const thing = (name: string) =>
    board.locator('.bd-detail h1', { hasText: name });
  await board.locator('.bd-row:not(.on)').click();
  const at = await board.locator('.bd-detail h1').innerText();
  await board.getByLabel('接着聊这件事').fill('还没问出去');
  await openSettings(page, '界面');
  await back(page).click();
  await back(page).click();
  await expect(thing(at)).toBeVisible();
  await expect(board.getByLabel('接着聊这件事')).toHaveValue('还没问出去');

  await board
    .locator('.bd-detail')
    .getByRole('button', { name: /更多|其他/ })
    .click();
  await page.getByRole('menuitem', { name: '自己选设备和模型再开始' }).click();
  await expect(what(page)).toHaveValue(`${at}\n\n我自己写的`);
});

test('a conversation comes back where it was left', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  await talk(page, r.workdir, '[[thinklong]]');
  for (let i = 2; i < 5; i++) {
    await message(page).fill(Array(30).fill(`第 ${i} 条`).join('\n'));
    await message(page).press('Enter');
    await expect(page.locator('.turn-end')).toHaveCount(i);
  }
  const feed = page.locator('.feed');
  const top = () => feed.evaluate((el) => Math.round(el.scrollTop));
  await feed.hover();
  await page.mouse.wheel(0, -500);
  await expect(page.getByRole('button', { name: '回到最新' })).toBeVisible();
  await page.waitForTimeout(300);
  const left = await top();
  expect(left).toBeGreaterThan(100);

  await openNewTask(page);
  await back(page).click();
  await expect.poll(top).toBe(left);
  await page.keyboard.press('Meta+,');
  await expect(page.locator('.snav')).toBeVisible();
  await page.keyboard.press('Escape');
  await expect.poll(top).toBe(left);
  await page.getByRole('button', { name: /^任务板/ }).click();
  await back(page).click();
  await expect.poll(top).toBe(left);

  await page.getByRole('button', { name: '回到最新' }).click();
  await expect(page.getByRole('button', { name: '回到最新' })).toHaveCount(0);
  await openNewTask(page);
  await back(page).click();
  await expect(page.locator('.turn-end').last()).toBeInViewport();
  await expect(page.getByRole('button', { name: '回到最新' })).toHaveCount(0);
});

for (const web of [false, true])
  test(`in the narrowest window settings keep a row for the buttons${web ? ' on the web' : ''}`, async () => {
    if (web) {
      const r = await launchWeb();
      rig = r;
      await loginWeb(r.page);
    } else rig = await launch();
    const { page } = rig;
    await page.setViewportSize({ width: 720, height: 560 });
    await openSettings(page, '界面');
    const row = page.locator('.set-top');
    const box = (await row.boundingBox())!;
    expect(box).toEqual({ x: 0, y: 0, width: 720, height: 44 });
    const side = (await page.locator('.snav').boundingBox())!;
    expect([side.y, side.width]).toEqual([44, 56]);
    for (const b of [back(page), forward(page)]) {
      const at = (await b.boundingBox())!;
      expect(at.y + at.height).toBeLessThanOrEqual(44);
      expect(at.x).toBeGreaterThanOrEqual(web ? 10 : 80);
    }
    await shot(page, 'narrow');
    await back(page).click();
    await expect(page.locator('.snav-i.on')).toHaveAttribute(
      'aria-label',
      '通用',
    );
    await page.getByRole('button', { name: '关闭设置' }).click();
    await expect(row).toHaveCount(0);
    await expect(what(page)).toBeVisible();
    await page.setViewportSize({ width: 1000, height: 700 });
    await openSettings(page, '界面');
    await expect(row).toHaveCount(0);
    await expect(back(page)).toBeVisible();
  });
