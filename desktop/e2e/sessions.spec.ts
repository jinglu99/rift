import { expect, type Page, test } from '@playwright/test';
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import type { Task } from '../../shared/types';
import {
  arrange,
  expectPicked,
  groups,
  launch,
  launchWeb,
  loginWeb,
  openNewTask,
  openProjectMenu,
  openSettings,
  pick,
  reloadToTasks,
  type Rig,
  riftdCall,
  taskGroup,
} from './launch';

let rig: Rig | undefined;
test.afterEach(async () => {
  await rig?.close();
  rig = undefined;
});

const tasks = (page: Page) => page.getByRole('navigation', { name: '任务' });
const devices = (page: Page) =>
  page.getByRole('group', { name: '只看一台设备' });
const taskMenu = (page: Page) => page.getByRole('menu', { name: '任务操作' });

async function start(page: Page, prompt: string, project?: string) {
  await openNewTask(page);
  if (project) {
    await page.getByRole('button', { name: '项目', exact: true }).click();
    await page
      .getByRole('listbox', { name: '选择项目' })
      .getByRole('option', { name: project })
      .click();
  }
  await page.getByLabel('要做的事').fill(prompt);
  await page.getByLabel('要做的事').press('Enter');
}

// launchTwo starts the app next to a second device, both with a project called proj.
async function launchTwo() {
  const r = await launch();
  rig = r;
  const { page } = r;
  const box = await r.network!.addDevice('box');
  const dir = path.join(box.home, 'proj');
  fs.mkdirSync(dir);
  const real = fs.realpathSync(dir);
  expect(
    (await riftdCall(box.socket, 'POST', '/v1/workdirs', { path: real }))
      .status,
  ).toBe(200);
  await openSettings(page, '设备');
  await expect(page.getByRole('region', { name: 'box' })).toContainText(
    '空闲',
    { timeout: 20_000 },
  );
  await start(page, '这里的');
  await expect(page.getByText('收到：这里的')).toBeVisible();
  await openNewTask(page);
  await pick(page, '执行设备', 'box');
  await expect(
    page.getByRole('button', { name: '项目', exact: true }),
  ).toHaveAttribute('title', real);
  await page.getByLabel('要做的事').fill('那边的');
  await page.getByLabel('要做的事').press('Enter');
  await expect(page.getByText('收到：那边的')).toBeVisible();
  return { ...r, box };
}

test('groups and sorts the tasks as picked, and still does after a restart', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  const site = path.join(path.dirname(r.workdir), 'site');
  fs.mkdirSync(site);
  await riftdCall(r.socket, 'POST', '/v1/workdirs', {
    path: fs.realpathSync(site),
  });
  await start(page, 'b 先建的', 'proj');
  await expect(page.getByText('收到：b 先建的')).toBeVisible();
  await start(page, 'a 后建的', 'site');
  await expect(page.getByText('收到：a 后建的')).toBeVisible();
  await start(page, 'c 对话', '对话');
  await expect(page.getByText('收到：c 对话')).toBeVisible();

  const heads = groups(page).locator('.sec .name');
  await expect(heads).toHaveText(['对话', 'site', 'proj']);

  await arrange(page, '按设备');
  await expect(heads).toHaveText(['本机']);
  const titles = taskGroup(page, '本机').locator('.item .t');
  await expect(titles).toHaveText(['c 对话', 'a 后建的', 'b 先建的']);
  await arrange(page, '名称');
  await expect(titles).toHaveText(['a 后建的', 'b 先建的', 'c 对话']);

  await reloadToTasks(page);
  await expect(
    page.getByRole('button', { name: '分组和排序：按设备 · 名称' }),
  ).toBeVisible();
  await expect(titles).toHaveText(['a 后建的', 'b 先建的', 'c 对话']);
  await arrange(page, '不分组');
  await expect(heads).toHaveCount(0);
  await expect(groups(page).locator('.item .t')).toHaveText([
    'a 后建的',
    'b 先建的',
    'c 对话',
  ]);
});

test('a pinned task is among the recent ones, in the order of time, and marked until it is unpinned on its own page', async () => {
  rig = await launch();
  const { page } = rig;
  await start(page, '先做的');
  await expect(page.getByText('收到：先做的')).toBeVisible();
  await start(page, '后做的');
  await expect(page.getByText('收到：后做的')).toBeVisible();

  await groups(page).getByText('先做的').click({ button: 'right' });
  await taskMenu(page).getByRole('menuitem', { name: '置顶' }).click();
  const recent = taskGroup(page, '最近');
  const pins = recent.getByRole('img', { name: '已置顶' });
  await expect(pins).toHaveCount(1);
  for (const part of [recent, taskGroup(page, 'proj')])
    await expect(part.locator('.item .t')).toHaveText(['后做的', '先做的']);

  await reloadToTasks(page);
  await expect(pins).toHaveCount(1);
  await recent.getByText('先做的').click();
  await page.getByRole('button', { name: '更多操作', exact: true }).click();
  await taskMenu(page).getByRole('menuitem', { name: '取消置顶' }).click();
  await expect(pins).toHaveCount(0);
  await expect(taskGroup(page, 'proj').locator('.item')).toHaveCount(2);
});

test('what waits is answered in the sidebar from any page, and what ends meanwhile is marked until it is opened', async () => {
  rig = await launch();
  const { page } = rig;
  const needsMe = taskGroup(page, '等你处理');
  const recent = taskGroup(page, '最近');
  const dots = tasks(page).getByRole('img', { name: '还没看过' });
  const answer = async (name: string) => {
    const button = needsMe.getByRole('button', { name, exact: true });
    await expect(button).toBeVisible();
    // A click right after the card came up is not taken.
    await page.waitForTimeout(600);
    await button.click();
    await expect(needsMe).toHaveCount(0);
  };

  await start(page, '[[bash go test ./...]]');
  await expect(page.getByRole('region', { name: '权限确认' })).toBeVisible();
  await expect(needsMe.getByRole('button', { name: '批准' })).toHaveCount(0);
  await openNewTask(page);
  await expect(needsMe).toContainText('1 件事等你');
  await expect(needsMe.locator('.wait-code')).toHaveText('go test ./...');
  await answer('批准');
  await expect(page.locator('.head .title:visible')).toHaveText('新建任务');
  // Both in the recent ones and in its project.
  await expect(dots).toHaveCount(2);

  await reloadToTasks(page);
  await expect(dots).toHaveCount(2);
  await recent.getByText('[[bash go test ./...]]').click();
  await expect(page.getByText('运行 go test ./...')).toBeVisible();
  await expect(dots).toHaveCount(0);
  await reloadToTasks(page);
  await expect(recent.locator('.item')).toHaveCount(1);
  await expect(dots).toHaveCount(0);

  await start(page, '[[bash make deploy]]');
  await expect(page.getByRole('region', { name: '权限确认' })).toBeVisible();
  // After a reload the request is loaded for the card alone.
  await reloadToTasks(page);
  await expect(needsMe.locator('.wait-code')).toHaveText('make deploy');
  await answer('拒绝');
  await recent.getByText('[[bash make deploy]]').click();
  await expect(page.getByRole('region', { name: '权限确认' })).toHaveCount(0);

  await start(page, '[[ask]]');
  await expect(page.getByRole('region', { name: '提问' })).toBeVisible();
  await openNewTask(page);
  await expect(needsMe).toContainText('有问题想问你');
  await needsMe.getByRole('button', { name: '去回答' }).click();
  await expect(page.getByRole('region', { name: '提问' })).toBeVisible();
});

test('the recent tasks show four, the others on demand, and can all be marked as looked at', async () => {
  const r = await launch();
  rig = r;
  const { page, socket, workdir } = r;
  await openNewTask(page);
  for (const n of [1, 2, 3, 4, 5]) {
    const made = await riftdCall(socket, 'POST', '/v1/tasks', {
      agent: 'claude-code',
      permission_mode: 'ask',
      workdir,
      prompt: `第 ${n} 个`,
      client_msg_id: `recent${n}`,
    });
    expect(made.status).toBe(200);
  }
  const recent = taskGroup(page, '最近');
  const dots = groups(page).getByRole('img', { name: '还没看过' });
  await expect(dots).toHaveCount(5, { timeout: 20_000 });
  await expect(recent.locator('.item')).toHaveCount(4);
  await recent
    .getByRole('button', { name: '更多，还有 1 个，有没看过的' })
    .click();
  await expect(recent.locator('.item')).toHaveCount(5);
  await recent.getByRole('button', { name: '收起' }).click();
  await expect(recent.locator('.item')).toHaveCount(4);
  await recent.getByRole('button', { name: '全部看过' }).click();
  await expect(dots).toHaveCount(0);

  // The task shows twice; only the row that was asked for turns into an input.
  await recent.locator('.item').first().click({ button: 'right' });
  await taskMenu(page).getByRole('menuitem', { name: '重命名' }).click();
  await recent.getByLabel('任务名称').fill('改了名');
  await recent.getByLabel('任务名称').press('Enter');
  await expect(tasks(page).getByText('改了名')).toHaveCount(2);
  await expect(dots).toHaveCount(0);

  // The device knows for the user's other clients, and what they looked at there is not marked here.
  type Listed = { id: string; updated_at: string; seen_at?: string };
  const listed = async () =>
    (await riftdCall(socket, 'GET', '/v1/tasks')).data as Listed[];
  await expect
    .poll(async () => (await listed()).every((t) => t.seen_at === t.updated_at))
    .toBe(true);
  const made = await riftdCall(socket, 'POST', '/v1/tasks', {
    agent: 'claude-code',
    permission_mode: 'ask',
    workdir,
    prompt: '在别处看',
    client_msg_id: 'elsewhere',
  });
  await expect(recent.getByRole('img', { name: '还没看过' })).toHaveCount(1, {
    timeout: 20_000,
  });
  const { id } = made.data as Listed;
  // Its turn may still have something to say after its end.
  await expect(async () => {
    const t = (await listed()).find((t) => t.id === id)!;
    const seen = await riftdCall(socket, 'PUT', `/v1/tasks/${id}/seen`, {
      seen_at: t.updated_at,
    });
    expect(seen.status).toBe(200);
    await expect(dots).toHaveCount(0, { timeout: 1_000 });
  }).toPass({ timeout: 15_000 });
});

test('a task is named after what it is about without looking new, until it is renamed', async () => {
  const r = await launch();
  rig = r;
  const { page, socket } = r;
  const side = taskGroup(page, 'proj');
  const title = page.locator('.head .title:visible');
  await start(page, '看下这个 [[slowtitle]] [[title 登录页白屏]]');
  await expect(page.getByText('收到：看下这个')).toBeVisible();
  type Listed = { updated_at: string; seen_at?: string };
  await expect
    .poll(async () => {
      const [t] = (await riftdCall(socket, 'GET', '/v1/tasks'))
        .data as Listed[];
      return t.seen_at === t.updated_at;
    })
    .toBe(true);
  await openNewTask(page);
  await expect(side.locator('.item .t')).toHaveText('登录页白屏');
  // The title of the turn's end comes after that of its message.
  await page.waitForTimeout(1500);
  await expect(groups(page).getByRole('img', { name: '还没看过' })).toHaveCount(
    0,
  );

  await side.getByText('登录页白屏').click();
  await expect(title).toHaveText('登录页白屏');
  await title.dblclick();
  await page.getByLabel('任务名称').fill('我起的');
  await page.getByLabel('任务名称').press('Enter');
  await expect(title).toHaveText('我起的');
  for (const text of ['第二轮', '第三轮 [[title 别的]]']) {
    await page.getByLabel('消息', { exact: true }).fill(text);
    await page.getByLabel('消息', { exact: true }).press('Enter');
    await expect(page.getByText(`收到：${text}`)).toBeVisible();
  }
  await page.waitForTimeout(500);
  await expect(title).toHaveText('我起的');
});

test('deletes a task after asking, and says so when it is deleted somewhere else', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  const mine = path.join(r.workdir, 'mine.txt');
  fs.writeFileSync(mine, 'keep');
  await start(page, '删掉我');
  await expect(page.getByText('收到：删掉我')).toBeVisible();
  const ask = async () => {
    await page.getByRole('button', { name: '更多操作', exact: true }).click();
    await taskMenu(page).getByRole('menuitem', { name: '删除' }).click();
  };
  const dialog = page.getByRole('alertdialog', { name: '删除「删掉我」？' });
  await ask();
  await expect(dialog).toContainText(
    '聊天记录和附件会从 Rift 里删掉，不能恢复。项目里的文件不受影响。',
  );
  // Enter alone must not delete anything.
  await expect(dialog.getByRole('button', { name: '取消' })).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(dialog).toHaveCount(0);
  await expect(page.getByText('收到：删掉我')).toBeVisible();

  await ask();
  await dialog.getByRole('button', { name: '删除', exact: true }).click();
  await expect(dialog).toHaveCount(0);
  await expect(page.locator('.head .title:visible')).toHaveText('新建任务');
  await expect(tasks(page)).toContainText('还没有任务');
  const left = await riftdCall(r.socket, 'GET', '/v1/tasks');
  expect(left.data).toEqual([]);
  expect(fs.existsSync(mine)).toBe(true);

  // Another client deletes the task on screen.
  await start(page, '别处删的');
  await expect(page.getByText('收到：别处删的')).toBeVisible();
  const [task] = (await riftdCall(r.socket, 'GET', '/v1/tasks')).data as Task[];
  await expect
    .poll(
      async () =>
        (await riftdCall(r.socket, 'DELETE', `/v1/tasks/${task.id}`)).status,
    )
    .toBe(200);
  await expect(page.getByText('这个任务已经删除')).toBeVisible();
  await expect(tasks(page)).toContainText('还没有任务');
});

test('deleting a chat takes its folder along, and asks again while something runs in the background', async () => {
  rig = await launch();
  const { page } = rig;
  await start(page, '[[pwd]]', '对话');
  const reply = page.getByText(/^cwd: /);
  await expect(reply).toHaveText(/\/chats\/\d{4}-\d{2}-\d{2}-[0-9a-f]{8}$/);
  const folder = (await reply.textContent())!.replace(/^cwd: /, '').trim();
  expect(fs.existsSync(folder)).toBe(true);

  await page
    .getByLabel('消息', { exact: true })
    .fill('[[longtask bash 60000 bg]]');
  await page.getByLabel('消息', { exact: true }).press('Enter');
  await expect(page.getByText('已在后台启动')).toBeVisible();
  const chats = taskGroup(page, '对话');
  await expect(chats.getByText('后台运行中')).toBeVisible();
  await chats.getByText('[[pwd]]').click({ button: 'right' });
  await taskMenu(page).getByRole('menuitem', { name: '删除' }).click();
  const dialog = page.getByRole('alertdialog');
  await expect(dialog).toContainText(
    '这个对话的文件夹，和 Agent 在里面做出来的文件，也会一起删掉。',
  );
  await expect(dialog).toContainText(folder);
  await dialog.getByRole('button', { name: '删除', exact: true }).click();

  await expect(dialog).toContainText('后台还有命令在运行');
  expect(fs.existsSync(folder)).toBe(true);
  await dialog.getByRole('button', { name: '停掉并删除' }).click();
  await expect(chats).toHaveCount(0);
  await expect.poll(() => fs.existsSync(folder)).toBe(false);
});

test('a project on two devices is one group, until it is set to stand alone', async () => {
  const { page } = await launchTwo();
  const group = taskGroup(page, 'proj');
  await expect(group.locator('.sec .aside')).toHaveText('2 台设备');
  await expect(group.locator('.item .t')).toHaveText(['那边的', '这里的']);
  await expect(group.locator('.item .devtag')).toHaveText(['box', '本机']);

  // With one device picked, only its tasks show and a new one starts there, with what was typed already.
  await openNewTask(page);
  await expectPicked(page, '执行设备', '本机');
  await page.getByLabel('要做的事').fill('先写好的');
  await devices(page).getByRole('button', { name: 'box' }).click();
  await expect(groups(page).locator('.item .t')).toHaveText(['那边的']);
  await expect(tasks(page).locator('.devtag')).toHaveCount(0);
  await openNewTask(page);
  await expectPicked(page, '执行设备', 'box');
  await expect(page.getByLabel('要做的事')).toHaveValue('先写好的');
  await devices(page).getByRole('button', { name: '全部' }).click();
  await expect(group.locator('.item')).toHaveCount(2);

  // Hiding takes the project on both devices, and showing one of them again brings both back.
  let menu = await openProjectMenu(page, 'proj');
  await menu.getByRole('menuitem', { name: '隐藏项目' }).click();
  await expect(group).toHaveCount(0);
  await openSettings(page, '项目');
  const list = page.getByRole('region', { name: '项目', exact: true });
  const back = list.getByRole('button', { name: '取消隐藏 proj' });
  await expect(back).toHaveCount(2);
  await back.first().click();
  await expect(back).toHaveCount(0);
  await page.getByRole('button', { name: '关闭设置' }).click();
  await expect(group.locator('.item')).toHaveCount(2);

  // The mouse crosses 新建任务 on its way to the second device.
  menu = await openProjectMenu(page, 'proj');
  await menu.getByRole('menuitem', { name: '项目设置' }).hover();
  const where = page.getByRole('menu', { name: '项目设置' });
  const to = (await where
    .getByRole('menuitem', { name: 'box' })
    .boundingBox())!;
  await page.mouse.move(to.x + 20, to.y + to.height / 2, { steps: 12 });
  // Longer than an item crossed on the way waits before it closes the submenu.
  await page.waitForTimeout(400);
  await where.getByRole('menuitem', { name: '本机' }).click();
  const field = page.getByRole('button', {
    name: /^在列表里和谁合成一组/,
  });
  await expect(field).toHaveText('自动：和 box 的 proj 一组');
  const choices = page.getByRole('menu', { name: '在列表里和谁合成一组' });
  await field.click();
  await expect(choices).toBeVisible();
  // Esc is for the menu, not for leaving settings.
  await page.keyboard.press('Escape');
  await expect(choices).toHaveCount(0);
  await expect(field).toBeVisible();
  await field.click();
  await choices.getByRole('menuitemradio', { name: '单独一组' }).click();
  await expect(field).toHaveText('单独一组');
  await page.getByRole('button', { name: '保存' }).click();
  await expect(page.getByText('已保存')).toBeVisible();
  await page.getByRole('button', { name: '关闭设置' }).click();

  // Two groups of one name are told apart by where they are.
  await expect(group).toHaveCount(0);
  await expect(groups(page).locator('.sec .name')).toHaveText([
    /^proj · .+\/proj$/,
    /^proj · .+\/proj$/,
  ]);
});

test('the tasks of a device that goes offline stay in the list, also after a restart', async () => {
  const { page, box } = await launchTwo();
  await box.stop();
  await openSettings(page, '设备');
  await expect(page.getByRole('region', { name: 'box' })).toContainText(
    '离线',
    { timeout: 20_000 },
  );
  await page.getByRole('button', { name: '关闭设置' }).click();
  const row = groups(page).locator('.item.off');
  await expect(row).toHaveText(/那边的/);

  await reloadToTasks(page);
  await expect(row).toHaveText(/那边的/);
  await row.click({ button: 'right' });
  await expect(taskMenu(page)).toContainText('设备离线，现在不能操作');
  await expect(
    taskMenu(page).getByRole('menuitem', { name: '删除' }),
  ).toBeDisabled();
  await page.keyboard.press('Escape');
  await row.click();
  await expect(
    page.getByRole('status').filter({ hasText: 'box 离线' }),
  ).toBeVisible();
  // Where it works can still be read and copied, and not opened.
  await page.getByRole('button', { name: /^在哪里做：box，/ }).click();
  const where = page.getByRole('dialog', { name: '在哪里做' });
  await expect(where).toContainText('离线');
  await expect(where).toContainText('/proj');
  await expect(
    where.getByRole('button', { name: '复制', exact: true }),
  ).toBeEnabled();
  await expect(
    where.getByRole('button', { name: /^在右侧看文件/ }),
  ).toBeDisabled();
  await page.keyboard.press('Escape');

  // A search in the project says which of its devices was left out.
  const menu = await openProjectMenu(page, 'proj');
  await menu.getByRole('menuitem', { name: '搜索任务' }).click();
  const search = page.getByRole('dialog', { name: '搜索任务' });
  await search.getByLabel('搜索内容').fill('那边的');
  await expect(search.getByRole('alert')).toHaveText(
    'box暂时搜不到：这台设备现在离线',
  );
  // So does one of everything, whatever was found elsewhere.
  await search.getByRole('button', { name: '搜索全部任务' }).click();
  await search.getByLabel('搜索内容').fill('没人说过的话');
  await expect(search).toContainText('能搜到的设备上没有找到相关任务');
  await expect(search.getByRole('alert')).toHaveText(
    'box暂时搜不到：这台设备现在离线',
  );
  await page.keyboard.press('Escape');

  // And the board, which had nothing of it when it was last there.
  await page.getByRole('button', { name: /^任务板/ }).click();
  await expect(page.getByRole('note')).toHaveText(
    /^「box」离线，.+ 看到时这里没有它的事$/,
  );
  await expect(page.getByRole('main')).toContainText('看得到的设备上还没有事');

  // Of its project only what the list needs is remembered, so settings must not offer it to be changed.
  await openSettings(page, '项目');
  await page.getByRole('textbox', { name: '搜索设置' }).fill('proj');
  await expect(
    page
      .getByRole('list', { name: '搜索结果' })
      .getByRole('listitem')
      .filter({ hasText: '项目 ·' }),
  ).toHaveText(['proj项目 · desk']);
});

test('a task deleted while this device was away is gone once it is back', async () => {
  const r = await launchTwo();
  const { page, box } = r;
  await expect(groups(page).locator('.item .t')).toHaveText([
    '那边的',
    '这里的',
  ]);
  const [there] = (await riftdCall(box.socket, 'GET', '/v1/tasks'))
    .data as Task[];
  await r.stopRiftd();
  await expect
    .poll(
      async () =>
        (await riftdCall(box.socket, 'DELETE', `/v1/tasks/${there.id}`)).status,
    )
    .toBe(200);
  await expect(tasks(page)).toContainText('那边的');
  await r.startRiftd();
  await expect(groups(page).locator('.item .t')).toHaveText(['这里的'], {
    timeout: 20_000,
  });
});

test('settings lists every task to read and clean up, many at a time', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  for (const [prompt, project] of [
    ['留着的', 'proj'],
    ['旧的一', 'proj'],
    ['旧的对话', '对话'],
  ]) {
    await start(page, prompt, project);
    await expect(page.getByText(`收到：${prompt}`)).toBeVisible();
  }
  await start(page, '[[bash make deploy]]', 'proj');
  await expect(page.getByRole('region', { name: '权限确认' })).toBeVisible();
  const all = (await riftdCall(r.socket, 'GET', '/v1/tasks')).data as Task[];
  const folder = all.find((t) => t.chat)!.workdir;
  expect(fs.existsSync(folder)).toBe(true);

  await openSettings(page, '任务和对话');
  const sheet = page.getByRole('region', { name: '任务和对话' });
  const rows = sheet.locator('tbody tr');
  const row = (title: string) => rows.filter({ hasText: title });
  const tick = (title: string) => row(title).getByRole('checkbox');
  const bar = sheet.getByRole('toolbar', { name: '对选中的操作' });
  await expect(rows).toHaveCount(4);

  // A title opens the record, to read only; closing it leaves the page as it was.
  await tick('旧的一').check();
  await row('旧的一').getByRole('button').click();
  const record = page.getByRole('dialog', { name: '旧的一' });
  await expect(record).toContainText('收到：旧的一');
  await expect(record.getByRole('textbox')).toHaveCount(0);
  await page.keyboard.press('Escape');
  await expect(record).toHaveCount(0);
  await expect(row('旧的一').getByRole('button')).toBeFocused();
  await expect(tick('旧的一')).toBeChecked();

  // What a filter hides is not picked any more.
  const pickProject = async (name: string) => {
    await sheet.getByRole('button', { name: /^项目/ }).click();
    await page
      .getByRole('menu', { name: '项目' })
      .getByRole('menuitemradio', { name, exact: true })
      .click();
  };
  await pickProject('对话');
  await expect(rows).toHaveCount(1);
  await expect(bar).toHaveCount(0);
  await pickProject('全部');
  await expect(rows).toHaveCount(4);
  await expect(tick('旧的一')).not.toBeChecked();

  // The question is about what the table shows now: one that has left it meanwhile is not deleted.
  const dialog = page.getByRole('alertdialog');
  const old = all.find((t) => t.title === '旧的一')!;
  const rename = (title: string) =>
    riftdCall(r.socket, 'PUT', `/v1/tasks/${old.id}/title`, { title });
  await sheet.getByLabel('按标题筛选').fill('旧的');
  await expect(rows).toHaveCount(2);
  await sheet.getByRole('checkbox', { name: '全选筛选出来的' }).check();
  await bar.getByRole('button', { name: '删除 2 个' }).click();
  await expect(dialog).toContainText('删除 2 个任务和对话？');
  await rename('又用上了');
  await expect(dialog).toContainText('删除 1 个对话？');
  await dialog.getByRole('button', { name: '取消' }).click();
  await rename('旧的一');
  await sheet.getByLabel('按标题筛选').fill('');
  await expect(rows).toHaveCount(4);

  await sheet.getByRole('checkbox', { name: '全选筛选出来的' }).check();
  await tick('留着的').uncheck();
  await bar.getByRole('button', { name: '删除 3 个' }).click();
  await expect(dialog).toContainText('删除 2 个任务和对话？');
  await expect(dialog.getByRole('listitem')).toHaveText([
    '1 个对话的文件夹和里面的文件会一起删掉',
    '另外选中的 1 个在等你处理，不会删',
  ]);
  await expect(dialog.getByRole('button', { name: '取消' })).toBeFocused();
  await dialog.getByRole('button', { name: '删除 2 个' }).click();
  await expect(sheet.locator('.ses-done')).toContainText('删掉了 2 个。');
  await expect(rows).toHaveCount(2);
  // What was left alone stays picked.
  await expect(tick('make deploy')).toBeChecked();
  await expect.poll(() => fs.existsSync(folder)).toBe(false);
  const left = (await riftdCall(r.socket, 'GET', '/v1/tasks')).data as Task[];
  expect(left.map((t) => t.title).sort()).toEqual([
    '[[bash make deploy]]',
    '留着的',
  ]);

  await tick('留着的').check();
  await bar.getByRole('button', { name: '归档', exact: true }).click();
  await expect(sheet.locator('.ses-done')).toContainText(
    '归档了 1 个。跳过 1 个：在等你处理。',
  );
  await expect(row('留着的')).toContainText('已归档');
  await sheet.getByRole('button', { name: '撤销' }).click();
  await expect(sheet.locator('.ses-done')).toContainText('取消归档了 1 个。');
  await expect(row('留着的')).not.toContainText('已归档');
  await tick('留着的').check();
  await bar.getByRole('button', { name: '归档', exact: true }).click();
  await expect(row('留着的')).toContainText('已归档');
  await tick('留着的').check();
  await bar.getByRole('button', { name: '取消归档' }).click();
  await expect(row('留着的')).not.toContainText('已归档');

  // After a restart the record has to come from the device.
  await reloadToTasks(page);
  await openSettings(page, '任务和对话');
  await row('留着的').getByRole('button').click();
  await expect(page.getByRole('dialog', { name: '留着的' })).toContainText(
    '收到：留着的',
  );
  await page
    .getByRole('dialog', { name: '留着的' })
    .getByRole('button', { name: '在任务页打开' })
    .click();
  await expect(page.locator('.head .title:visible')).toHaveText('留着的');
  await expect(page.getByText('收到：留着的')).toBeVisible();
});

test('a batch takes a worktree along only when asked to, and goes on after settings are left', async () => {
  const r = await launchTwo();
  const { page, box, workdir } = r;
  const git = (...args: string[]) =>
    execFileSync(
      'git',
      ['-c', 'user.name=e2e', '-c', 'user.email=e2e@example.com', ...args],
      {
        cwd: workdir,
        env: { ...process.env, GIT_CONFIG_GLOBAL: '/dev/null' },
      },
    );
  git('init', '-q');
  git('commit', '-q', '--allow-empty', '-m', 'init');
  const folders: Record<string, string> = {};
  for (const name of ['one', 'two']) {
    const { status, data } = await riftdCall(r.socket, 'POST', '/v1/tasks', {
      workdir,
      agent: 'claude-code',
      permission_mode: 'ask',
      prompt: `树 ${name}`,
      client_msg_id: name,
      worktree: { branch: `rift/${name}` },
    });
    expect(status).toBeLessThan(300);
    folders[name] = (data as Task).workdir;
  }
  await openSettings(page, '任务和对话');
  const sheet = page.getByRole('region', { name: '任务和对话' });
  const row = (title: string) =>
    sheet.locator('tbody tr').filter({ hasText: title });
  const dialog = page.getByRole('alertdialog');
  const ask = async (title: string) => {
    await expect(row(title)).toContainText('这一轮做完了');
    await row(title).getByRole('checkbox').check();
    await sheet
      .getByRole('toolbar', { name: '对选中的操作' })
      .getByRole('button', { name: '删除 1 个' })
      .click();
  };
  const confirm = () =>
    dialog.getByRole('button', { name: '删除 1 个' }).click();

  await ask('树 one');
  await expect(
    dialog.getByRole('checkbox', { name: /1 个 worktree 目录/ }),
  ).not.toBeChecked();
  await confirm();
  await expect(row('树 one')).toHaveCount(0);
  expect(fs.existsSync(folders.one)).toBe(true);
  await ask('树 two');
  await dialog.getByRole('checkbox', { name: /1 个 worktree 目录/ }).check();
  await confirm();
  await expect(row('树 two')).toHaveCount(0);
  expect(fs.existsSync(folders.two)).toBe(false);

  box.pause();
  try {
    await ask('那边的');
    await confirm();
    await expect(sheet).toContainText('正在删除 0 / 1');
    await page.getByRole('button', { name: '关闭设置' }).click();
  } finally {
    box.resume();
  }
  await expect(page.locator('.toast')).toContainText('删掉了 1 个。');
  await expect(groups(page).locator('.item .t')).toHaveText(['这里的']);
});

test('先不管 leaves alone what was already told to go on', async () => {
  const web = await launchWeb();
  try {
    const { page, box } = web;
    for (const name of ['甲', '乙'])
      await riftdCall(box.socket, 'POST', '/v1/tasks', {
        agent: 'claude-code',
        workdir: web.workdir,
        permission_mode: 'ask',
        prompt: `[[slow 60000]] ${name}`,
        client_msg_id: name,
      });
    const all = async () =>
      (await riftdCall(box.socket, 'GET', '/v1/tasks')).data as Task[];
    await expect
      .poll(async () => (await all()).map((t) => t.status))
      .toEqual(['running', 'running']);
    await box.restart();
    await loginWeb(page);
    const card = page.getByRole('region', { name: '上次没做完' });
    await expect(card).toContainText('2 个任务上次没做完', { timeout: 30_000 });

    const later: string[] = [];
    page.on('request', (r) => {
      if (r.url().endsWith('/continue/later')) later.push(r.url());
    });
    let go = () => {};
    const held = new Promise<void>((r) => (go = r));
    await page.route('**/continue', async (r) => {
      await held;
      await r.continue();
    });
    await card.getByRole('button', { name: /^继续：.*甲$/ }).click();
    const off = card.getByRole('button', { name: '先不管' });
    await off.click();
    await expect(card).toContainText('1 个任务上次没做完');
    const second = (await all()).find((t) => t.title.endsWith('乙'))!;
    expect(later.map((u) => u.split('/').at(-3))).toEqual([second.id]);
    // The only one left is on its way already.
    await expect(off).toBeDisabled();
    go();
    await expect(card).toHaveCount(0);
    expect((await all()).find((t) => t.id !== second.id)?.cut_off).toBeFalsy();
  } finally {
    await web.close();
  }
});
