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
  // A new provider is this device's alone, and cannot be shared at an address of its own.
  const who = saved.getByRole('radiogroup', { name: '谁能用' });
  await expect(who.getByRole('radio', { name: '私有' })).toBeChecked();
  await expect(who.getByRole('radio', { name: '共享' })).toBeDisabled();
  await expect(saved).toContainText(
    '只有 desk（本机）能用；密钥不同步到其他设备 · 这台已有密钥',
  );
  await expect(saved.getByLabel('desk（本机） 怎么使用')).toHaveCount(0);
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

  // Turning it off on this device makes it unavailable for new tasks here. Devices are set one by one under 自定义,
  // which starts from how it was.
  await openSettings(page, '模型供应商');
  await who.getByRole('radio', { name: '自定义' }).click();
  await expect(saved.getByLabel('desk（本机） 怎么使用')).toHaveValue('direct');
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
  await saved.getByLabel('desk（本机） 怎么使用').selectOption('direct');
  await expect(saved.getByLabel('desk（本机） 的连接方式')).toContainText(
    '本机直连',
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

test('a provider is opened to another device, shared, and kept from it again', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  const box = await r.network!.addDevice('box');
  const made = await riftdCall(r.socket, 'POST', '/v1/providers', {
    kind: 'api_anthropic',
    name: '公司网关',
    // Nothing is sent there; a loopback address could not be shared.
    base_url: 'https://gw.example.invalid',
    models: [{ id: 'm1' }],
    api_key: key,
  });
  expect(made.status).toBe(200);
  type Seen = {
    has_key: boolean;
    self: { mode: string; ready: boolean; via_device_id?: string };
  };
  const onBox = async () => {
    const got = await riftdCall(box.socket, 'GET', '/v1/providers');
    const { providers } = got.data as { providers: Seen[] };
    const v = providers[0];
    return `${v?.self.mode} key=${v?.has_key} ready=${v?.self.ready}`;
  };
  expect(await onBox()).toBe('off key=false ready=false');

  await openSettings(page, '模型供应商');
  const card = page.locator('[aria-label="供应商 公司网关"]');
  const who = card.getByRole('radiogroup', { name: '谁能用' });
  const choose = async (name: string) => {
    await who.getByRole('radio', { name }).click();
    await expect(who.getByRole('radio', { name })).toBeChecked();
  };
  await choose('转发');
  await expect(card).toContainText('其他设备经 desk（本机）转发');
  expect(await onBox()).toBe('via key=false ready=true');

  // Switching to 自定义 keeps box going through desk until it is told otherwise.
  await choose('自定义');
  const route = card.getByLabel('box 怎么使用');
  await expect(route.locator('option:checked')).toHaveText(
    '经 desk（本机） 转发',
  );

  await choose('共享');
  await expect(route).toHaveCount(0);
  await expect
    .poll(onBox, { timeout: 20_000 })
    .toBe('direct key=true ready=true');

  // The form has the same choice, and 私有 takes it from box, which keeps the key it got.
  await card.getByRole('button', { name: '编辑' }).click();
  const edit = page.getByRole('form', { name: '编辑供应商' });
  await expect(edit.getByRole('radio', { name: '共享' })).toBeChecked();
  await edit.getByRole('radio', { name: '私有' }).click();
  await edit.getByRole('button', { name: '保存' }).click();
  await expect(who.getByRole('radio', { name: '私有' })).toBeChecked();
  expect(await onBox()).toBe('off key=true ready=false');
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
  await page.getByLabel('消息', { exact: true }).fill('[[apimessage]]');
  await page.getByLabel('消息', { exact: true }).press('Enter');
  await expect(page.locator('.say').last()).toContainText('模型请求：200');
  await expect(page.getByText('收到：换供应商')).toBeVisible();
});

test('local models are not offered, and one from before can still be edited and tested', async () => {
  const fake = await startFakeAnthropic('rift-local');
  stops.push(fake.stop);
  const r = await launch();
  rig = r;
  const { page } = r;
  const made = await riftdCall(r.socket, 'POST', '/v1/providers', {
    kind: 'local_model',
    name: '旧的本地模型',
    base_url: fake.url,
    models: [{ id: 'claude-sonnet-fake' }],
  });
  expect(made.status).toBe(200);
  await openSettings(page, '模型供应商');
  const section = page.getByRole('region', { name: '模型供应商' });
  await section.getByRole('button', { name: '添加供应商' }).click();
  const add = page.getByRole('form', { name: '添加供应商' });
  await expect(add.getByLabel('服务地址')).toBeVisible();
  await expect(add).not.toContainText('本地模型');
  await add.getByRole('button', { name: '取消' }).click();

  // Its models are read, and it is tested, with the placeholder key.
  await section
    .locator('[aria-label="供应商 旧的本地模型"]')
    .getByRole('button', { name: '编辑' })
    .click();
  const form = page.getByRole('form', { name: '编辑供应商' });
  await expect(form.getByLabel('密钥（可不填）')).toHaveValue('');
  await form
    .getByRole('group', { name: '模型列表' })
    .getByRole('checkbox', { name: 'claude-opus-fake', exact: true })
    .check();
  await form.getByRole('button', { name: '测试', exact: true }).click();
  await expect(
    form.getByText(/可用 · claude-sonnet-fake 回复用时/),
  ).toBeVisible();
  await form.getByRole('button', { name: '保存' }).click();
  await expect(
    section.locator('[aria-label="供应商 旧的本地模型"]').getByLabel('模型'),
  ).toContainText('claude-opus-fake');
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

test('a proxy is set for the account of an agent and for a provider, each on its own', async () => {
  const fake = await startFakeAnthropic(key);
  stops.push(fake.stop);
  const r = await launch();
  rig = r;
  const { page } = r;
  await openSettings(page, '模型供应商');
  const claude = page.getByRole('region', { name: 'Claude Code 账号' });
  const line = claude.getByLabel('代理', { exact: true }).first();
  await expect(line).toContainText('跟随启动环境', { timeout: 20_000 });
  await line.getByRole('button', { name: '设置' }).click();
  const form = claude.getByRole('group', { name: '代理设置' });
  await form.getByRole('radio', { name: '用这个代理' }).click();
  await form.getByRole('button', { name: '保存' }).click();
  await expect(form.getByRole('alert')).toHaveText('请填写代理地址');
  // Nobody listens on port 1: the test says it is the proxy, and saving is still possible.
  await form.getByLabel('代理地址').fill('http://me:s3cret@127.0.0.1:1');
  await form.getByRole('button', { name: '测试' }).click();
  await expect(form.getByRole('status')).toHaveText('连不上设置的代理');
  await form.getByRole('button', { name: '保存' }).click();
  await expect(line).toContainText('经 127.0.0.1:1');
  const kept = await riftdCall(r.socket, 'GET', '/v1/device-settings');
  expect((kept.data as { proxies: unknown }).proxies).toEqual({
    'agent:claude-code': {
      mode: 'custom',
      url: 'http://me@127.0.0.1:1',
      has_password: true,
    },
  });
  // Opened again it shows the address without the password, and says there is one.
  await line.getByRole('button', { name: '设置' }).click();
  await expect(form.getByLabel('代理地址')).toHaveValue(
    'http://me@127.0.0.1:1',
  );
  await expect(form).toContainText('密码已保存');
  await form.getByRole('radio', { name: '跟随启动环境' }).click();
  await form.getByRole('button', { name: '保存' }).click();
  await expect(line).toContainText('跟随启动环境');

  // A new provider can have one from the start; this address is the device itself, which no proxy stands before.
  const section = page.getByRole('region', { name: '模型供应商' });
  await section.getByRole('button', { name: '添加供应商' }).click();
  const add = page.getByRole('form', { name: '添加供应商' });
  await add.getByLabel('名称').fill('公司网关');
  await add.getByRole('radio', { name: '用这个代理' }).click();
  await add.getByLabel('代理地址').fill('socks5://127.0.0.1:1');
  await add.getByLabel('服务地址').fill(fake.url);
  await add.getByLabel('密钥', { exact: true }).fill(key);
  await add.getByLabel('密钥', { exact: true }).blur();
  await expect(add.getByText('已选 3 / 3')).toBeVisible();
  await add.getByRole('button', { name: '保存' }).click();
  const card = section.locator('[aria-label="供应商 公司网关"]');
  await expect(card.getByLabel('代理', { exact: true }).first()).toContainText(
    '经 127.0.0.1:1',
  );
});
