import { expect, type Page, test } from '@playwright/test';
import fs from 'node:fs';
import path from 'node:path';
import {
  launch,
  openNewTask,
  openSettings,
  riftdCall,
  type Rig,
  pick,
  expectPicked,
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
  ).toContainText(['对话', '网站前端', '添加项目…', '管理项目…']);
  await page.getByRole('option', { name: '网站前端' }).click();
  await page.getByLabel('要做的事').fill('你好');
  await page.getByLabel('要做的事').press('Enter');
  await expect(page.getByText('收到：你好')).toBeVisible();

  const dir = tasks(page).getByRole('region', { name: rig.workdir });
  await expect(dir.getByRole('button', { name: '网站前端' })).toHaveAttribute(
    'title',
    rig.workdir,
  );

  await openProject(page, '网站前端');
  await page.getByRole('button', { name: '恢复默认' }).click();
  await expect(page.getByText('已保存')).toBeVisible();
  await expect(page.getByLabel('名称')).toHaveValue('');
  await expect(page.locator('.head .title:visible')).toHaveText('proj');
  await page.getByRole('button', { name: '返回任务' }).click();
  await expect(dir.getByRole('button', { name: 'proj' })).toBeVisible();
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
  await page.getByLabel('消息').fill('顺便看看');
  await expect(page.getByRole('button', { name: /插话/ })).toHaveCount(0);
  await page.getByLabel('消息').press('Enter');
  const queue = page.getByRole('region', { name: '排队的消息' });
  await expect(queue).toContainText('顺便看看');
  await expect(queue).toContainText('排队的消息已暂停');

  await openProject(page, 'proj');
  await setScript(page, 'echo 依赖装好了');
  await page.getByRole('button', { name: '返回任务' }).click();
  await tasks(page).getByText('开始干活').click();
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

  const dir = tasks(page).getByRole('region', { name: r.workdir });
  const more = dir.getByRole('button', { name: 'proj 的更多操作' });
  const newIn = dir.getByRole('button', { name: '在 proj 中新建任务' });
  await expect(more).toBeHidden();
  await dir.getByRole('button', { name: 'proj', exact: true }).hover();
  await expect(more).toBeVisible();
  await expect(newIn).toBeVisible();

  const dev = tasks(page).getByRole('region', { name: '本机', exact: true });
  await dev.getByRole('button', { name: '本机', exact: true }).hover();
  await expect(
    dev.getByRole('button', { name: '在 本机 上新建任务' }),
  ).toBeVisible();
  await expect(
    dev.getByRole('button', { name: '本机 的更多操作' }),
  ).toHaveCount(0);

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
  const dir = tasks(page).getByRole('region', { name: r.workdir });
  await dir.getByRole('button', { name: 'proj', exact: true }).hover();
  await dir.getByRole('button', { name: 'proj 的更多操作' }).click();
  await page.getByRole('menuitem', { name: '隐藏项目' }).click();
  await expect(dir).toHaveCount(0);
  await expect(tasks(page).getByText('你好')).toHaveCount(0);

  await openSettings(page, '项目');
  const projects = page.getByRole('region', { name: '项目', exact: true });
  await expect(projects).toContainText('已从左侧栏隐藏');
  await projects.getByRole('button', { name: '取消隐藏 proj' }).click();
  await expect(projects).not.toContainText('已从左侧栏隐藏');
  await page.getByRole('button', { name: '返回任务' }).click();
  await expect(
    dir.getByRole('button', { name: 'proj', exact: true }),
  ).toBeVisible();
  await expect(tasks(page).getByText('你好')).toBeVisible();
});

test('the menu of a project on another device cannot open it in Finder', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  const box = await r.network!.addDevice('box');
  const workdir = path.join(box.home, 'proj');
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

  const dir = tasks(page)
    .getByRole('region', { name: 'box' })
    .getByRole('region', { name: real });
  await dir.getByRole('button', { name: 'proj', exact: true }).hover();
  await dir.getByRole('button', { name: 'proj 的更多操作' }).click();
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
