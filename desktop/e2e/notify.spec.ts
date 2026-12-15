import { expect, type Page, test } from '@playwright/test';
import fs from 'node:fs';
import path from 'node:path';
import { launch, openSettings, reloadToTasks, riftdCall } from './launch';
import type { Task } from '../../shared/types';

type Rig = Awaited<ReturnType<typeof launch>>;

let rig: Rig | undefined;
test.afterEach(async () => {
  await rig?.close();
  rig = undefined;
});

const tasks = (page: Page) => page.getByRole('navigation', { name: '任务' });

async function addProject(r: Rig, name: string) {
  const dir = path.join(path.dirname(r.workdir), name);
  fs.mkdirSync(dir);
  const real = fs.realpathSync(dir);
  const res = await riftdCall(r.socket, 'POST', '/v1/workdirs', { path: real });
  expect(res.status).toBe(200);
  return real;
}

// Started through riftd rather than the window, so the window is never looking at it.
// The command waits for approval, so the task ends up waiting for you.
async function waitingTask(r: Rig, workdir: string, prompt: string) {
  const res = await riftdCall(r.socket, 'POST', '/v1/tasks', {
    workdir,
    agent: 'claude-code',
    permission_mode: 'ask',
    prompt: `[[bash ${prompt}]]`,
    client_msg_id: prompt,
  });
  expect(res.status).toBe(200);
  const id = (res.data as Task).id;
  await expect
    .poll(async () => {
      const t = await riftdCall(r.socket, 'GET', `/v1/tasks/${id}`);
      return (t.data as Task).status;
    })
    .toBe('waiting');
  return id;
}

async function projectMenu(page: Page, workdir: string, name: string) {
  const dir = tasks(page).getByRole('region', { name: workdir });
  // The row's name also carries the mute icon and the waiting count.
  await dir
    .getByRole('button', { name: new RegExp(`^${name}(?! 的更多操作)`) })
    .hover();
  await dir.getByRole('button', { name: `${name} 的更多操作` }).click();
  return page.getByRole('menu', { name: `${name} 的操作` });
}

test('muting a project from its menu stops its notifications, other projects still notify, and it survives a reopen', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  const site = await addProject(r, 'site');
  const dir = tasks(page).getByRole('region', { name: r.workdir });
  const icon = dir.getByRole('img', { name: '已开启消息免打扰' });
  // Tasks created before the window is up count as old ones, which are not news.
  await expect(page.locator('.head .title:visible')).toHaveText('账号');
  await page.getByRole('button', { name: '返回任务' }).click();

  const first = await waitingTask(r, r.workdir, 'echo first');
  await expect
    .poll(() => r.notes())
    .toContainEqual({
      key: first,
      title: '[[bash echo first]]',
      body: '等你处理',
    });
  await expect(icon).toHaveCount(0);

  let menu = await projectMenu(page, r.workdir, 'proj');
  await expect(menu.getByRole('menuitem')).toHaveText([
    '项目设置',
    '新建任务',
    '搜索任务',
    '在访达中打开',
    '复制路径',
    '消息免打扰',
    /^归档所有任务/,
    '隐藏项目',
  ]);
  await menu.getByRole('menuitem', { name: '消息免打扰' }).click();
  await expect(icon).toBeVisible();

  await reloadToTasks(page);
  await expect(icon).toBeVisible();
  menu = await projectMenu(page, r.workdir, 'proj');
  await expect(
    menu.getByRole('menuitem', { name: '取消免打扰' }),
  ).toBeVisible();
  await page.keyboard.press('Escape');

  const muted = await waitingTask(r, r.workdir, 'echo muted');
  const other = await waitingTask(r, site, 'echo other');
  // The app sees the muted task change first, so once the other one is logged the muted one was skipped.
  await expect.poll(() => r.notes().map((n) => n.key)).toContain(other);
  expect(r.notes().map((n) => n.key)).not.toContain(muted);

  menu = await projectMenu(page, r.workdir, 'proj');
  await menu.getByRole('menuitem', { name: '取消免打扰' }).click();
  await expect(icon).toHaveCount(0);
  const back = await waitingTask(r, r.workdir, 'echo back');
  await expect.poll(() => r.notes().map((n) => n.key)).toContain(back);
});

test('the notification switch in settings turns every notification off and stays off after a reopen', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  await openSettings(page, '通用');
  const box = page
    .getByRole('region', { name: '通用' })
    .getByRole('checkbox', { name: '系统通知' });
  await expect(box).toBeChecked();
  await box.uncheck();
  await page.reload();
  await openSettings(page, '通用');
  await expect(box).not.toBeChecked();

  const quiet = await waitingTask(r, r.workdir, 'echo quiet');
  await page.getByRole('button', { name: '返回任务' }).click();
  await expect(tasks(page)).toContainText('[[bash echo quiet]]');
  await openSettings(page, '通用');
  await box.check();
  const loud = await waitingTask(r, r.workdir, 'echo loud');
  await expect.poll(() => r.notes().map((n) => n.key)).toContain(loud);
  expect(r.notes().map((n) => n.key)).not.toContain(quiet);
});
