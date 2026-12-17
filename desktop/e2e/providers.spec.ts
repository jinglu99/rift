import { expect, test } from '@playwright/test';
import {
  launch,
  openNewTask,
  openSettings,
  type Rig,
  pick,
  expectPicked,
  startFakeAnthropic,
} from './launch';

let rig: Rig | undefined;
const stops: (() => Promise<void>)[] = [];
test.afterEach(async () => {
  await rig?.close();
  rig = undefined;
  await Promise.all(stops.splice(0).map((s) => s()));
});

const key = 'sk-e2e-secret';

test('add a model provider with fetched models and a test, then run a new task on it', async () => {
  const fake = await startFakeAnthropic(key);
  stops.push(fake.stop);
  const r = await launch();
  rig = r;
  const { page } = r;
  await expect(page.getByText('要做什么？')).toBeVisible();
  // Before any provider exists, a profile can only use the device's own sign-in.
  await openSettings(page, 'Agent 配置');
  await page
    .getByRole('region', { name: 'Agent 配置' })
    .getByRole('button', { name: '添加配置' })
    .click();
  await expect(
    page.getByRole('form', { name: '添加配置' }).getByLabel('额度'),
  ).toHaveText('设备上登录的账号');

  await openSettings(page, '模型供应商');
  const section = page.getByRole('region', { name: '模型供应商' });
  await section.getByRole('button', { name: '添加供应商' }).click();
  // Adding is its own page under 模型供应商.
  await expect(
    page.getByRole('button', { name: '返回模型供应商' }),
  ).toBeVisible();
  const form = page.getByRole('form', { name: '添加供应商' });
  await form.getByLabel('名称').fill('公司网关');
  await form.getByLabel('服务地址').fill('http://gw.example.com');
  await form.getByLabel(/^密钥/).fill(key);
  await form.getByRole('button', { name: '保存' }).click();
  await expect(form.getByText('第三方 API 的地址要用 https://')).toBeVisible();

  // A loopback address may use http; leaving the field fetches the list, and a new provider takes every model.
  await form.getByLabel('服务地址').fill(fake.url);
  await form.getByLabel(/^密钥/).focus();
  await form.getByLabel(/^密钥/).blur();
  const models = form.getByRole('group', { name: '模型列表' });
  for (const id of [
    'claude-sonnet-fake',
    'claude-opus-fake',
    'claude-haiku-fake',
  ])
    await expect(
      models.getByRole('checkbox', { name: id, exact: true }),
    ).toBeChecked();
  await expect(form.getByText('已选 3 / 3')).toBeVisible();
  await models
    .getByRole('checkbox', { name: 'claude-haiku-fake', exact: true })
    .uncheck();
  await form.getByLabel('手动添加模型').fill('my-gateway-model');
  await form.getByLabel('手动添加模型').press('Enter');
  await expect(
    models.getByRole('checkbox', { name: 'my-gateway-model', exact: true }),
  ).toBeChecked();
  await expect(models.getByText('手动添加')).toBeVisible();

  // Testing sends one tiny message with the key in the form.
  await expect(form.getByLabel('测试用的模型')).toHaveValue(
    'claude-sonnet-fake',
  );
  await form.getByRole('button', { name: '测试', exact: true }).click();
  await expect(
    form.getByText(/可用 · claude-sonnet-fake 回复用时/),
  ).toBeVisible();
  await form.getByLabel(/^密钥/).fill('sk-e2e-wrong');
  await form.getByRole('button', { name: '测试', exact: true }).click();
  await expect(form.getByText('密钥被拒绝，请检查密钥')).toBeVisible();
  await expect(form.getByText('密钥被拒绝，没能获取模型列表')).toBeVisible();
  await form.getByLabel(/^密钥/).fill(key);
  await form.getByRole('button', { name: '保存' }).click();

  const saved = section.locator('[aria-label="供应商 公司网关"]');
  const chips = saved.getByLabel('模型');
  await expect(chips).toHaveText(
    /claude-sonnet-fake\s*claude-opus-fake\s*my-gateway-model/,
  );
  await expect(chips).not.toContainText('claude-haiku-fake');
  await expect(saved.getByLabel('desk（本机） 的连接方式')).toContainText(
    '本机直连（默认） · 这台已有密钥',
  );
  // The card tests the first model with the saved key; the result is only shown.
  await saved.getByRole('button', { name: '测试' }).click();
  await expect(saved.getByRole('status')).toContainText(
    'claude-sonnet-fake 可用',
  );

  // The key never comes back to the window, not even when editing; the saved key still lists the models.
  await saved.getByRole('button', { name: '编辑' }).click();
  const edit = page.getByRole('form', { name: '编辑供应商' });
  await expect(page.getByText('编辑 公司网关')).toBeVisible();
  await expect(edit.getByLabel(/^密钥/)).toHaveValue('');
  await expect(
    edit.getByRole('checkbox', { name: 'claude-haiku-fake', exact: true }),
  ).not.toBeChecked();
  await expect(
    edit.getByRole('checkbox', { name: 'claude-opus-fake', exact: true }),
  ).toBeChecked();
  // A changed address may not take the saved key along.
  await edit.getByLabel('服务地址').fill(`${fake.url}/other`);
  await expect(edit.getByText(/改了服务地址，请重新填写密钥/)).toBeVisible();
  await expect(
    edit.getByRole('button', { name: '测试', exact: true }),
  ).toBeDisabled();
  await edit.getByRole('button', { name: '取消' }).click();

  // A profile on the provider is what new tasks pick.
  await openSettings(page, 'Agent 配置');
  await page
    .getByRole('region', { name: 'Agent 配置' })
    .getByRole('button', { name: '添加配置' })
    .click();
  const prof = page.getByRole('form', { name: '添加配置' });
  await prof.getByLabel('名称').fill('网关');
  await prof.getByLabel('额度').selectOption({ label: '公司网关' });
  await prof
    .getByLabel('模型', { exact: true })
    .selectOption('my-gateway-model');
  await prof.getByRole('button', { name: '保存' }).click();
  await expect(page.locator('[aria-label="Agent 配置 网关"]')).toContainText(
    '公司网关',
  );
  await openNewTask(page);
  await pick(page, 'Agent 配置', '网关');

  // Turning it off on this device makes it unavailable for new tasks here.
  await openSettings(page, '模型供应商');
  await saved.getByLabel('desk（本机） 怎么使用').selectOption('off');
  await expect(saved.getByLabel('desk（本机） 的连接方式')).toContainText(
    '不使用',
  );
  await openNewTask(page);
  await page.getByRole('button', { name: 'Agent 配置', exact: true }).click();
  await expect(
    page
      .getByRole('menu', { name: 'Agent 配置' })
      .getByRole('menuitemradio', { name: '网关' }),
  ).toBeDisabled();
  await page.keyboard.press('Escape');
  // A choice that went away is not silently swapped for the device's own sign-in.
  await page.getByLabel('要做的事').fill('不该开始');
  await page.getByLabel('要做的事').press('Enter');
  await expect(page.getByText(/「网关」现在用不了/)).toBeVisible();

  await openSettings(page, '模型供应商');
  await saved.getByLabel('desk（本机） 怎么使用').selectOption('');
  await expect(saved.getByLabel('desk（本机） 的连接方式')).toContainText(
    '本机直连（默认）',
  );

  await openNewTask(page);
  await expect(
    page.getByRole('button', { name: 'Agent 设备', exact: true }),
  ).toHaveCount(0);
  await expectPicked(page, 'Agent 配置', '网关');
  await expect(
    page.getByText('Agent 使用模型供应商「公司网关」'),
  ).toBeVisible();
  await page.getByLabel('要做的事').fill('[[env]]');
  await page.getByLabel('要做的事').press('Enter');
  await expect(
    page.getByText(`环境：ANTHROPIC_BASE_URL=${fake.url}`, { exact: false }),
  ).toBeVisible({ timeout: 20_000 });
  // A provider run never sees the subscription's sign-in.
  await expect(page.getByText(/CLAUDE_CODE_OAUTH_TOKEN=-/)).toBeVisible();

  // Deleting is on the edit page.
  await openSettings(page, '模型供应商');
  await saved.getByRole('button', { name: '编辑' }).click();
  await page.getByRole('button', { name: '删除供应商' }).click();
  await page
    .getByRole('alertdialog', { name: /删除「公司网关」/ })
    .getByRole('button', { name: '删除' })
    .click();
  await expect(
    section.getByRole('button', { name: '添加供应商' }),
  ).toBeVisible();
  await expect(saved).toHaveCount(0);
});

test('a local model without a key lists its models with the placeholder key', async () => {
  const fake = await startFakeAnthropic('rift-local');
  stops.push(fake.stop);
  const r = await launch();
  rig = r;
  const { page } = r;
  await openSettings(page, '模型供应商');
  await page
    .getByRole('region', { name: '模型供应商' })
    .getByRole('button', { name: '添加供应商' })
    .click();
  const form = page.getByRole('form', { name: '添加供应商' });
  await form.getByRole('radio', { name: '本地模型' }).click();
  await expect(form.getByLabel(/^密钥/)).toHaveValue('');
  await form.getByLabel('服务地址').fill(fake.url);
  await form.getByLabel('服务地址').blur();
  await expect(
    form
      .getByRole('group', { name: '模型列表' })
      .getByRole('checkbox', { name: 'claude-opus-fake', exact: true }),
  ).toBeChecked();
  await form.getByRole('button', { name: '测试', exact: true }).click();
  await expect(
    form.getByText(/可用 · claude-sonnet-fake 回复用时/),
  ).toBeVisible();
  await form.getByRole('button', { name: '取消' }).click();
  await expect(
    page
      .getByRole('region', { name: '模型供应商' })
      .locator('[aria-label^="供应商 "]'),
  ).toHaveCount(0);
});
