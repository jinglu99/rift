import { expect, type Page, test } from '@playwright/test';
import {
  launchWeb,
  loginWeb,
  openNewTask,
  openSettings,
  taskGroup,
  turnTo,
} from './launch';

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
const shown = (page: Page) =>
  page
    .getByRole('tablist', { name: '任务和总管' })
    .getByRole('tab', { selected: true });
const list = (page: Page) => page.getByRole('navigation', { name: '任务' });
const find = async (page: Page, words: string) => {
  await page.keyboard.press('Meta+k');
  const dialog = page.getByRole('dialog', { name: '搜索任务' });
  await dialog.getByLabel('搜索内容').fill(words);
  // The conversation of the boss has the same words in it.
  await dialog
    .getByRole('option')
    .filter({ has: page.locator('.sr-title', { hasText: words }) })
    .click();
  await expect(dialog).toHaveCount(0);
};

test('the list has a page for the tasks and one for the bosses, and turns to the one a task is on', async () => {
  const rig = await launchWeb();
  close = rig.close;
  const { page } = rig;
  await loginWeb(page);
  await openNewTask(page);
  await page.getByLabel('要做的事').fill('自己开的');
  await page.getByLabel('要做的事').press('Enter');
  await expect(page.getByText('收到：自己开的')).toBeVisible();
  // Without a boss there is nothing to turn.
  await expect(page.getByRole('tab', { name: /^总管/ })).toHaveCount(0);

  await openSettings(page, '总管');
  await page.getByRole('button', { name: '展开没有总管的项目' }).click();
  await page.getByRole('button', { name: 'proj归小北' }).click();
  await page.getByRole('button', { name: '让小北开始工作' }).click();
  await expect(shown(page)).toHaveText('总管');
  await expect(taskGroup(page, 'proj')).toHaveCount(0);
  await say(page, '[[rift start_task {"text":"修好登录","project":"proj"}]]');
  await expect(
    page.getByRole('button', { name: '「修好登录」这一轮做完了' }),
  ).toBeVisible({ timeout: 20_000 });

  // The other page says that something there waits for the user, this one shows it.
  await expect(
    page.getByRole('tab', { name: '总管', exact: true }),
  ).toHaveCount(1);
  await turnTo(page, '任务');
  await expect(page.getByRole('tab', { name: '总管，有等你的' })).toBeVisible();
  await expect(taskGroup(page, '总管')).toHaveCount(0);
  await expect(taskGroup(page, '最近')).toContainText('自己开的');

  // What is opened from elsewhere is found in the list, also when it was open all along.
  await find(page, '修好登录');
  await expect(shown(page)).toHaveText('总管');
  await expect(list(page).locator('.item.on')).toContainText('修好登录');
  await turnTo(page, '任务');
  await find(page, '修好登录');
  await expect(shown(page)).toHaveText('总管');
  await find(page, '自己开的');
  await expect(shown(page)).toHaveText('任务');

  // The board leads there as well.
  await page.getByRole('button', { name: /^任务板/ }).click();
  const board = page.getByRole('main', { name: '任务板' });
  const thing = board.getByRole('region', { name: '修好登录' });
  await expect(
    thing.getByRole('button', { name: /^在哪里做：box，proj，/ }),
  ).toBeVisible();
  await thing.getByRole('button', { name: '更多' }).click();
  await page.getByRole('menuitem', { name: '打开会话' }).click();
  await expect(page.locator('.head .title')).toHaveText('修好登录');
  await expect(shown(page)).toHaveText('总管');

  // The arrow keys turn it too, and it stays where it was left.
  await page.getByRole('tab', { selected: true }).focus();
  await page.keyboard.press('ArrowLeft');
  await expect(shown(page)).toHaveText('任务');
  await expect(shown(page)).toBeFocused();
  await page.keyboard.press('ArrowRight');
  await page.reload();
  await expect(shown(page)).toHaveText('总管', { timeout: 30_000 });
});

test('a card says where a task works, and leads to its files from any page', async () => {
  const rig = await launchWeb();
  close = rig.close;
  const { page, workdir } = rig;
  await loginWeb(page);
  await page.evaluate(() => {
    const w = window as unknown as { got: string[] };
    w.got = [];
    navigator.clipboard.writeText = async (t) => void w.got.push(t);
  });
  const got = () =>
    page.evaluate(() => (window as unknown as { got: string[] }).got);
  await openNewTask(page);
  await page.getByLabel('要做的事').fill('看看在哪');
  await page.getByLabel('要做的事').press('Enter');
  await expect(page.getByText('收到：看看在哪')).toBeVisible();

  const open = page.getByRole('button', { name: /^在哪里做：/ });
  await expect(open).toHaveText(/box.*proj.*项目主文件夹/);
  await open.click();
  const card = page.getByRole('dialog', { name: '在哪里做' });
  await expect(card).toContainText('直接改的就是 proj 本身');
  await expect(card).toContainText(workdir);
  await card.getByRole('button', { name: '复制', exact: true }).click();
  await expect(card.getByRole('button', { name: '已复制' })).toBeVisible();
  expect(await got()).toEqual([workdir]);
  await page.keyboard.press('Escape');
  await expect(card).toHaveCount(0);

  // From the list, with something else on screen.
  await openNewTask(page);
  await taskGroup(page, 'proj')
    .getByText('看看在哪')
    .click({ button: 'right' });
  await page.getByRole('menuitem', { name: '复制文件夹路径' }).click();
  expect(await got()).toHaveLength(2);
  await taskGroup(page, 'proj')
    .getByText('看看在哪')
    .click({ button: 'right' });
  await page.getByRole('menuitem', { name: '在哪里做' }).click();
  await expect(card).toContainText(workdir);
  await card.getByRole('button', { name: '在右侧看文件' }).click();
  await expect(page.locator('.head .title')).toHaveText('看看在哪');
  await expect(
    page.getByRole('tabpanel', { name: '文件浏览器' }),
  ).toBeVisible();
});
