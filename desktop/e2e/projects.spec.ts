import { expect, type Page, test } from '@playwright/test';
import fs from 'node:fs';
import path from 'node:path';
import { launch, type Rig } from './launch';

let rig: Rig | undefined;
test.afterEach(async () => {
  await rig?.close();
  rig = undefined;
});

async function openProject(page: Page, name: string) {
  await page.getByRole('button', { name: '设置', exact: true }).click();
  await page
    .getByRole('region', { name: '项目', exact: true })
    .getByRole('button', { name: new RegExp(`^${name}`) })
    .click();
  await expect(page.locator('.head .title')).toHaveText('项目设置');
}

async function setScript(page: Page, script: string) {
  await page.getByLabel('初始化脚本').fill(script);
  await page.getByRole('button', { name: '保存' }).click();
  await expect(page.getByText('已保存')).toBeVisible();
}

async function startTask(page: Page, prompt: string) {
  await page.getByRole('button', { name: '新建任务' }).click();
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

  await page.getByRole('button', { name: '新建任务' }).click();
  const picker = page.getByRole('button', { name: '项目', exact: true });
  await expect(picker).toContainText('网站前端');
  await expect(picker).toHaveAttribute('title', rig.workdir);
  await picker.click();
  await expect(
    page.getByRole('listbox', { name: '选择项目' }).getByRole('option'),
  ).toContainText(['网站前端', '添加项目…']);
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

  await page.getByRole('button', { name: '新建任务' }).click();
  const run = page.getByRole('checkbox', { name: '运行初始化脚本' });
  await expect(run).toBeChecked();
  await run.uncheck();
  await page.getByLabel('要做的事').fill('不用脚本');
  await page.getByLabel('要做的事').press('Enter');
  await expect(page.getByText('收到：不用脚本')).toBeVisible();
  await expect(page.getByRole('group', { name: '初始化脚本' })).toHaveCount(0);
  expect(fs.existsSync(path.join(rig.workdir, 'ran-init'))).toBe(false);
});
