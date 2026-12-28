import { expect, type Page, test } from '@playwright/test';
import {
  groups,
  launch,
  openNewTask,
  openSettings,
  reloadToTasks,
  type Rig,
} from './launch';

let rig: Rig | undefined;
test.afterEach(async () => {
  await rig?.close();
  rig = undefined;
});

async function newTask(r: Rig, prompt: string) {
  await openNewTask(r.page);
  await expect(
    r.page.getByRole('button', { name: '项目', exact: true }),
  ).toHaveAttribute('title', r.workdir);
  const input = r.page.getByLabel('要做的事');
  await input.fill(prompt);
  await input.press('Enter');
  await expect(r.page.getByLabel('消息', { exact: true })).toBeVisible();
}

const cssVar = (page: Page, name: string) =>
  page.evaluate(
    (n) =>
      getComputedStyle(document.documentElement).getPropertyValue(n).trim(),
    name,
  );

test('the look of the app changes at once, is kept, and goes back to the built-in one', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[steps]]');
  await expect(page.locator('.turn-end')).toHaveCount(1);
  const before = await cssVar(page, '--color-bg');

  await openSettings(page, '界面');
  const reset = page.getByRole('button', { name: '恢复默认' });
  await expect(reset).toBeDisabled();
  await page.getByRole('radio', { name: '浅绿' }).click();
  await page.getByRole('radio', { name: '墨绿' }).click();
  for (let i = 0; i < 2; i++)
    await page.getByRole('button', { name: '增大对话字号' }).click();
  await page.getByRole('radio', { name: '更宽', exact: true }).click();
  await expect(page.getByLabel('预览').locator('.say')).toHaveCSS(
    'font-size',
    '16px',
  );
  const after = await cssVar(page, '--color-bg');
  expect(['#eef4ee', '#101813']).toContain(after);

  const font = page.getByRole('button', { name: /^界面字体/ });
  await font.click();
  const list = page.getByRole('listbox', { name: '界面字体' });
  // The first read goes over every font there is, which takes a machine that has just started its time.
  await expect(list.getByText('正在读取字体…')).toHaveCount(0, {
    timeout: 30_000,
  });
  // The fonts installed on this computer, after the built-in choice.
  await expect(list.getByRole('option').nth(1)).toBeVisible();
  await page.getByLabel('搜索字体').fill('No Such Font');
  await page.getByLabel('搜索字体').press('Enter');
  await expect(font).toContainText('No Such Font');

  await reloadToTasks(page);
  await page.locator('.side .item').first().click();
  await expect(page.locator('.feed .say').first()).toHaveCSS(
    'font-size',
    '16px',
  );
  await expect(page.locator('.feed .col')).toHaveCSS('max-width', '1200px');
  expect(await cssVar(page, '--color-bg')).toBe(after);
  expect(await cssVar(page, '--font-sans')).toMatch(/^"No Such Font", /);

  await openSettings(page, '界面');
  await reset.click();
  await expect.poll(() => cssVar(page, '--color-bg')).toBe(before);
  expect(await cssVar(page, '--font-sans')).not.toContain('No Such Font');
  await expect(reset).toBeDisabled();
});

test('messages are sent the way settings say, and the box grows with its lines', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '你好');
  await expect(page.locator('.turn-end')).toHaveCount(1);
  const box = page.getByLabel('消息', { exact: true });
  const height = () => box.evaluate((e) => (e as HTMLElement).offsetHeight);
  const low = await height();
  await box.pressSequentially('一');
  await box.press('Shift+Enter');
  await box.pressSequentially('二');
  await box.press('Alt+Enter');
  await box.pressSequentially('三');
  await box.press('Shift+Enter');
  await box.pressSequentially('四');
  await expect(box).toHaveValue('一\n二\n三\n四');
  expect(await height()).toBeGreaterThan(low);
  await box.press('Enter');
  await expect(page.locator('.turn-end')).toHaveCount(2);
  await expect.poll(height).toBe(low);

  await openSettings(page, '通用');
  await page.getByRole('radio', { name: '⌘回车发送' }).click();
  await page.locator('.snav-back').click();
  await box.fill('五');
  await box.press('Enter');
  await box.pressSequentially('六');
  await expect(box).toHaveValue('五\n六');
  await expect(page.locator('.turn-end')).toHaveCount(2);
  await box.press('Meta+Enter');
  await expect(page.locator('.turn-end')).toHaveCount(3);
});

test('new tasks start with the default permission mode from settings', async () => {
  rig = await launch();
  const { page } = rig;
  const mode = page.getByRole('button', { name: '权限模式', exact: true });
  await openNewTask(page);
  await expect(mode).toHaveAttribute('title', /自动/);
  await openSettings(page, '通用');
  await page.getByRole('radio', { name: '完全放行' }).click();
  await page.locator('.snav-back').click();
  await expect(mode).toHaveAttribute('title', /完全放行/);
  await reloadToTasks(page);
  await openNewTask(page);
  await expect(mode).toHaveAttribute('title', /完全放行/);
});

test('the left sidebar is dragged wider, folds away and comes back', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '你好');
  const side = page.locator('.side');
  const width = async () => Math.round((await side.boundingBox())?.width ?? 0);
  const edge = page.getByRole('separator', { name: '调整左侧栏宽度' });
  const drag = async (...xs: number[]) => {
    const b = (await edge.boundingBox())!;
    await page.mouse.move(b.x + b.width / 2, 300);
    await page.mouse.down();
    for (const x of xs) await page.mouse.move(x, 300, { steps: 4 });
    await page.mouse.up();
  };
  expect(await width()).toBe(264);
  await drag(330);
  expect(await width()).toBe(330);
  await drag(1000);
  expect(await width()).toBe(420);
  // Folded on the way and pulled back out in the same drag.
  await drag(60, 300);
  expect(await width()).toBe(300);

  await drag(60);
  await expect(side).toBeHidden();
  await expect(edge).toHaveCount(0);
  await page.reload();
  await expect(page.getByRole('button', { name: '展开左侧栏' })).toBeVisible({
    timeout: 30_000,
  });
  await expect(side).toBeHidden();
  await page.getByRole('button', { name: '展开左侧栏' }).click();
  expect(await width()).toBe(300);
  await page.keyboard.press('Meta+b');
  await expect(side).toBeHidden();
  await page.keyboard.press('Meta+b');
  await expect(side).toBeVisible();
  await edge.dblclick();
  expect(await width()).toBe(264);
});

test('the right-hand panels fill the window, and move to one of their own and back', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[edits]]');
  await expect(page.locator('.turn-end')).toHaveCount(1);
  await page.keyboard.press('Meta+d');
  const panels = page.getByRole('complementary', { name: '右侧栏' });
  await panels.getByRole('button', { name: '全屏' }).click();
  const size = await page.evaluate(() => window.innerWidth);
  await expect.poll(async () => (await panels.boundingBox())?.width).toBe(size);
  await page.keyboard.press('Escape');
  await expect
    .poll(async () => (await panels.boundingBox())?.width)
    .toBeLessThan(size);

  const opened = page.context().waitForEvent('page');
  await panels.getByRole('button', { name: '在独立窗口打开' }).click();
  const own = await opened;
  await expect(own.getByRole('tabpanel', { name: '审查' })).toBeVisible();
  await expect(own.getByRole('navigation', { name: '任务' })).toHaveCount(0);
  await expect(panels).toHaveCount(0);

  // What the conversation opens goes to that window.
  await page.getByText('编辑 1 处，写入 1 个文件').click();
  const edit = page.locator('.sub details.tool').first();
  await edit.locator('summary').hover();
  await edit.getByRole('button', { name: '查看详情' }).click();
  await expect(
    own
      .getByRole('tabpanel', { name: '审查' })
      .locator('[aria-expanded="true"]'),
  ).toHaveCount(1);
  await expect(panels).toHaveCount(0);

  // Another task in the main window leaves it alone, and it follows its own task's events.
  await newTask(rig, '你好');
  await expect(own.getByRole('tabpanel', { name: '审查' })).toBeVisible();
  await groups(page).locator('.item', { hasText: '[[edits]]' }).click();
  await page.getByRole('button', { name: '放回右侧' }).click();
  await expect(panels.getByRole('tabpanel', { name: '审查' })).toBeVisible();
  await expect.poll(() => own.isClosed()).toBe(true);
});
