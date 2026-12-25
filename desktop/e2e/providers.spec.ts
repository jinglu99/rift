import { expect, test } from '@playwright/test';
import {
  groups,
  launch,
  openNewTask,
  openSettings,
  riftdCall,
  type Rig,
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
  // Before any provider exists, the default model can only come from the device's own sign-in.
  await openSettings(page, 'Agent 配置');
  const defaultModel = page
    .getByRole('region', { name: '模型', exact: true })
    .getByLabel('默认模型');
  await expect(defaultModel.locator('optgroup')).toHaveCount(1);
  await expect(defaultModel.locator('optgroup')).toHaveAttribute(
    'label',
    '设备上登录的账号',
  );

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
  await form.getByLabel('密钥', { exact: true }).fill(key);
  await form.getByRole('button', { name: '保存' }).click();
  await expect(form.getByText('第三方 API 的地址要用 https://')).toBeVisible();

  // A loopback address may use http; leaving the field fetches the list, and a new provider takes every model.
  await form.getByLabel('服务地址').fill(fake.url);
  await form.getByLabel('密钥', { exact: true }).focus();
  await form.getByLabel('密钥', { exact: true }).blur();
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
  await form.getByLabel('密钥', { exact: true }).fill('sk-e2e-wrong');
  await form.getByRole('button', { name: '测试', exact: true }).click();
  await expect(form.getByText('密钥被拒绝，请检查密钥')).toBeVisible();
  await expect(form.getByText('密钥被拒绝，没能获取模型列表')).toBeVisible();
  await form.getByLabel('密钥', { exact: true }).fill(key);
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
  await expect(edit.getByLabel('密钥', { exact: true })).toHaveValue('');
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

  // A default model on the provider is what new tasks pick.
  await openSettings(page, 'Agent 配置');
  await defaultModel.selectOption({ label: 'my-gateway-model' });
  await page
    .getByRole('region', { name: '模型', exact: true })
    .getByRole('button', { name: '保存' })
    .click();
  await expect(
    page.getByRole('region', { name: '模型', exact: true }).getByText('已保存'),
  ).toBeVisible();
  const label = 'Claude Code · my-gateway-model · 公司网关';
  const picker = page.getByRole('button', {
    name: 'Agent 和模型',
    exact: true,
  });
  await openNewTask(page);
  await expect(picker).toHaveText(label);

  // Turning it off on this device makes it unavailable for new tasks here.
  await openSettings(page, '模型供应商');
  await saved.getByLabel('desk（本机） 怎么使用').selectOption('off');
  await expect(saved.getByLabel('desk（本机） 的连接方式')).toContainText(
    '不使用',
  );
  await openNewTask(page);
  await picker.click();
  await expect(
    page
      .getByRole('menu', { name: 'Agent 和模型' })
      .getByRole('group', { name: '公司网关', exact: true })
      .getByRole('menuitemradio', { name: 'my-gateway-model' }),
  ).toBeDisabled();
  await page.keyboard.press('Escape');
  // A default that went away is not silently swapped for the device's own sign-in.
  await expect(picker).toHaveText('选一个模型');
  await page.getByLabel('要做的事').fill('不该开始');
  await page.getByLabel('要做的事').press('Enter');
  await expect(page.getByText(`默认的「${label}」也用不了`)).toBeVisible();

  await openSettings(page, '模型供应商');
  await saved.getByLabel('desk（本机） 怎么使用').selectOption('');
  await expect(saved.getByLabel('desk（本机） 的连接方式')).toContainText(
    '本机直连（默认）',
  );

  await openNewTask(page);
  await expect(picker).toHaveText(label);
  await expect(
    page.getByText('Agent 使用模型供应商「公司网关」'),
  ).toBeVisible();
  await page.getByLabel('要做的事').fill('[[env]]');
  await page.getByLabel('要做的事').press('Enter');
  // The agent only knows this device's entry: neither the provider's address nor its key.
  const env = page.locator('.say').last();
  await expect(env).toContainText(
    /环境：ANTHROPIC_BASE_URL=http:\/\/127\.0\.0\.1:\d+/,
    { timeout: 20_000 },
  );
  await expect(env).not.toContainText(fake.url);
  await expect(env).not.toContainText(key);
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

test('a task moves to a model of another provider and keeps its conversation', async () => {
  const [glm, ds] = await Promise.all([
    startFakeAnthropic('sk-glm'),
    startFakeAnthropic('sk-ds'),
  ]);
  stops.push(glm.stop, ds.stop);
  const r = await launch();
  rig = r;
  const { page } = r;
  await expect(page.getByText('要做什么？')).toBeVisible();
  const add = async (
    name: string,
    url: string,
    api_key: string,
    id: string,
  ) => {
    const made = await riftdCall(r.socket, 'POST', '/v1/providers', {
      kind: 'api_anthropic',
      name,
      base_url: url,
      models: [{ id }],
      api_key,
    });
    expect(made.status).toBe(200);
    return (made.data as { provider: { id: string } }).provider.id;
  };
  const from = await add('智谱', glm.url, 'sk-glm', 'claude-sonnet-fake');
  await add('DeepSeek', ds.url, 'sk-ds', 'claude-opus-fake');
  const made = await riftdCall(r.socket, 'POST', '/v1/tasks', {
    workdir: r.workdir,
    agent: 'claude-code',
    permission_mode: 'ask',
    prompt: '换供应商',
    client_msg_id: 'switch1',
    provider_id: from,
    model: 'claude-sonnet-fake',
  });
  expect(made.status).toBe(200);
  // A new window reads the providers made behind its back.
  await page.reload();
  await groups(page).getByText('换供应商').click();
  await expect(page.locator('.say').last()).toContainText('收到：换供应商');

  const picker = page.getByRole('button', { name: 'Agent 和模型' });
  await expect(picker).toContainText('智谱');
  await picker.click();
  await page
    .getByRole('group', { name: 'DeepSeek' })
    .getByRole('menuitemradio', { name: 'claude-opus-fake' })
    .click();
  await expect(picker).toContainText('claude-opus-fake · DeepSeek');
  await page.getByLabel('消息').fill('[[apimessage]]');
  await page.getByLabel('消息').press('Enter');
  await expect(page.locator('.say').last()).toContainText('模型请求：200');
  await expect(page.getByText('收到：换供应商')).toBeVisible();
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
  await expect(form.getByLabel('密钥（可不填）')).toHaveValue('');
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

test('a gateway that takes the key in one header only says so, and works once that is chosen', async () => {
  const fake = await startFakeAnthropic(key, '--one-credential');
  stops.push(fake.stop);
  const r = await launch();
  rig = r;
  const { page } = r;
  await expect(page.getByText('要做什么？')).toBeVisible();
  await openSettings(page, '模型供应商');
  const section = page.getByRole('region', { name: '模型供应商' });
  await section.getByRole('button', { name: '添加供应商' }).click();
  const form = page.getByRole('form', { name: '添加供应商' });
  await form.getByLabel('名称').fill('本地网关');
  await form.getByLabel('服务地址').fill(fake.url);
  await form.getByLabel('密钥', { exact: true }).fill(key);
  await form.getByLabel('密钥', { exact: true }).blur();
  await expect(form.getByRole('alert')).toContainText(
    '请把「密钥发送方式」改成「仅 x-api-key」再试',
  );
  await expect(form.getByRole('alert')).toContainText(
    'conflicting credentials',
  );

  // Choosing reads the models again at once.
  const how = form.getByLabel('密钥发送方式');
  await expect(how).toHaveValue('');
  await how.selectOption('仅 x-api-key');
  await expect(form.getByText('已选 3 / 3')).toBeVisible();
  await form.getByRole('button', { name: '测试', exact: true }).click();
  await expect(
    form.getByText(/可用 · claude-sonnet-fake 回复用时/),
  ).toBeVisible();
  await form.getByRole('button', { name: '保存' }).click();

  // The saved choice is what the card tests with and what editing shows.
  const saved = section.locator('[aria-label="供应商 本地网关"]');
  await saved.getByRole('button', { name: '测试' }).click();
  await expect(saved.getByRole('status')).toContainText(
    'claude-sonnet-fake 可用',
  );
  await saved.getByRole('button', { name: '编辑' }).click();
  await expect(
    page.getByRole('form', { name: '编辑供应商' }).getByLabel('密钥发送方式'),
  ).toHaveValue('x_api_key');
});
