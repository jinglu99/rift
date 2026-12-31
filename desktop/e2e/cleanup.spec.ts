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

// Deleting takes as long as the machine needs for it.
const CLEANED = { timeout: 30_000 };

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

test('the user cleans up what is done with, loses only what they agreed to, and brings it back', async () => {
  const rig = await launchWeb();
  close = rig.close;
  const { page, workdir } = rig;
  await begin(rig);

  const good = await give(rig, '登录页能记住账号', 'fix/login');
  commit(good, 'login.txt');
  git(workdir, 'merge', '-q', '--ff-only', 'fix/login');
  await right(rig, good);
  const draft = await give(rig, '换一版首页', 'feat/home');
  commit(draft, 'home.txt');
  fs.writeFileSync(path.join(draft.workdir, '草稿.md'), '还没写完');

  await page.getByRole('button', { name: '清理', exact: true }).click();
  const box = page.getByRole('dialog', { name: '清理小北派出去的任务' });
  await expect(rowOf(page, good.title).getByRole('checkbox')).toBeChecked();
  const risky = rowOf(page, draft.title);
  await expect(risky.getByRole('checkbox')).not.toBeChecked();
  await expect(risky).toContainText('会找不回来：没提交的新文件 1 个：草稿.md');
  await expect(risky).toContainText('分支 feat/home 会留着');
  await box.getByRole('button', { name: '清理 1 个' }).click();
  await expect(box).toContainText('清了 1 个', CLEANED);
  expect(fs.existsSync(good.workdir)).toBe(false);
  expect(git(workdir, 'branch', '--list', 'fix/login')).toBe('');
  expect(fs.existsSync(draft.workdir)).toBe(true);

  // What would be lost is asked about once more, by its name.
  await risky.getByRole('checkbox').check();
  await box.getByRole('button', { name: '清理 1 个' }).click();
  const sure = page.getByRole('alertdialog');
  await expect(sure).toContainText('草稿.md');
  await sure.getByRole('button', { name: '取消' }).click();
  expect(fs.existsSync(draft.workdir)).toBe(true);

  await box.getByRole('radio', { name: '清理记录' }).click();
  await box.getByRole('button', { name: `找回${good.title}` }).click();
  await expect(page.locator('.head .title')).toHaveText(good.title);
  expect(fs.readFileSync(path.join(good.workdir, 'login.txt'), 'utf8')).toBe(
    'login.txt',
  );
});

test('cleaning by itself is turned on with a look at what is there already', async () => {
  const rig = await launchWeb();
  close = rig.close;
  const { page } = rig;
  await loginWeb(page);
  await openSettings(page, '总管');
  const auto = page.getByRole('switch', { name: '自动清理已结束的任务' });
  await expect(auto).not.toBeChecked();
  await auto.click();
  const box = page.getByRole('dialog', { name: '打开自动清理' });
  await expect(box).toContainText('不勾的留着');
  await box.getByRole('button', { name: '取消' }).click();
  await expect(auto).not.toBeChecked();
  await auto.click();
  await box.getByRole('button', { name: '打开', exact: true }).click();
  await expect(box).toHaveCount(0);
  await expect(auto).toBeChecked();
  await page
    .getByRole('radiogroup', { name: '查资料、合并、检查这类，结束多久后清' })
    .getByRole('radio', { name: '3 天' })
    .click();
  await expect
    .poll(async () => {
      const { data } = await riftdCall(rig.box.socket, 'GET', '/v1/categories');
      return (data as { clean?: { on: boolean; after_hours: number } }[])[0]
        .clean;
    })
    .toMatchObject({ on: true, after_hours: 72 });
  await expect(taskGroup(page, '总管')).toHaveCount(0);
});

test('a rule that has more go shows what that is first, and a deleted branch comes back', async () => {
  const rig = await launchWeb();
  close = rig.close;
  const { page, workdir } = rig;
  await begin(rig);
  const waits = await give(rig, '导出不再乱码', 'fix/export');
  await shown(rig, waits);
  commit(waits, 'export.txt');
  git(workdir, 'merge', '-q', '--ff-only', 'fix/export');
  const same = await give(rig, '搜索按时间排', 'feat/sort');
  await shown(rig, same);
  commit(same, 'sort.txt');
  git(workdir, 'merge', '-q', '--squash', 'feat/sort');
  git(workdir, 'commit', '-qm', '搜索：默认按时间排序');
  await right(rig, same);
  const draft = await give(rig, '换一版首页', 'feat/home');
  await shown(rig, draft);
  commit(draft, 'home.txt');
  const branch = (name: string) => git(workdir, 'branch', '--list', name);

  await openSettings(page, '总管');
  await page.getByRole('switch', { name: '自动清理已结束的任务' }).click();
  await page
    .getByRole('dialog', { name: '打开自动清理' })
    .getByRole('button', { name: '打开', exact: true })
    .click();
  await page.getByRole('button', { name: '展开：更多规则' }).click();
  const idle = page.getByRole('radiogroup', {
    name: '合并了，但你没点“没问题”的',
  });
  await idle.getByRole('radio', { name: '7 天后清', exact: true }).click();
  const asked = page.getByRole('dialog', {
    name: '没点“没问题”的，7 天后也清',
  });
  await expect(asked.getByRole('checkbox')).toHaveCount(1);
  await expect(
    asked.getByRole('checkbox', { name: `清理${waits.title}` }),
  ).not.toBeChecked();
  await asked.getByRole('button', { name: '不改了' }).click();
  await expect(idle.getByRole('radio', { name: '等我点' })).toBeChecked();
  await idle.getByRole('radio', { name: '7 天后清', exact: true }).click();
  await asked.getByRole('button', { name: '改成 7 天后清' }).click();
  await expect(asked).toHaveCount(0);
  await expect(
    idle.getByRole('radio', { name: '7 天后清', exact: true }),
  ).toBeChecked();
  expect(fs.existsSync(waits.workdir)).toBe(true);

  await page
    .getByRole('radiogroup', { name: '认不出合没合并的' })
    .getByRole('radio', { name: '比对内容' })
    .click();
  const match = page.getByRole('dialog', { name: '比对内容，认出合没合并' });
  await expect(match).toContainText(
    '「搜索：默认按时间排序」一样，改了 1 个文件',
  );
  await expect(match.getByRole('checkbox')).toHaveCount(1);
  await match.getByRole('checkbox').check();
  await match
    .getByRole('button', { name: '改成比对内容，并清理 1 个' })
    .click();
  // It goes on by itself, and the window closes when all is done.
  await expect(page.locator('.dialog.clean')).toHaveCount(0, CLEANED);
  expect(fs.existsSync(same.workdir)).toBe(false);
  expect(branch('feat/sort')).toBe('');
  await page.getByRole('button', { name: '都改回默认' }).click();
  await expect(idle.getByRole('radio', { name: '等我点' })).toBeChecked();

  // A branch that is not merged goes only this once, and is there to be brought back.
  await page.getByRole('button', { name: '清理…' }).click();
  const box = page.getByRole('dialog', { name: '清理小北派出去的任务' });
  await box.getByRole('radio', { name: '一起删' }).click();
  await rowOf(page, draft.title).getByRole('checkbox').check();
  await box.getByRole('button', { name: '清理 1 个' }).click();
  const sure = page.getByRole('alertdialog');
  await expect(sure).toContainText('留底 30 天');
  await sure.getByRole('button', { name: '清理，分支也删' }).click();
  await expect(box).toContainText('清了 1 个', CLEANED);
  expect(branch('feat/home')).toBe('');
  await box.getByRole('radio', { name: '清理记录' }).click();
  await expect(box).toContainText('没合并的分支也删了，留底到');
  await box.getByRole('button', { name: `找回${draft.title}` }).click();
  await expect(page.locator('.head .title')).toHaveText(draft.title);
  expect(branch('feat/home')).toContain('feat/home');
  expect(fs.readFileSync(path.join(draft.workdir, 'home.txt'), 'utf8')).toBe(
    'home.txt',
  );
});

// The devices are read again every few seconds, which is when one that has come online shows.
test('what the user agreed to is what is cleaned, whatever devices come and go meanwhile', async () => {
  test.setTimeout(120_000);
  const rig = await launchWeb();
  close = rig.close;
  const { page, workdir } = rig;
  await begin(rig);
  const draft = await give(rig, '换一版首页', 'feat/home');
  await shown(rig, draft);
  commit(draft, 'home.txt');
  const other = await give(rig, '试一个想法', 'feat/idea');
  await shown(rig, other);
  commit(other, 'idea.txt');

  // rack is a second device that answers like the first, with one finished task of its own.
  let rack = false;
  let reads = 0;
  let looks = 0;
  let box = '';
  await page.route('**/web/api/v1/devices', async (route) => {
    const response = await route.fetch();
    const list = (await response.json()) as Device[];
    const one = list.find((d) => d.online)!;
    box = one.info.device_id;
    reads++;
    await route.fulfill({
      json: [
        ...list,
        {
          ...one,
          online: rack,
          info: { ...one.info, device_id: 'rack', name: 'rack' },
        },
      ],
    });
  });
  await page.route('**/web/api/v1/devices/rack/**', async (route) => {
    const url = route.request().url();
    if (url.endsWith('job=1')) return route.fulfill({ json: {} });
    if (/\/cleanup(\?|$)/.test(url)) {
      looks++;
      const items = [
        {
          task_id: 't_rack',
          title: '另一台上的',
          finished_at: '2026-01-01T00:00:00Z',
          state: 'ready',
          why: [],
          loses: [],
          unmerged: [],
          seen: 'x',
        },
      ];
      return route.fulfill({ json: { items, records: [] } });
    }
    if (url.endsWith('/v1/categories')) {
      const response = await route.fetch({
        url: url.replace('/devices/rack/', `/devices/${box}/`),
      });
      return route.fulfill({ json: await response.json() });
    }
    return route.abort();
  });
  const readAgain = async () => {
    const n = reads;
    await expect.poll(() => reads, { timeout: 30_000 }).toBeGreaterThan(n + 1);
  };
  // The first look takes longer than it takes to read the devices again.
  let slow = true;
  await page.route('**/v1/categories/*/cleanup*', async (route) => {
    if (route.request().url().includes('/devices/rack/'))
      return route.fallback();
    if (slow) await readAgain();
    slow = false;
    await route.continue();
  });

  await openSettings(page, '总管');
  await page.getByRole('button', { name: '清理…' }).click();
  const dialog = page.getByRole('dialog', { name: '清理小北派出去的任务' });
  await dialog
    .getByRole('radio', { name: '一起删' })
    .click({ timeout: 40_000 });
  await rowOf(page, draft.title).getByRole('checkbox').check();
  await dialog.getByRole('button', { name: '清理 1 个' }).click();
  const sure = page.getByRole('alertdialog');
  await expect(sure).toContainText('1 个任务的分支会一起删');

  rack = true;
  await readAgain();
  expect(looks).toBe(0);
  await expect(sure).toContainText('1 个任务的分支会一起删');
  await sure.getByRole('button', { name: '取消' }).click();
  // Now the list follows, and what the user said stays.
  await expect(rowOf(page, '另一台上的')).toBeVisible();
  await expect(dialog.getByRole('radio', { name: '一起删' })).toBeChecked();
  await expect(rowOf(page, draft.title).getByRole('checkbox')).toBeChecked();
  await expect(
    rowOf(page, other.title).getByRole('checkbox'),
  ).not.toBeChecked();
  await rowOf(page, '另一台上的').getByRole('checkbox').uncheck();
  await dialog.getByRole('button', { name: '清理 1 个' }).click();
  await expect(sure).toContainText('1 个任务的分支会一起删');
  rack = false;
  await readAgain();
  await sure.getByRole('button', { name: '清理，分支也删' }).click();
  await expect(dialog).toContainText('清了 1 个', CLEANED);
  expect(git(workdir, 'branch', '--list', 'feat/home')).toBe('');
  expect(fs.existsSync(draft.workdir)).toBe(false);
  expect(fs.existsSync(other.workdir)).toBe(true);
});

test('what is done is listed at once, and each can be picked as soon as it is looked into', async () => {
  test.setTimeout(120_000);
  const rig = await launchWeb();
  close = rig.close;
  const { page, workdir } = rig;
  await begin(rig);
  const good = await give(rig, '登录页能记住账号', 'fix/login');
  await shown(rig, good);
  commit(good, 'login.txt');
  git(workdir, 'merge', '-q', '--ff-only', 'fix/login');
  await right(rig, good);
  const draft = await give(rig, '换一版首页', 'feat/home');
  await shown(rig, draft);
  commit(draft, 'home.txt');

  // slow is a second device that never answers.
  await page.route('**/web/api/v1/devices', async (route) => {
    const response = await route.fetch();
    const list = (await response.json()) as Device[];
    const one = list.find((d) => d.online)!;
    await route.fulfill({
      json: [
        ...list,
        { ...one, info: { ...one.info, device_id: 'slow', name: '旧电脑' } },
      ],
    });
  });
  const known = await page.evaluate(async () => {
    const r = await fetch('/web/api/v1/devices');
    return ((await r.json()) as Device[]).find((d) => d.online)!.info.device_id;
  });
  await page.route('**/web/api/v1/devices/slow/**', async (route) => {
    const url = route.request().url();
    if (!url.endsWith('/v1/categories')) return;
    const response = await route.fetch({
      url: url.replace('/devices/slow/', `/devices/${known}/`),
    });
    await route.fulfill({ json: await response.json() });
  });
  // The folders take as long to look into as the test says.
  let through: string[] = [];
  const asked: (string | null)[] = [];
  await page.route('**/v1/categories/*/cleanup*', async (route) => {
    const url = new URL(route.request().url());
    if (
      route.request().method() !== 'GET' ||
      url.searchParams.has('job') ||
      url.pathname.includes('/slow/')
    )
      return route.fallback();
    asked.push(url.searchParams.get('since'));
    const response = await route.fetch();
    const list = (await response.json()) as CleanList;
    await route.fulfill({
      json: {
        ...list,
        items: list.items.map((i) =>
          through.includes(i.task_id)
            ? i
            : {
                ...i,
                state: 'checking',
                why: [],
                loses: [],
                unmerged: [],
                seen: '',
              },
        ),
      },
    });
  });

  await openSettings(page, '总管');
  await page.getByRole('button', { name: '清理…' }).click();
  const box = page.getByRole('dialog', { name: '清理小北派出去的任务' });
  const tick = (t: Task) => rowOf(page, t.title).getByRole('checkbox');
  await expect(box).toContainText('还在核对 2 个');
  await expect(box).toContainText('旧电脑 还没回应');
  await expect(tick(good)).toBeDisabled();
  await expect(tick(good)).not.toBeChecked();
  await expect(tick(draft)).toBeDisabled();
  await expect(
    box.getByRole('button', { name: '清理', exact: true }),
  ).toBeDisabled();

  through = [good.id];
  await expect(tick(good)).toBeChecked();
  await expect(box).toContainText('还在核对 1 个，已经看完 1 个');
  await expect(tick(draft)).toBeDisabled();
  await expect(box.getByRole('button', { name: '清理 1 个' })).toBeEnabled();
  await tick(good).uncheck();

  // What the user said stays as the rest comes in.
  through = [good.id, draft.id];
  await expect(rowOf(page, draft.title)).toContainText('1 个提交还没合进主线');
  await expect(box).not.toContainText('还在核对');
  await expect(tick(draft)).not.toBeChecked();
  await expect(tick(good)).not.toBeChecked();
  expect(asked[0]).toBeNull();
  expect(new Set(asked.slice(1)).size).toBe(1);

  // Closed in the middle and opened again, on a phone this time.
  await box.getByRole('button', { name: '取消' }).click();
  through = [];
  await page.getByRole('button', { name: '清理…' }).click();
  await expect(box).toContainText('还在核对 2 个');
  await box.getByRole('button', { name: '取消' }).click();
  await expect(box).toHaveCount(0);
  await page.setViewportSize({ width: 390, height: 844 });
  through = [good.id, draft.id];
  await page.getByRole('button', { name: '清理…' }).click();
  // What they took out before stays out.
  await expect(tick(good)).toBeEnabled();
  await expect(tick(good)).not.toBeChecked();
  await tick(good).check();
  const at = await box.boundingBox();
  expect(at!.x).toBeGreaterThanOrEqual(0);
  expect(at!.x + at!.width).toBeLessThanOrEqual(390);
  await box.getByRole('button', { name: '清理 1 个' }).click();
  await expect(box).toContainText('清了 1 个', CLEANED);
  expect(fs.existsSync(good.workdir)).toBe(false);
  expect(fs.existsSync(draft.workdir)).toBe(true);
});

test('cleaning goes on with the window closed, and the conversation tells what came of it', async () => {
  test.setTimeout(120_000);
  const rig = await launchWeb();
  close = rig.close;
  const { page, workdir } = rig;
  await begin(rig);
  const made: Task[] = [];
  for (const [n, title] of [
    '登录页能记住账号',
    '修好图片上传',
    '换一版首页',
  ].entries()) {
    const x = await give(rig, title, `work/${n}`);
    await shown(rig, x);
    commit(x, `f${n}.txt`);
    git(workdir, 'merge', '-q', '--no-edit', `work/${n}`);
    await right(rig, x);
    made.push(x);
  }
  const [login, upload, home] = made as [Task, Task, Task];

  // What riftd says of the job is held back until the test lets it through.
  let held = true;
  const holdBack = (r: CleanJobReply): CleanJobReply =>
    held && r.job
      ? {
          job: {
            ...r.job,
            ended: undefined,
            items: r.job.items.map((i, n) => ({
              ...i,
              why: undefined,
              bytes: undefined,
              state: n === 0 ? 'cleaning' : 'waiting',
            })),
          },
        }
      : r;
  let stops = 0;
  await page.route('**/v1/categories/*/cleanup**', async (route) => {
    const url = route.request().url();
    const sent = route.request().postDataJSON() as CleanRequest | null;
    if (sent?.stop) stops++;
    if (!sent && !url.endsWith('job=1')) return route.continue();
    // The user is told that it began before one of them is cleaned: something is saved there just then.
    if (sent?.background)
      fs.writeFileSync(path.join(upload.workdir, '草稿.md'), '刚想到的');
    const response = await route.fetch();
    const got = (await response.json()) as CleanJobReply;
    await route.fulfill({ json: { ...got, ...holdBack(got) } });
  });

  await page.getByRole('button', { name: '清理', exact: true }).click();
  const box = page.getByRole('dialog', { name: '清理小北派出去的任务' });
  const tick = (t: Task) => rowOf(page, t.title).getByRole('checkbox');
  await expect(tick(login)).toBeChecked();
  await expect(tick(upload)).toBeChecked();
  // What the user takes out stays out, also in the next window.
  await tick(home).uncheck();
  await box.getByRole('button', { name: '取消' }).click();
  await page.getByRole('button', { name: '清理', exact: true }).click();
  await expect(tick(login)).toBeChecked();
  await expect(tick(home)).not.toBeChecked();
  await box.getByRole('button', { name: '清理 2 个' }).click();
  await expect(box).toContainText('正在清理 1 / 2');
  await expect(box).not.toContainText('清好了');
  // The window is held back, riftd is not: it has to be through with both before it hears of the stop.
  await expect
    .poll(async () => {
      const { data } = await riftdCall(
        rig.box.socket,
        'GET',
        '/v1/categories/work/cleanup?job=1',
      );
      return (data as CleanJobReply).job?.ended;
    }, CLEANED)
    .toBe('done');
  await box.getByRole('button', { name: '停下' }).click();
  await expect.poll(() => stops).toBe(1);
  await box.getByRole('button', { name: '关闭' }).last().click();
  await expect(box).toHaveCount(0);

  const going = page.getByRole('button', { name: /正在清理 1 \/ 2/ });
  await expect(going).toBeVisible();
  await going.click();
  await expect(box).toContainText('正在清理 1 / 2');
  await box.getByRole('button', { name: '关闭' }).last().click();
  held = false;
  await expect(going).toHaveCount(0);
  await expect(
    page.getByRole('button', { name: '清理', exact: true }),
  ).toBeVisible();
  const line = page.locator('.note.cleaned');
  await expect(line).toContainText('1 个没清');
  await line.getByRole('button', { name: '看哪几个' }).click();
  await expect(box).toContainText('清了 1 个', CLEANED);
  expect(fs.existsSync(login.workdir)).toBe(false);
  expect(fs.readFileSync(path.join(upload.workdir, '草稿.md'), 'utf8')).toBe(
    '刚想到的',
  );
  expect(fs.existsSync(home.workdir)).toBe(true);
  await expect(tick(upload)).not.toBeChecked();
  await expect(tick(home)).not.toBeChecked();
  await box.getByRole('radio', { name: '清理记录' }).click();
  await expect(box).toContainText('最近一次：');
  await box.getByRole('button', { name: `找回${login.title}` }).click();
  await expect(page.locator('.head .title')).toHaveText(login.title);
  expect(fs.existsSync(login.workdir)).toBe(true);
});
