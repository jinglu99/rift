import { execFileSync } from 'node:child_process';
import * as fs from 'node:fs';
import * as path from 'node:path';
import { expect, type Page, test } from '@playwright/test';
import type {
  CleanList,
  Device,
  Task,
  TodoList,
  CleanJobReply,
  CleanRequest,
} from '../../shared/types';
import {
  launchWeb,
  loginWeb,
  openSettings,
  riftdCall,
  taskGroup,
  type WebRig,
} from './launch';

let close: (() => Promise<void>) | undefined;
test.afterEach(async () => {
  await close?.();
  close = undefined;
});

const git = (dir: string, ...args: string[]) =>
  execFileSync(
    'git',
    ['-c', 'user.name=t', '-c', 'user.email=t@example.com', ...args],
    { cwd: dir, encoding: 'utf8' },
  );

const tasks = async (rig: WebRig) =>
  (await riftdCall(rig.box.socket, 'GET', '/v1/tasks')).data as Task[];

// give has the boss give work out on a branch of its own and returns the task once it is done.
async function give(rig: WebRig, title: string, branch: string) {
  const { page } = rig;
  const box = page.getByLabel('消息', { exact: true });
  await box.fill(
    `[[rift start_task ${JSON.stringify({ text: title, title, project: 'proj', branch })}]]`,
  );
  await box.press('Enter');
  await expect(
    page.getByRole('button', { name: `「${title}」这一轮做完了` }),
  ).toBeVisible({ timeout: 20_000 });
  return (await tasks(rig)).find((t) => t.branch === branch)!;
}

const commit = (t: Task, file: string) => {
  fs.writeFileSync(path.join(t.workdir, file), file);
  git(t.workdir, 'add', '-A');
  git(t.workdir, 'commit', '-qm', `加上 ${file}`);
};

// right is the user's 没问题 on the board.
async function right(rig: WebRig, t: Task) {
  const { data } = await riftdCall(rig.box.socket, 'GET', '/v1/todos');
  const todo = (data as TodoList).todos.find((x) => x.task_id === t.id)!;
  const { status } = await riftdCall(
    rig.box.socket,
    'PATCH',
    `/v1/todos/${todo.id}`,
    { state: 'done' },
  );
  expect(status).toBe(200);
}

const rowOf = (page: Page, title: string) =>
  page
    .getByRole('dialog', { name: /清理/ })
    .getByRole('group', { name: title, exact: true });

// shown waits until a thing is up to the user: before that riftd still looks at what its task did.
async function shown(rig: WebRig, t: Task) {
  await expect
    .poll(async () => {
      const { data } = await riftdCall(rig.box.socket, 'GET', '/v1/todos');
      return (data as TodoList).todos.find((x) => x.task_id === t.id)?.ready;
    })
    .toBeTruthy();
}

// begin has 小北 at work on a repository.
async function begin(rig: WebRig) {
  const { page, workdir } = rig;
  git(workdir, 'init', '-q', '-b', 'main');
  fs.writeFileSync(path.join(workdir, 'app.txt'), 'app');
  git(workdir, 'add', '-A');
  git(workdir, 'commit', '-qm', 'first');
  await loginWeb(page);
  await openSettings(page, '总管');
  await page.getByRole('button', { name: '展开没有总管的项目' }).click();
  await page.getByRole('button', { name: 'proj归小北' }).click();
  await page.getByRole('button', { name: '让小北开始工作' }).click();
  await expect(page.locator('.head .title')).toHaveText('小北');
}

test('shots', async () => {
  test.setTimeout(300_000);
  const O = path.join(__dirname, '../../shots');
  fs.mkdirSync(O, { recursive: true });
  const rig = await launchWeb();
  close = rig.close;
  const { page, workdir } = rig;
  await begin(rig);
  const made: Task[] = [];
  const titles = ['登录页能记住账号', '把首页的字调大一号', '修好图片上传到一半就停', '整理设置页的分组', '搜索结果按时间排', '换掉旧的通知接口', '列表滚动更顺'];
  for (const [n, title] of titles.entries()) {
    const x = await give(rig, title, `work/${n}`);
    await shown(rig, x);
    commit(x, `f${n}.txt`);
    git(workdir, 'merge', '-q', '--no-edit', `work/${n}`);
    await right(rig, x);
    made.push(x);
  }
  // mode: how far the job is said to be.
  let mode: 'half' | 'real' | 'cut' | 'stopped' = 'half';
  await page.route('**/v1/categories/*/cleanup**', async (route) => {
    const url = route.request().url();
    const post = route.request().method() === 'POST';
    if (!url.endsWith('job=1') && !(post && url.endsWith('/cleanup'))) return route.continue();
    if (post) fs.writeFileSync(path.join(made[1]!.workdir, '草稿.md'), '刚想到的');
    const response = await route.fetch();
    const got = await response.json();
    if (got.job && mode !== 'real') {
      const at = (n: number) => mode === 'half' ? (['cleaned', 'left', 'cleaning'][n] ?? 'waiting') : n < 3 ? 'cleaned' : 'untouched';
      got.job = { ...got.job, ended: mode === 'half' ? undefined : mode, items: got.job.items.map((i: { title: string }, n: number) => ({
        ...i, state: at(n), bytes: at(n) === 'cleaned' ? 2_040_000_000 : undefined,
        why: at(n) === 'left' ? '里面有没合并或没提交的改动，要单独勾选才清：没提交的新文件 1 个：草稿.md' : undefined })) };
    }
    await route.fulfill({ json: got });
  });
  const box = page.getByRole('dialog', { name: '清理小北派出去的任务' });
  const sizes = [['pc', 1100, 900], ['narrow', 700, 800], ['phone', 390, 844]] as const;
  const snap = async (name: string) => {
    for (const [s, width, height] of sizes) {
      await page.setViewportSize({ width, height });
      await page.waitForTimeout(500);
      await page.screenshot({ path: path.join(O, `${name}-${s}.png`) });
      if (name === '1-going' || name === '3-done') {
        await page.emulateMedia({ colorScheme: 'dark' });
        await page.waitForTimeout(200);
        await page.screenshot({ path: path.join(O, `${name}-${s}-dark.png`) });
        await page.emulateMedia({ colorScheme: 'light' });
      }
      const over = await page.evaluate(() => {
        const d = document.querySelector('.dialog.clean');
        return d ? [...d.querySelectorAll('*')].filter((e) => e.scrollWidth > e.clientWidth + 1 && getComputedStyle(e).overflowX !== 'visible').map((e) => e.className) : [];
      });
      if (over.length) console.log('OVERFLOW', name, s, over.join('|'));
    }
    await page.setViewportSize({ width: 1100, height: 900 });
  };
  const open = page.getByRole('button', { name: '清理', exact: true });
  await open.click();
  await expect(box.getByRole('button', { name: '清理 7 个' })).toBeEnabled();
  await box.getByRole('button', { name: '清理 7 个' }).click();
  await expect(box).toContainText('正在清理 3 / 7');
  await snap('1-going');
  // Large type.
  await page.evaluate(() => { document.documentElement.style.zoom = '1.5'; });
  await snap('1-going-large');
  await page.evaluate(() => { document.documentElement.style.zoom = ''; });
  await box.getByRole('button', { name: '关闭' }).last().click();
  await expect(page.getByRole('button', { name: /正在清理 3 \/ 7/ })).toBeVisible();
  await snap('2-closed');
  mode = 'real';
  await expect(page.locator('.note.cleaned')).toBeVisible();
  await expect(open).toBeVisible({ timeout: 40_000 });
  await snap('2-closed-done');
  await open.click();
  await expect(box).toContainText('清了 6 个');
  await expect(box).not.toContainText('还在核对');
  await snap('3-done');
  await box.getByRole('radio', { name: '清理记录' }).click();
  await snap('3-done-records');
  await box.getByRole('radio', { name: '已结束的' }).click();
  for (const m of ['stopped', 'cut'] as const) {
    mode = m;
    await box.getByRole('button', { name: '关闭' }).first().click();
    await page.locator('.note.cleaned').getByRole('button').click();
    await expect(box).toContainText(m === 'cut' ? 'Rift 重启了' : '你停下了');
    await snap(`4-${m}`);
  }
});
