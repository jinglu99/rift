import { expect, type Page, test } from '@playwright/test';
import fs from 'node:fs';
import { launch, openNewTask, openSettings, type Rig, pick } from './launch';

let rig: Rig | undefined;
test.afterEach(async () => {
  await rig?.close();
  rig = undefined;
});

const tasks = (page: Page) => page.getByRole('navigation', { name: '任务' });
const picker = (page: Page) =>
  page.getByRole('button', { name: '项目', exact: true });

// openChat opens 新建 and picks 对话 as the project.
async function openChat(page: Page) {
  await openNewTask(page);
  await picker(page).click();
  await page
    .getByRole('listbox', { name: '选择项目' })
    .getByRole('option', { name: '对话' })
    .click();
}

async function say(page: Page, prompt: string) {
  await page.getByLabel('要做的事').fill(prompt);
  await page.getByLabel('要做的事').press('Enter');
}

// The chat's folder, from the fake agent's reply to [[pwd]], read once the reply has streamed in full.
async function folderOf(page: Page): Promise<string> {
  const reply = page.getByText(/^cwd: /);
  await expect(reply).toHaveText(/\/chats\/\d{4}-\d{2}-\d{2}-[0-9a-f]{8}$/);
  return (await reply.textContent())!.replace(/^cwd: /, '').trim();
}

test('a chat picked in 新建 starts a chat in its own folder; archiving asks, deletes the folder and leaves it read-only', async () => {
  rig = await launch();
  const { page } = rig;
  await openChat(page);
  await expect(picker(page)).toHaveText('对话');
  await say(page, '[[pwd]]');
  const folder = await folderOf(page);
  expect(folder).toMatch(/\/Rift\/chats\/\d{4}-\d{2}-\d{2}-[0-9a-f]{8}$/);
  expect(fs.existsSync(folder)).toBe(true);

  const chats = tasks(page).getByRole('region', { name: '对话' });
  await expect(chats.locator('.item .t')).toHaveText('[[pwd]] · 本机');
  // The project groups below hold no chats.
  await expect(tasks(page).getByRole('region', { name: '本机' })).toHaveCount(
    0,
  );

  // The latest new task was a chat, so new task starts on 对话; the project is one pick away.
  await openNewTask(page);
  await expect(picker(page)).toHaveText('对话');
  await picker(page).click();
  await expect(
    page.getByRole('listbox', { name: '选择项目' }).getByRole('option'),
  ).toContainText(['对话', 'proj', '添加项目…', '管理项目…']);
  await expect(
    page.getByRole('listbox', { name: '选择项目' }).getByRole('option').first(),
  ).toHaveText('对话');
  await page.keyboard.press('Escape');

  await chats.getByText('[[pwd]]').click();
  await chats.getByText('[[pwd]]').click({ button: 'right' });
  const menu = page.getByRole('menu', { name: '任务操作' });
  await expect(menu.getByRole('menuitem')).toHaveText(['重命名', '归档']);
  await menu.getByRole('menuitem', { name: '归档' }).click();
  const dialog = page.getByRole('alertdialog');
  await expect(dialog).toContainText(
    `归档会删除这个对话的文件夹（${folder}），Agent 做出来的文件会一起删掉。归档后只能查看聊天记录，不能再发消息。`,
  );
  await dialog.getByRole('button', { name: '取消' }).click();
  expect(fs.existsSync(folder)).toBe(true);

  await chats.getByText('[[pwd]]').click({ button: 'right' });
  await menu.getByRole('menuitem', { name: '归档' }).click();
  await dialog.getByRole('button', { name: '归档并删除' }).click();
  await expect(chats).toHaveCount(0);
  await expect.poll(() => fs.existsSync(folder)).toBe(false);
  await expect(
    page.getByText('这个对话已归档，文件夹已删除，只能查看'),
  ).toBeVisible();
  await expect(page.getByLabel('消息')).toHaveCount(0);

  // Under 已归档 it sits in the chat group, and there is no way back.
  await page.getByRole('button', { name: /^已归档/ }).click();
  const archived = page
    .getByRole('navigation', { name: '已归档的任务' })
    .getByRole('region', { name: '对话' });
  await archived.getByText('[[pwd]]').click({ button: 'right' });
  await expect(menu.getByRole('menuitem')).toHaveText(['重命名']);
});

test('chats from every device gather in the top group, each with its device name', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  await r.network!.addDevice('box');
  await openSettings(page, '设备');
  await expect(page.getByRole('region', { name: 'box' })).toContainText(
    '空闲',
    { timeout: 20_000 },
  );
  await page.getByRole('button', { name: '返回任务' }).click();

  await openChat(page);
  await say(page, '本机上聊');
  await expect(page.getByText('收到：本机上聊')).toBeVisible();

  await openNewTask(page);
  await pick(page, '执行设备', 'box');
  await picker(page).click();
  await page
    .getByRole('listbox', { name: '选择项目' })
    .getByRole('option', { name: '对话' })
    .click();
  await expect(picker(page)).toHaveText('对话');
  await say(page, '[[pwd]]');
  expect(await folderOf(page)).toContain('/box/Rift/chats/');

  const chats = tasks(page).getByRole('region', { name: '对话' });
  await expect(chats.locator('.item .t')).toHaveText([
    '[[pwd]] · box',
    '本机上聊 · 本机',
  ]);
  await expect(tasks(page).getByRole('region', { name: 'box' })).toHaveCount(0);
});
