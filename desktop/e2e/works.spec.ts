import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { expect, type Page, test } from '@playwright/test';
import {
  launch,
  launchWeb,
  loginWeb,
  openSettings,
  riftdCall,
  taskGroup,
  turnTo,
  type WebRig,
} from './launch';
import type { TodoList, WorkList } from '../../shared/types';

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
const git = (cwd: string, ...args: string[]) =>
  execFileSync(
    'git',
    ['-c', 'user.name=t', '-c', 'user.email=t@example.com', ...args],
    { cwd, stdio: 'pipe' },
  );
const repo = (dir: string) => {
  fs.mkdirSync(dir, { recursive: true });
  fs.writeFileSync(path.join(dir, 'README.md'), 'x\n');
  git(dir, 'init', '-q', '-b', 'main');
  git(dir, 'add', '-A');
  git(dir, 'commit', '-qm', 'init');
};
const ask = async <T>(
  rig: WebRig,
  method: string,
  at: string,
  body?: unknown,
) => (await riftdCall(rig.box.socket, method, at, body)).data as T;
const work = async (rig: WebRig) =>
  (await ask<WorkList>(rig, 'GET', '/v1/works')).works[0];

// begin has 小北 look after two repositories, and make a work of both.
async function begin(rig: WebRig) {
  const { page } = rig;
  // Wide enough for what is beside the conversation to show by itself.
  await page.setViewportSize({ width: 1600, height: 900 });
  repo(rig.workdir);
  const other = path.join(path.dirname(rig.workdir), 'shop-api');
  repo(other);
  await ask(rig, 'POST', '/v1/workdirs', { path: other });
  await ask(rig, 'PUT', '/v1/categories/work', {
    projects: [rig.workdir, fs.realpathSync(other)],
  });
  await loginWeb(page);
  await openSettings(page, '总管');
  await page.getByRole('button', { name: '让小北开始工作' }).click();
  await expect(page.locator('.head .title')).toHaveText('小北');
  // Without a work nothing says anything of them.
  await expect(taskGroup(page, '工作')).toHaveCount(0);
  await say(
    page,
    '[[rift make_work {"title":"会员能买年付","goal":"会员页能买一年","projects":[{"project":"proj","how":"copy"},{"project":"shop-api","how":"copy"}]}]]',
  );
  const card = page.getByRole('region', { name: '工作：会员能买年付' });
  await expect(card).toContainText('会员页能买一年', { timeout: 20_000 });
  await expect(card).toContainText('单独改 worktree');
  return card;
}
const give = (id: string, change: string, title: string, text: string) =>
  `[[rift start_in_work ${JSON.stringify({ work: id, change, title, text })}]]`;

test('a work is made, done by two tasks one after the other, tried once and put away', async () => {
  const rig = await launchWeb();
  close = rig.close;
  const { page } = rig;
  const card = await begin(rig);
  await card.getByRole('button', { name: '打开这个工作' }).click();
  const title = page.locator('.head .title');
  const list = taskGroup(page, '工作');
  const panel = page.getByRole('tabpanel', { name: '这个工作' });
  await expect(title).toHaveText('会员能买年付');
  await expect(list.locator('.item.on')).toContainText('会员能买年付');
  await expect(panel).toContainText('刚建好');

  // The second waits for the first, as both change the same project; what it is called says nothing of an error.
  const { id, places } = await work(rig);
  await say(page, give(id, 'proj', '会员页加上年付', '[[slow 6000]]'));
  const first = panel.getByRole('button', { name: /^会员页加上年付/ });
  await expect(first).toBeVisible({ timeout: 20_000 });
  await say(page, give(id, 'proj', '账单页显示年付', '第二件'));
  const second = panel.getByRole('button', { name: /^账单页显示年付/ });
  await expect(second).toContainText('等上一个', { timeout: 20_000 });
  await expect(panel.getByRole('button', { name: /^proj/ })).toContainText(
    '1 个任务在改，1 个在等',
  );
  // What is done in it is in no list of the boss, and one thing on the board.
  await expect(taskGroup(page, '总管').locator('.boss-under')).toHaveCount(0);
  await expect(list).toContainText('账单页显示年付');

  await expect(panel).toContainText('2 个都做好了', { timeout: 40_000 });
  const todos = await ask<TodoList>(rig, 'GET', '/v1/todos');
  const last = todos.todos.find((t) => t.title === '账单页显示年付')!;
  await say(
    page,
    `[[rift change_todo ${JSON.stringify({ todo_id: last.id, result: '都好了', ready: '打开会员页，买一次年付' })}]]`,
  );
  await expect(panel).toContainText('可以试了', { timeout: 20_000 });
  await expect(panel).toContainText('打开会员页，买一次年付');

  await page.getByRole('button', { name: /^任务板/ }).click();
  await page.getByRole('radio', { name: '卡片' }).click();
  const whole = page.getByRole('region', { name: '等你' }).locator('article');
  await expect(whole).toHaveCount(1);
  await expect(whole).toContainText('会员能买年付');
  await expect(whole).toContainText('做好了，要你亲手试：打开会员页');
  await whole.getByRole('button', { name: '没问题' }).click();
  await expect(whole).toHaveCount(0);
  expect((await work(rig)).ended_at).toBeTruthy();

  // What nobody merged is told of before it is put away, and stays.
  fs.writeFileSync(path.join(places[0].dir, 'new.txt'), 'mine\n');
  await list.locator('.item', { hasText: '会员能买年付' }).click();
  await panel.getByRole('button', { name: '归档', exact: true }).click();
  const dialog = page.getByRole('alertdialog');
  await expect(dialog).toContainText('会留着不删', { timeout: 20_000 });
  await dialog.getByRole('button', { name: '归档，留下没合的' }).click();
  await expect(dialog).toHaveCount(0);
  await expect(list).toHaveCount(0);
  await expect(page.getByText('这个工作已归档，只能查看')).toBeVisible();
  await expect(panel).toContainText('留下的文件夹');
  await expect(panel).toContainText(places[0].dir);
  expect(fs.existsSync(path.join(places[0].dir, 'new.txt'))).toBe(true);
  expect(fs.existsSync(places[1].dir)).toBe(false);

  await page.getByRole('button', { name: /^已归档/ }).click();
  await expect(taskGroup(page, '工作')).toContainText('1 份没清掉');
});

test('a work is renamed, and a task that stands still half way lets the others go first', async () => {
  const rig = await launchWeb();
  close = rig.close;
  const { page } = rig;
  const card = await begin(rig);
  await card.getByRole('button', { name: '打开这个工作' }).click();
  const title = page.locator('.head .title');
  await title.dblclick();
  await page.getByLabel('任务名称').fill('按年买会员');
  await page.getByLabel('任务名称').press('Enter');
  await expect(title).toHaveText('按年买会员');
  expect((await work(rig)).title).toBe('按年买会员');

  const { id } = await work(rig);
  const panel = page.getByRole('tabpanel', { name: '这个工作' });
  await say(page, give(id, 'proj', '先改的', '[[bash rm -rf x]]'));
  await expect(panel).toContainText('1 个等你', { timeout: 20_000 });
  await say(page, give(id, 'proj', '后改的', '后面的'));
  await expect(panel).toContainText('「先改的」停在半路', { timeout: 20_000 });
  const dock = page.getByRole('region', { name: '先改的停在半路' });
  await expect(dock).toContainText('后面有 1 个任务等它');
  await dock.getByRole('button', { name: '让别的先做' }).click();
  await expect(dock).toHaveCount(0, { timeout: 20_000 });
  await panel.getByRole('button', { name: /^后改的/ }).click();
  await expect(page.getByText('收到：后面的')).toBeVisible({
    timeout: 20_000,
  });
  // From a task the work is a click away.
  await page
    .getByRole('button', { name: '按年买会员', exact: true })
    .first()
    .click();
  await expect(title).toHaveText('按年买会员');
  await turnTo(page, '任务');
  await turnTo(page, '总管');
  await expect(taskGroup(page, '工作')).toContainText('后改的');
});

// Only the app can open a folder, and only one that riftd names.
test('the folder of a work is opened from the app, and one that is gone is said to be', async () => {
  const rig = await launch({ setup: repo });
  close = rig.close;
  const { page, socket } = rig;
  await openSettings(page, '总管');
  await page.getByRole('button', { name: '让小北开始工作' }).click();
  await expect(page.locator('.head .title')).toHaveText('小北');
  const made = await riftdCall(socket, 'PUT', '/v1/categories/work', {
    projects: [fs.realpathSync(rig.workdir)],
  });
  expect(made.status).toBe(200);
  await say(
    page,
    '[[rift make_work {"title":"会员能买年付","projects":[{"project":"proj","how":"copy"}]}]]',
  );
  await page
    .getByRole('region', { name: '工作：会员能买年付' })
    .getByRole('button', { name: '打开这个工作' })
    .click({ timeout: 20_000 });
  const panel = page.getByRole('tabpanel', { name: '这个工作' });
  if (!(await panel.isVisible()))
    await page.getByRole('button', { name: /^右侧栏/ }).click();
  await panel.getByRole('button', { name: /^proj/ }).click();
  const open = panel.getByRole('button', { name: '打开文件夹' });
  const list = (await riftdCall(socket, 'GET', '/v1/works')).data as WorkList;
  const { dir } = list.works[0].places[0];
  await expect(panel).toContainText(dir);
  await open.click();
  await expect(open).toBeEnabled();
  await expect(panel.getByRole('alert')).toHaveCount(0);

  fs.renameSync(dir, `${dir}-moved`);
  await open.click();
  await expect(panel.getByRole('alert')).toContainText('目录已经不在了');
});

test('works that could not be read are read again, and why one was not ended stays', async () => {
  const rig = await launchWeb();
  close = rig.close;
  const { page } = rig;
  await begin(rig);
  const list = taskGroup(page, '工作');
  const row = list.locator('.item', { hasText: '会员能买年付' });
  await row.click();
  const panel = page.getByRole('tabpanel', { name: '这个工作' });
  const { id } = await work(rig);
  await say(page, give(id, 'proj', '会员页加上年付', '第一件'));
  await expect(panel).toContainText('都做好了', { timeout: 40_000 });

  // On the web nothing of them is left after that; what is done in them is below the boss meanwhile.
  const works = '**/v1/works';
  await page.route(works, (r) => r.fulfill({ status: 502, body: '{}' }));
  await page.reload();
  await turnTo(page, '总管');
  const bosses = taskGroup(page, '总管');
  // There it goes by what it was asked to do.
  await expect(bosses).toContainText('第一件', { timeout: 20_000 });
  await expect(list).toHaveCount(0);
  await page.unroute(works);
  await expect(row).toBeVisible({ timeout: 30_000 });
  await expect(bosses).not.toContainText('第一件');

  await row.click();
  const { todos } = await ask<TodoList>(rig, 'GET', '/v1/todos');
  const made = todos.find((t) => t.title === '会员页加上年付')!;
  await say(
    page,
    `[[rift change_todo ${JSON.stringify({ todo_id: made.id, result: '好了', ready: '打开会员页' })}]]`,
  );
  const fine = panel.getByRole('button', { name: '没问题' });
  await expect(fine).toBeVisible({ timeout: 20_000 });

  // Somebody else renames it just before, so what the page names is not how it is any more.
  const end = '**/works/*/end';
  await page.route(end, async (r) => {
    const w = await work(rig);
    await ask(rig, 'PATCH', `/v1/works/${id}`, {
      version: w.version,
      title: '按年买会员',
    });
    await r.continue();
  });
  await fine.click();
  const alert = panel.getByRole('alert');
  await expect(alert).toBeVisible();
  await expect(page.locator('.head .title')).toHaveText('按年买会员');
  await expect(alert).toBeVisible();
  await page.unroute(end);
  await fine.click();
  await expect(panel).toContainText('已结束', { timeout: 20_000 });
  await expect(alert).toHaveCount(0);
});
