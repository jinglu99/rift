import { expect, type Page, test } from '@playwright/test';
import {
  launch,
  openNewTask,
  openProjectMenu,
  pick,
  reloadToTasks,
  type Rig,
  groups,
  taskGroup,
} from './launch';

let rig: Rig | undefined;
test.afterEach(async () => {
  await rig?.close();
  rig = undefined;
});

async function newTask(rig: Rig, prompt: string, mode?: string) {
  const { page } = rig;
  await openNewTask(page);
  await expect(
    page.getByRole('button', { name: '项目', exact: true }),
  ).toHaveAttribute('title', rig.workdir);
  if (mode) await pick(page, '权限模式', mode);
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

  await groups(page).getByText('你好').click({ button: 'right' });
  const menu = page.getByRole('menu', { name: '任务操作' });
  await expect(menu.getByRole('menuitem')).toHaveText([
    '置顶',
    '重命名',
    '归档',
    '在哪里做',
    '复制文件夹路径',
    '删除',
  ]);
  await menu.getByRole('menuitem', { name: '归档' }).click();
  await expect(tasks(page).getByText('你好')).toHaveCount(0);
  await expect(tasks(page)).toContainText('还没有任务');
  // The open conversation stays where it is.
  await expect(page.getByText('收到：你好')).toBeVisible();
  await expect(archivedButton(page)).toContainText('1');

  // riftd keeps the flag, so a reload still hides it.
  await reloadToTasks(page);
  await expect(tasks(page)).toContainText('还没有任务');

  await archivedButton(page).click();
  await expect(page.locator('.lhead')).toContainText('已归档');
  await archived(page).getByText('你好').click({ button: 'right' });
  await expect(menu.getByRole('menuitem')).toHaveText([
    '重命名',
    '取消归档',
    '在哪里做',
    '复制文件夹路径',
    '删除',
  ]);
  await menu.getByRole('menuitem', { name: '取消归档' }).click();
  await expect(archived(page)).toContainText('没有已归档的任务');
  await page.getByRole('button', { name: '返回任务列表' }).click();
  await expect(groups(page).getByText('你好')).toBeVisible();
  await expect(archivedButton(page)).toHaveCount(0);
});

test('a task waiting for approval cannot be archived and says why', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[bash make deploy]]', '每次询问');
  await expect(page.getByRole('region', { name: '权限确认' })).toBeVisible();
  await taskGroup(page, '等你处理')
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
  await expect(page.getByRole('region', { name: '权限确认' })).toBeVisible();

  const dir = taskGroup(page, 'proj');
  const openMenu = () => openProjectMenu(page, 'proj');
  await openMenu();
  await page.getByRole('menuitem', { name: '归档所有任务' }).click();
  const dialog = page.getByRole('alertdialog');
  await expect(dialog).toContainText('归档「proj」里 2 个没在运行的任务？');
  await expect(dialog).toContainText('不会归档的：1 个等待处理。');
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
  await expect(taskGroup(page, '等你处理')).toContainText(
    '[[bash make deploy]]',
  );
  await expect(archivedButton(page)).toContainText('2');

  await openMenu();
  const again = page.getByRole('menuitem', { name: /^归档所有任务/ });
  await expect(again).toBeDisabled();
  await expect(again).toContainText('没有能归档的任务');
  await page.keyboard.press('Escape');

  await archivedButton(page).click();
  await expect(archived(page)).toContainText('第一个');
  await expect(archived(page)).toContainText('第二个');
  await expect(archived(page)).not.toContainText('[[bash make deploy]]');
});
