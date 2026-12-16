import { expect, test } from '@playwright/test';
import {
  launch,
  openNewTask,
  openSettings,
  type Rig,
  pick,
  expectPicked,
} from './launch';

let rig: Rig | undefined;
test.afterEach(async () => {
  await rig?.close();
  rig = undefined;
});

test('add a model provider in settings, then run a new task on it', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  await expect(page.getByText('要做什么？')).toBeVisible();
  // Before any provider exists, new task offers only the device's own sign-in.
  await expect(
    page.getByRole('button', { name: '额度', exact: true }),
  ).toHaveCount(0);

  await openSettings(page, '模型供应商');
  const section = page.getByRole('region', { name: '模型供应商' });
  await section.getByRole('button', { name: '添加供应商' }).click();
  const form = section.getByRole('form', { name: '添加供应商' });
  await form.getByLabel('名称').fill('公司网关');
  await form.getByLabel('服务地址').fill('http://gw.example.com');
  await form.getByLabel('模型').fill('claude-sonnet\nclaude-opus');
  await form.getByLabel(/^密钥/).fill('sk-e2e-secret');
  await form.getByRole('button', { name: '保存' }).click();
  await expect(form.getByRole('alert')).toHaveText(
    '第三方 API 的地址要用 https://',
  );
  await form.getByLabel('服务地址').fill('https://gw.example.com');
  await form.getByRole('button', { name: '保存' }).click();

  const saved = section.locator('[aria-label="供应商 公司网关"]');
  await expect(saved).toContainText('这台电脑已填写密钥');
  await expect(saved).toContainText('2 个模型');
  await expect(saved.getByLabel('desk（本机） 的连接方式')).toContainText(
    '直接连接（自动）',
  );

  // The key never comes back to the window, not even when editing.
  await saved.getByRole('button', { name: '编辑' }).click();
  const edit = section.getByRole('form', { name: '编辑供应商' });
  await expect(edit.getByLabel(/^密钥/)).toHaveValue('');
  await edit.getByRole('button', { name: '取消' }).click();

  await openNewTask(page);
  await pick(page, '额度', '公司网关');

  // Turning it off on this device makes it unavailable for new tasks here.
  await openSettings(page, '模型供应商');
  await saved.getByLabel('desk（本机） 怎么使用').selectOption('off');
  await expect(saved.getByLabel('desk（本机） 的连接方式')).toContainText(
    '不使用',
  );
  await openNewTask(page);
  await page.getByRole('button', { name: '额度', exact: true }).click();
  await expect(
    page
      .getByRole('menu', { name: '额度' })
      .getByRole('menuitemradio', { name: '公司网关' })
      .last(),
  ).toBeDisabled();
  await page.keyboard.press('Escape');
  // A choice that went away is not silently swapped for the device's own sign-in.
  await page.getByLabel('要做的事').fill('不该开始');
  await page.getByLabel('要做的事').press('Enter');
  await expect(page.getByText(/「公司网关」现在用不了/)).toBeVisible();

  await openSettings(page, '模型供应商');
  await saved.getByLabel('desk（本机） 怎么使用').selectOption('');
  await expect(saved.getByLabel('desk（本机） 的连接方式')).toContainText(
    '直接连接（自动）',
  );

  await openNewTask(page);
  await pick(page, '额度', '公司网关');
  await expect(
    page.getByRole('button', { name: 'Agent 设备', exact: true }),
  ).toHaveCount(0);
  await expectPicked(page, 'Agent 和模型', 'claude-sonnet');
  await pick(page, 'Agent 和模型', 'claude-opus');
  await expect(
    page.getByText('Agent 使用模型供应商「公司网关」'),
  ).toBeVisible();
  await page.getByLabel('要做的事').fill('[[env]]');
  await page.getByLabel('要做的事').press('Enter');
  await expect(
    page.getByText(/环境：ANTHROPIC_BASE_URL=https:\/\/gw\.example\.com/),
  ).toBeVisible({ timeout: 20_000 });
  // A provider run never sees the subscription's sign-in.
  await expect(page.getByText(/CLAUDE_CODE_OAUTH_TOKEN=-/)).toBeVisible();

  await openSettings(page, '模型供应商');
  await saved.getByRole('button', { name: '删除' }).click();
  await page
    .getByRole('alertdialog', { name: /删除「公司网关」/ })
    .getByRole('button', { name: '删除' })
    .click();
  await expect(saved).toHaveCount(0);
});
