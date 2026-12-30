import { expect, type Page, test } from '@playwright/test';
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import {
  arrange,
  launch,
  openNewTask,
  openProjectMenu,
  openSettings,
  riftdCall,
  type Rig,
  pick,
  expectPicked,
  groups,
  taskGroup,
} from './launch';

let rig: Rig | undefined;
test.afterEach(async () => {
  await rig?.close();
  rig = undefined;
});

async function openProject(page: Page, name: string) {
  await openSettings(page, '项目');
  await page
    .getByRole('region', { name: '项目', exact: true })
    .getByRole('button', { name: new RegExp(`^${name}`) })
    .click();
  await expect(page.getByRole('region', { name: '项目设置' })).toBeVisible();
}

async function setScript(page: Page, script: string) {
  await page.getByLabel('初始化脚本').fill(script);
  await page.getByRole('button', { name: '保存' }).click();
  await expect(page.getByText('已保存')).toBeVisible();
}

async function startTask(page: Page, prompt: string) {
  await openNewTask(page);
  await page.getByLabel('要做的事').fill(prompt);
  await page.getByLabel('要做的事').press('Enter');
}

const tasks = (page: Page) => page.getByRole('navigation', { name: '任务' });

test('a renamed project shows its name in new task and the sidebar, and can go back to the default', async () => {
  rig = await launch();
  const { page } = rig;
  await openProject(page, 'proj');
  await page.getByLabel('名称').fill('网站前端');
  await page.getByRole('button', { name: '保存' }).click();
  await expect(page.getByText('已保存')).toBeVisible();

  await openNewTask(page);
  const picker = page.getByRole('button', { name: '项目', exact: true });
  await expect(picker).toContainText('网站前端');
  await expect(picker).toHaveAttribute('title', rig.workdir);
  await picker.click();
  await expect(
    page.getByRole('listbox', { name: '选择项目' }).getByRole('option'),
  ).toContainText([
    '对话',
    '网站前端',
    '添加项目…',
    '新建项目组…',
    '管理项目…',
  ]);
  await page.getByRole('option', { name: '网站前端' }).click();
  await page.getByLabel('要做的事').fill('你好');
  await page.getByLabel('要做的事').press('Enter');
  await expect(page.getByText('收到：你好')).toBeVisible();

  await expect(taskGroup(page, '网站前端').locator('.sec')).toHaveAttribute(
    'title',
    rig.workdir,
  );

  await openProject(page, '网站前端');
  await page.getByRole('button', { name: '恢复默认' }).click();
  await expect(page.getByText('已保存')).toBeVisible();
  await expect(page.getByLabel('名称')).toHaveValue('');
  await expect(page.locator('.head .title:visible')).toHaveText('proj');
  await page.getByRole('button', { name: '关闭设置' }).click();
  await expect(taskGroup(page, 'proj')).toBeVisible();
});

test('a failing init script stops the task with its output; fixed and rerun, the first message goes to the agent', async () => {
  rig = await launch();
  const { page } = rig;
  await openProject(page, 'proj');
  await setScript(page, 'echo 正在装依赖\nexit 3');

  await startTask(page, '开始干活');
  const init = page.getByRole('group', { name: '初始化脚本' });
  await expect(init).toContainText('初始化脚本失败（退出码 3）');
  await expect(page.getByLabel('初始化脚本输出')).toContainText('正在装依赖');
  await expect(page.getByText('收到：开始干活')).toHaveCount(0);
  const rerun = page.getByRole('button', { name: '重新运行初始化脚本' });
  await expect(rerun).toBeVisible();

  // Before the first message reaches the agent a new one can only be queued.
  await page.getByLabel('消息', { exact: true }).fill('顺便看看');
  await expect(page.getByRole('button', { name: /插话/ })).toHaveCount(0);
  await page.getByLabel('消息', { exact: true }).press('Enter');
  const queue = page.getByRole('region', { name: '排队的消息' });
  await expect(queue).toContainText('顺便看看');
  await expect(queue).toContainText('排队的消息已暂停');

  await openProject(page, 'proj');
  await setScript(page, 'echo 依赖装好了');
  await page.getByRole('button', { name: '关闭设置' }).click();
  await groups(page).getByText('开始干活').click();
  await rerun.click();
  await expect(init).toContainText('已完成');
  await expect(page.getByText('收到：开始干活')).toBeVisible();
  await expect(page.getByText('收到：顺便看看')).toBeVisible();
  await expect(rerun).toHaveCount(0);
  await page.getByText('初始化脚本', { exact: true }).click();
  await expect(page.getByLabel('初始化脚本输出')).toContainText('依赖装好了');
});

test('turning off the init script switch starts the task without running it', async () => {
  rig = await launch();
  const { page } = rig;
  await openProject(page, 'proj');
  await setScript(page, 'touch ran-init');

  await openNewTask(page);
  const run = page.getByRole('checkbox', { name: '运行初始化脚本' });
  await expect(run).toBeChecked();
  await run.uncheck();
  await page.getByLabel('要做的事').fill('不用脚本');
  await page.getByLabel('要做的事').press('Enter');
  await expect(page.getByText('收到：不用脚本')).toBeVisible();
  await expect(page.getByRole('group', { name: '初始化脚本' })).toHaveCount(0);
  expect(fs.existsSync(path.join(rig.workdir, 'ran-init'))).toBe(false);
});

async function addProject(rig: Rig & { socket: string }, name: string) {
  const dir = path.join(path.dirname(rig.workdir), name);
  fs.mkdirSync(dir);
  const real = fs.realpathSync(dir);
  const r = await riftdCall(rig.socket, 'POST', '/v1/workdirs', { path: real });
  expect(r.status).toBe(200);
  return real;
}

test('a project group shows its buttons on hover: new task starts there, the menu opens its settings and works by keyboard', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  const site = await addProject(r, 'site');
  await startTask(page, '在 proj 里');
  await expect(page.getByText('收到：在 proj 里')).toBeVisible();
  await page.getByRole('button', { name: /^新建\s*⌘N/ }).click();
  await page.getByRole('button', { name: '项目', exact: true }).click();
  await page.getByRole('option', { name: 'site' }).click();
  await page.getByLabel('要做的事').fill('在 site 里');
  await page.getByLabel('要做的事').press('Enter');
  await expect(page.getByText('收到：在 site 里')).toBeVisible();

  const dir = taskGroup(page, 'proj');
  const more = dir.getByRole('button', { name: 'proj 的更多操作' });
  const newIn = dir.getByRole('button', { name: '在 proj 中新建任务' });
  await expect(more).toBeHidden();
  await dir.getByRole('button', { name: 'proj', exact: true }).hover();
  await expect(more).toBeVisible();
  await expect(newIn).toBeVisible();

  // By device, a group starts tasks there and has no menu.
  await arrange(page, '按设备');
  const dev = taskGroup(page, '本机');
  await dev.locator('.sec').hover();
  await expect(
    dev.getByRole('button', { name: '在 本机 上新建任务' }),
  ).toBeVisible();
  await expect(dev.getByRole('button', { name: /的更多操作$/ })).toHaveCount(0);
  await arrange(page, '按项目');

  // site was used last, so landing on proj proves the button chose it.
  await dir.getByRole('button', { name: 'proj', exact: true }).hover();
  await newIn.click();
  await expect(page.locator('.head .title:visible')).toHaveText('新建任务');
  const picker = page.getByRole('button', { name: '项目', exact: true });
  await expect(picker).toHaveAttribute('title', r.workdir);
  await expectPicked(page, '执行设备', '本机');
  await page.getByRole('button', { name: /^新建\s*⌘N/ }).click();
  await expect(picker).toHaveAttribute('title', r.workdir);

  await dir.getByRole('button', { name: 'proj', exact: true }).hover();
  await more.click();
  const menu = page.getByRole('menu', { name: 'proj 的操作' });
  await expect(menu.getByRole('menuitem')).toHaveText([
    '项目设置',
    '新建任务',
    '搜索任务',
    '在访达中打开',
    '复制路径',
    '消息免打扰',
    '归档所有任务',
    '隐藏项目',
  ]);
  await expect(menu.getByRole('menuitem', { name: '项目设置' })).toBeFocused();
  await page.keyboard.press('ArrowUp');
  await expect(menu.getByRole('menuitem', { name: '隐藏项目' })).toBeFocused();
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('ArrowDown');
  await expect(menu.getByRole('menuitem', { name: '新建任务' })).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(menu).toHaveCount(0);
  await expect(more).toBeFocused();

  await more.click();
  await expect(menu.getByRole('menuitem', { name: '项目设置' })).toBeFocused();
  await page.keyboard.press('Enter');
  // The project's own page opens in settings, with 项目 picked in the navigation.
  await expect(
    page
      .getByRole('navigation', { name: '设置分类' })
      .getByRole('button', { name: '项目', exact: true }),
  ).toHaveAttribute('aria-current', 'page');
  await expect(page.locator('.head .title:visible')).toHaveText('proj');
  await expect(page.getByRole('region', { name: '项目设置' })).toBeVisible();
  await expect(page.getByLabel('项目路径')).toHaveText(r.workdir);
  expect(site).not.toBe(r.workdir);
});

test('a hidden project leaves the sidebar and comes back from the settings project list', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  await startTask(page, '你好');
  await expect(page.getByText('收到：你好')).toBeVisible();
  const dir = taskGroup(page, 'proj');
  const menu = await openProjectMenu(page, 'proj');
  await menu.getByRole('menuitem', { name: '隐藏项目' }).click();
  await expect(dir).toHaveCount(0);
  await expect(tasks(page).getByText('你好')).toHaveCount(0);

  await openSettings(page, '项目');
  const projects = page.getByRole('region', { name: '项目', exact: true });
  await expect(projects).toContainText('已从左侧栏隐藏');
  await projects.getByRole('button', { name: '取消隐藏 proj' }).click();
  await expect(projects).not.toContainText('已从左侧栏隐藏');
  await page.getByRole('button', { name: '关闭设置' }).click();
  await expect(dir).toBeVisible();
  await expect(groups(page).getByText('你好')).toBeVisible();
});

test('the menu of a project on another device cannot open it in Finder', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  const box = await r.network!.addDevice('box');
  // Not proj, which would be one group with the project of that name here.
  const workdir = path.join(box.home, 'api');
  fs.mkdirSync(workdir);
  const real = fs.realpathSync(workdir);
  expect(
    (await riftdCall(box.socket, 'POST', '/v1/workdirs', { path: real }))
      .status,
  ).toBe(200);
  await openSettings(page, '设备');
  await expect(page.getByRole('region', { name: 'box' })).toContainText(
    '空闲',
    { timeout: 20_000 },
  );
  await openNewTask(page);
  await pick(page, '执行设备', 'box');
  await expect(
    page.getByRole('button', { name: '项目', exact: true }),
  ).toHaveAttribute('title', real);
  await page.getByLabel('要做的事').fill('在 box 上');
  await page.getByLabel('要做的事').press('Enter');
  await expect(page.getByText('收到：在 box 上')).toBeVisible();

  await expect(taskGroup(page, 'api').locator('.devtag')).toHaveText('box');
  await openProjectMenu(page, 'api');
  const finder = page.getByRole('menuitem', { name: /在访达中打开/ });
  await expect(finder).toBeDisabled();
  await expect(finder).toContainText('项目在另一台设备上');
  await expect(page.getByRole('menuitem', { name: '复制路径' })).toBeEnabled();
  await page.getByRole('menuitem', { name: '新建任务' }).click();
  await expectPicked(page, '执行设备', 'box');
  await expect(
    page.getByRole('button', { name: '项目', exact: true }),
  ).toHaveAttribute('title', real);
});

test('removing a project from project settings deletes it from riftd and returns to the project list', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  const extra = await addProject(r, '测试项目');

  await openProject(page, '测试项目');
  await page.getByRole('button', { name: '移除项目' }).click();
  await page.getByRole('button', { name: '确定移除' }).click();

  const projects = page.getByRole('region', { name: '项目', exact: true });
  await expect(projects).toBeVisible();
  await expect(projects.getByRole('button', { name: /^测试项目/ })).toHaveCount(
    0,
  );
  const dirs = await riftdCall(r.socket, 'GET', '/v1/workdirs');
  expect(dirs.status).toBe(200);
  expect(dirs.data).toEqual([r.workdir]);
  expect(dirs.data).not.toContain(extra);
});

test('a project group is made from git addresses, and a new task gets a worktree of the chosen repositories', async () => {
  const git = (cwd: string, ...args: string[]) =>
    execFileSync(
      'git',
      ['-c', 'user.name=e2e', '-c', 'user.email=e2e@example.com', ...args],
      { cwd, env: { ...process.env, GIT_CONFIG_GLOBAL: '/dev/null' } },
    );
  rig = await launch();
  const { page, workdir } = rig;
  const origins = path.join(path.dirname(workdir), 'origins');
  for (const n of ['api', 'web']) {
    const dir = path.join(origins, n);
    fs.mkdirSync(dir, { recursive: true });
    git(dir, 'init', '-q', '-b', 'main');
    git(dir, 'commit', '-q', '--allow-empty', '-m', 'init');
  }
  git(path.join(origins, 'api'), 'branch', 'next');

  await openSettings(page, '项目');
  await page.getByRole('button', { name: '新建项目组…' }).click();
  const dialog = page.getByRole('dialog', { name: /新建项目组/ });
  const create = dialog.getByRole('button', { name: '创建并下载' });
  await expect(create).toBeDisabled();
  await dialog.getByLabel('名称').fill('team');
  await dialog.getByLabel('git 地址').fill('https://me:pw@example.com/a/b');
  await create.click();
  await expect(dialog.getByRole('alert')).toContainText('不要带用户名、密码');
  await dialog
    .getByLabel('git 地址')
    .fill(['api', 'web'].map((n) => `file://${origins}/${n}`).join('\n'));
  await dialog.getByLabel('默认分支').fill('main');
  await create.click();

  const settings = page.getByRole('region', { name: '项目设置' });
  await expect(settings.getByText('已下载')).toHaveCount(2, {
    timeout: 20_000,
  });
  await expect(settings.getByLabel('默认分支')).toHaveValue('main');
  const group = (await settings.getByLabel('项目路径').textContent())!.trim();
  fs.writeFileSync(path.join(group, 'agent.md'), '规范\n');

  await openNewTask(page);
  await page.getByRole('button', { name: '项目', exact: true }).click();
  await page.getByRole('option', { name: /team.*项目组 · 2 个仓库/ }).click();
  const wt = page.getByRole('checkbox', { name: /新建 worktree/ });
  await expect(wt).toBeChecked({ timeout: 10_000 });
  await page.getByLabel('新分支名').fill('rift/team');
  // A branch only one of them has: the other keeps its default.
  await page.getByRole('button', { name: '基于分支：origin/main' }).click();
  await page.getByRole('textbox', { name: '搜索分支' }).fill('next');
  const next = page.getByRole('option', { name: /origin\/next/ });
  await expect(next).toContainText('1 / 2 个仓库有');
  await next.click();
  await page.getByRole('button', { name: '仓库：2 个仓库' }).click();
  const repos = page.getByRole('dialog', { name: /^仓库/ });
  await expect(
    repos.getByRole('button', { name: 'web 基于分支：origin/main' }),
  ).toBeVisible();
  await repos
    .getByRole('button', { name: 'api 基于分支：origin/next' })
    .click();
  await repos.getByRole('textbox', { name: '搜索分支' }).press('Escape');
  await repos.getByRole('textbox', { name: '搜索仓库' }).fill('we');
  await expect(repos.getByRole('checkbox')).toHaveCount(1);
  await repos.getByRole('checkbox', { name: 'web' }).uncheck();
  await page.keyboard.press('Escape');
  await expect(repos).toHaveCount(0);
  await page.getByLabel('要做的事').fill('[[pwd]]');
  await page.getByLabel('要做的事').press('Enter');

  const cwd = page.locator('.feed').getByText(/^cwd: /);
  // All of it: the answer comes in piece by piece.
  await expect(cwd).toHaveText(/rift-team$/, { timeout: 15_000 });
  const dir = (await cwd.textContent())!.slice('cwd: '.length).trim();
  expect(fs.readdirSync(dir).sort()).toEqual(['agent.md', 'api']);
  expect(fs.readFileSync(path.join(dir, 'agent.md'), 'utf8')).toBe('规范\n');
  await page.getByRole('button', { name: '1 个仓库 · rift/team' }).click();
  await expect(
    page.getByRole('menu', { name: /每个仓库现在的分支/ }),
  ).toContainText('api');
  await page.keyboard.press('Escape');

  fs.writeFileSync(path.join(dir, 'api', 'draft.txt'), '草稿\n');
  await taskGroup(page, 'team')
    .locator('.item', { hasText: '[[pwd]]' })
    .click({ button: 'right' });
  await page
    .getByRole('menu', { name: '任务操作' })
    .getByRole('menuitem', { name: '归档' })
    .click();
  const ask = page.getByRole('alertdialog', { name: '归档「[[pwd]]」？' });
  await expect(ask).toContainText(
    '1 个仓库有未提交的改动，删除后找不回：api。',
  );
  await ask.getByRole('checkbox', { name: '同时删除 worktree 目录' }).check();
  await ask.getByRole('button', { name: '归档并删除' }).click();
  await expect.poll(() => fs.existsSync(dir)).toBe(false);
  expect(fs.readFileSync(path.join(group, 'agent.md'), 'utf8')).toBe('规范\n');
});

test("a project group's rules are written in settings, never over what changed meanwhile", async () => {
  const r = (rig = await launch());
  const { page } = r;
  const group = path.join(path.dirname(r.workdir), 'tea-shop');
  for (const n of ['api', 'web'])
    fs.mkdirSync(path.join(group, n, '.git'), { recursive: true });
  const agents = path.join(group, 'AGENTS.md');
  const claude = path.join(group, 'CLAUDE.md');
  expect(
    (await riftdCall(r.socket, 'POST', '/v1/workdirs', { path: group })).status,
  ).toBe(200);
  await openProject(page, 'tea-shop');
  const row = page.getByRole('group', { name: '规范' });
  await expect(row).toContainText('还没有');
  await row.getByRole('button', { name: '写规范' }).click();

  const rules = page.getByRole('region', { name: '项目组的规范' });
  const field = rules.getByLabel('AGENTS.md 的内容');
  const save = rules.getByRole('button', { name: /^保存/ });
  await expect(save).toBeDisabled();
  await field.fill('# 茶水间\n\n- 用中文回复\n');
  await expect(rules.getByText(/会新建 .*tea-shop\/AGENTS\.md/)).toBeVisible();
  await save.click();
  await expect(rules.getByRole('status')).toContainText('已保存');
  expect(fs.readFileSync(agents, 'utf8')).toBe('# 茶水间\n\n- 用中文回复\n');
  expect(fs.existsSync(claude)).toBe(false);

  // Someone else writes it while it is open here.
  fs.writeFileSync(agents, '别人写的\n');
  await field.fill('我写的\n');
  await save.click();
  await expect(rules.getByRole('alert')).toContainText('没有保存');
  await expect(field).toHaveValue('我写的\n');
  await expect(save).toBeDisabled();
  expect(fs.readFileSync(agents, 'utf8')).toBe('别人写的\n');
  await rules.getByRole('button', { name: '重新读取' }).click();
  await expect(field).toHaveValue('别人写的\n');
  const kept = rules.getByRole('group', { name: '你刚才写的，还没保存' });
  await expect(kept).toContainText('我写的');

  // It is still there after leaving the page, and so is what is being typed.
  await field.fill('别人写的\n我也写\n');
  await page.getByRole('button', { name: '返回tea-shop' }).click();
  await expect(row).toContainText('有没保存的改动');
  await row.getByRole('button', { name: '查看和修改' }).click();
  await expect(field).toHaveValue('别人写的\n我也写\n');
  await kept.getByRole('button', { name: '不要了' }).click();
  await save.click();
  await expect(rules.getByRole('status')).toContainText('已保存');
  expect(fs.readFileSync(agents, 'utf8')).toBe('别人写的\n我也写\n');

  await field.fill('');
  await save.click();
  await expect(rules.getByText(/会变成空的/)).toBeVisible();
  expect(fs.readFileSync(agents, 'utf8')).toBe('别人写的\n我也写\n');
  await rules.getByRole('button', { name: '取消' }).click();
  await save.click();
  await rules.getByRole('button', { name: '清空' }).click();
  await expect(rules.getByRole('status')).toContainText('已保存');
  expect(fs.readFileSync(agents, 'utf8')).toBe('');
});

test('two rules files are shown and saved apart, and one that is a link is left alone', async () => {
  const r = (rig = await launch());
  const { page } = r;
  const group = path.join(path.dirname(r.workdir), 'tea-shop');
  for (const n of ['api', 'web'])
    fs.mkdirSync(path.join(group, n, '.git'), { recursive: true });
  const agents = path.join(group, 'AGENTS.md');
  const claude = path.join(group, 'CLAUDE.md');
  fs.writeFileSync(agents, '给 Antigravity\n');
  fs.writeFileSync(claude, 'For Claude\n');
  await riftdCall(r.socket, 'POST', '/v1/workdirs', { path: group });
  const open = async () => {
    await openProject(page, 'tea-shop');
    await page
      .getByRole('group', { name: '规范' })
      .getByRole('button', { name: '查看和修改' })
      .click();
  };
  await open();
  const rules = page.getByRole('region', { name: '项目组的规范' });
  await expect(rules.getByRole('note')).toContainText('各读各的');
  await expect(rules.getByRole('group', { name: 'AGENTS.md' })).toContainText(
    '只有 Antigravity 读',
  );
  await rules.getByLabel('AGENTS.md 的内容').fill('没存的\n');
  await rules.getByLabel('CLAUDE.md 的内容').fill('For Claude only\n');
  await rules.getByRole('button', { name: '保存 CLAUDE.md' }).click();
  await expect(rules.getByRole('status')).toContainText('已保存');
  expect(fs.readFileSync(claude, 'utf8')).toBe('For Claude only\n');
  expect(fs.readFileSync(agents, 'utf8')).toBe('给 Antigravity\n');
  await expect(rules.getByLabel('AGENTS.md 的内容')).toHaveValue('没存的\n');

  // What was typed for a file that cannot be written any more is still there to copy.
  fs.rmSync(agents);
  fs.symlinkSync(path.join(r.workdir, 'elsewhere.md'), agents);
  await rules.getByRole('button', { name: '保存 AGENTS.md' }).click();
  await expect(rules.getByRole('alert')).toContainText('符号链接');
  await expect(rules.getByLabel('AGENTS.md 的内容')).toHaveValue('没存的\n');
  await page.getByRole('button', { name: '返回tea-shop' }).click();
  await page
    .getByRole('group', { name: '规范' })
    .getByRole('button', { name: '查看和修改' })
    .click();
  const linked = rules.getByRole('group', { name: 'AGENTS.md' });
  await expect(linked).toContainText('是符号链接');
  await expect(linked).toContainText('没存的');
  await expect(rules.getByLabel('AGENTS.md 的内容')).toHaveCount(0);
  expect(fs.existsSync(path.join(r.workdir, 'elsewhere.md'))).toBe(false);
});
