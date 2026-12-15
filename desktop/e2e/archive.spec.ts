import { expect, type Page, test } from '@playwright/test';
import { launch, type Rig } from './launch';

let rig: Rig | undefined;
test.afterEach(async () => {
  await rig?.close();
  rig = undefined;
});

async function newTask(rig: Rig, prompt: string, mode?: string) {
  const { page } = rig;
  await page.getByRole('button', { name: /^新建任务/ }).click();
  await expect(
    page.getByRole('button', { name: '项目', exact: true }),
  ).toHaveAttribute('title', rig.workdir);
  if (mode) await page.getByLabel('权限').selectOption({ label: mode });
  await page.getByLabel('要做的事').fill(prompt);
  await page.getByLabel('要做的事').press('Enter');
}

const tasks = (page: Page) => page.getByRole('navigation', { name: '任务' });
const archived = (page: Page) =>
  page.getByRole('navigation', { name: '已归档的任务' });
const archivedButton = (page: Page) =>
  page.getByRole('button', { name: /^已归档/ });

test('archives a finished task from its menu, finds it under 已归档 and brings it back', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '你好');
  await expect(page.getByText('收到：你好')).toBeVisible();
  await expect(archivedButton(page)).toHaveCount(0);

  await tasks(page).getByText('你好').click({ button: 'right' });
  const menu = page.getByRole('menu', { name: '任务操作' });
  await expect(menu.getByRole('menuitem')).toHaveText(['重命名', '归档']);
  await menu.getByRole('menuitem', { name: '归档' }).click();
  await expect(tasks(page).getByText('你好')).toHaveCount(0);
  await expect(tasks(page)).toContainText('还没有任务');
  // The open conversation stays where it is.
  await expect(page.getByText('收到：你好')).toBeVisible();
  await expect(archivedButton(page)).toContainText('1');

  // riftd keeps the flag, so a reload still hides it.
  await page.reload();
  await expect(tasks(page)).toContainText('还没有任务');

  await archivedButton(page).click();
  await expect(
    archived(page).getByText('已归档', { exact: true }),
  ).toBeVisible();
  await archived(page).getByText('你好').click({ button: 'right' });
  await expect(menu.getByRole('menuitem')).toHaveText(['重命名', '取消归档']);
  await menu.getByRole('menuitem', { name: '取消归档' }).click();
  await expect(archived(page)).toContainText('没有已归档的任务');
  await archived(page).getByRole('button', { name: '返回任务列表' }).click();
  await expect(tasks(page).getByText('你好')).toBeVisible();
  await expect(archivedButton(page)).toHaveCount(0);
});

test('a task waiting for approval cannot be archived and says why', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[bash make deploy]]', '每次询问');
  await expect(page.getByText('想执行命令')).toBeVisible();
  await tasks(page)
    .getByText('[[bash make deploy]]')
    .click({ button: 'right' });
  const item = page
    .getByRole('menu', { name: '任务操作' })
    .getByRole('menuitem', { name: /^归档/ });
  await expect(item).toBeDisabled();
  await expect(item).toContainText('在等你处理，不能归档');
});

test('archive all asks first with the count, then archives only finished tasks of the project', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '第一个');
  await expect(page.getByText('收到：第一个')).toBeVisible();
  await newTask(rig, '第二个');
  await expect(page.getByText('收到：第二个')).toBeVisible();
  await newTask(rig, '[[bash make deploy]]', '每次询问');
  await expect(page.getByText('想执行命令')).toBeVisible();

  const dir = tasks(page).getByRole('region', { name: rig.workdir });
  const openMenu = async () => {
    await dir.getByRole('button', { name: 'proj', exact: true }).hover();
    await dir.getByRole('button', { name: 'proj 的更多操作' }).click();
  };
  await openMenu();
  await page.getByRole('menuitem', { name: '归档所有任务' }).click();
  const dialog = page.getByRole('alertdialog');
  await expect(dialog).toContainText('归档「proj」里 2 个已结束的任务？');
  await expect(dialog).toContainText('运行中和等你处理的任务不会归档');
  await expect(
    dialog.getByRole('button', { name: '归档 2 个任务' }),
  ).toBeFocused();

  // Cancelling leaves everything in place.
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await expect(dir).toContainText('第一个');

  await openMenu();
  await page.getByRole('menuitem', { name: '归档所有任务' }).click();
  await dialog.getByRole('button', { name: '归档 2 个任务' }).click();
  await expect(dialog).toHaveCount(0);
  await expect(dir).not.toContainText('第一个');
  await expect(dir).not.toContainText('第二个');
  await expect(dir).toContainText('[[bash make deploy]]');
  await expect(archivedButton(page)).toContainText('2');

  await openMenu();
  const again = page.getByRole('menuitem', { name: /^归档所有任务/ });
  await expect(again).toBeDisabled();
  await expect(again).toContainText('没有已结束的任务');
  await page.keyboard.press('Escape');

  await archivedButton(page).click();
  await expect(archived(page)).toContainText('第一个');
  await expect(archived(page)).toContainText('第二个');
  await expect(archived(page)).not.toContainText('[[bash make deploy]]');
});
