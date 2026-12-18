import { expect, type Page, test } from '@playwright/test';
import { launch, openNewTask, openSettings, type Rig } from './launch';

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

test('device and project agent startup env test, inherit, override, and opt-out end to end', async () => {
  rig = await launch();
  const { page } = rig;

  // 1. The device page sends startup env to Agent settings, where the device default is configured and tested.
  await openSettings(page, '设备');
  await page.getByRole('button', { name: '打开 desk' }).click();
  const detail = page.getByRole('region', { name: '设备详情' });
  await expect(detail).toContainText(
    '启动环境、技能和 MCP 在 Agent 配置里设置',
  );
  await detail.getByRole('button', { name: '去 Agent 配置' }).click();
  const env = page
    .getByRole('region', { name: 'Agent 配置' })
    .getByRole('region', { name: '启动环境', exact: true });

  const drawer = env.getByRole('region', {
    name: 'Claude Code 默认启动环境',
  });
  await expect(drawer).toBeVisible();
  const secret = 'e2e_super_secret_token';
  await drawer
    .getByLabel('Claude Code 默认启动环境（Shell 脚本）')
    .fill(
      `export E2E_DEV_PROXY=http://u:${secret}@127.0.0.1:7890\nexport E2E_SHARED=from-dev`,
    );

  // Test button shows variable names only, never secret values.
  await drawer.getByRole('button', { name: '测试' }).click();
  const devResult = drawer.getByRole('status', { name: '测试结果' });
  await expect(devResult).toContainText('通过 · 退出码 0');
  await expect(devResult).toContainText('仅显示变量名，不显示值');
  await expect(devResult).toContainText('+ E2E_DEV_PROXY');
  await expect(devResult).toContainText('+ E2E_SHARED');
  await expect(devResult).not.toContainText(secret);

  await drawer.getByRole('button', { name: '保存' }).click();
  await expect(drawer.getByText('已保存')).toBeVisible();

  // 2. Configure project startup env inheriting device default, test chained result, and save.
  await openProject(page, 'proj');
  const proj = page.getByRole('region', { name: '项目设置' });
  await expect(proj).toContainText('将先执行 desk 的设备默认脚本（2 行）');
  await proj
    .getByLabel('Claude Code 项目启动环境')
    .fill('export E2E_SHARED=from-proj');
  await proj.getByRole('button', { name: '测试生效环境' }).click();
  const projResult = proj.getByRole('status', { name: '测试结果' });
  await expect(projResult).toContainText('通过 · 退出码 0');
  await expect(projResult).toContainText('已串联设备默认');
  await expect(projResult).toContainText('+ E2E_DEV_PROXY');
  await expect(projResult).toContainText('+ E2E_SHARED');
  await expect(projResult).not.toContainText(secret);

  await proj.getByRole('button', { name: '保存' }).click();
  await expect(proj.getByText('已保存')).toBeVisible();

  // Agent settings point at the project that sets its own.
  await openSettings(page, 'Agent 配置');
  await expect(
    env.getByRole('button', { name: '1 个项目单独设置了启动环境' }),
  ).toBeVisible();

  // 3. Start a task and verify chained device -> project env reaches fakeclaude.
  await openNewTask(page);
  await page.getByLabel('要做的事').fill('[[env:E2E_DEV_PROXY,E2E_SHARED]]');
  await page.getByLabel('要做的事').press('Enter');
  await expect(
    page.getByText(
      `E2E_DEV_PROXY=http://u:${secret}@127.0.0.1:7890 E2E_SHARED=from-proj`,
    ),
  ).toBeVisible();

  // 4. Turn off inheritance (no_inherit) on project and verify device default is skipped.
  await openProject(page, 'proj');
  const inheritSwitch = proj.getByRole('switch', { name: '继承设备默认' });
  await expect(inheritSwitch).toHaveAttribute('aria-checked', 'true');
  await inheritSwitch.click();
  await expect(inheritSwitch).toHaveAttribute('aria-checked', 'false');
  await expect(proj).toContainText('仅用项目脚本（不继承）');
  await proj.getByRole('button', { name: '保存' }).click();
  await expect(proj.getByText('已保存')).toBeVisible();

  await openNewTask(page);
  await page.getByLabel('要做的事').fill('[[env:E2E_DEV_PROXY,E2E_SHARED]]');
  await page.getByLabel('要做的事').press('Enter');
  await expect(
    page.getByText('E2E_DEV_PROXY=- E2E_SHARED=from-proj'),
  ).toBeVisible();
});
