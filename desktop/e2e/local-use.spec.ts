import { expect, test } from '@playwright/test';
import {
  admin,
  groups,
  launch,
  openNewTask,
  openSettings,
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

const key = 'sk-e2e-local';

test('use this computer without logging in, then log in and add its provider to the account', async () => {
  const fake = await startFakeAnthropic(key);
  stops.push(fake.stop);
  const r = await launch({ loggedIn: false });
  rig = r;
  const { page } = r;
  const form = page.getByRole('form', { name: '登录' });
  await form.getByRole('button', { name: '先在这台电脑上使用' }).click();
  await expect(page.getByText('要做什么？')).toBeVisible();
  // The choice holds for the next start.
  await page.reload();
  await expect(page.getByText('要做什么？')).toBeVisible();
  await expect(form).toHaveCount(0);

  // What needs an account says so instead of failing.
  await openSettings(page, '设备');
  await expect(
    page.getByRole('button', { name: /desk/ }).first(),
  ).toBeVisible();
  await expect(page.getByRole('button', { name: '添加服务器' })).toHaveCount(0);
  await expect(page.getByRole('alert')).toHaveCount(0);
  await openSettings(page, '环境变量');
  await expect(page.getByText('登录后可用')).toBeVisible();
  await expect(page.getByRole('alert')).toHaveCount(0);

  await openSettings(page, '模型供应商');
  const section = page.getByRole('region', { name: '模型供应商' });
  await expect(section).toContainText('供应商和密钥只保存在这台电脑上');
  await section.getByRole('button', { name: '添加供应商' }).click();
  const add = page.getByRole('form', { name: '添加供应商' });
  await add.getByLabel('名称').fill('公司网关');
  await add.getByLabel('服务地址').fill(fake.url);
  await add.getByLabel('密钥', { exact: true }).fill(key);
  await add.getByLabel('密钥', { exact: true }).blur();
  await expect(add.getByText('已选 3 / 3')).toBeVisible();
  await add.getByRole('button', { name: '保存' }).click();
  const card = section.locator('[aria-label="供应商 公司网关"]');
  await expect(card).toContainText('这台已有密钥');

  await openSettings(page, 'Agent 配置');
  const model = page.getByRole('region', { name: '模型', exact: true });
  await expect(model).toContainText('只保存在这台电脑上');
  await model
    .getByLabel('默认模型')
    .selectOption({ label: 'claude-sonnet-fake' });
  await model.getByRole('button', { name: '保存' }).click();
  await expect(model.getByText('已保存')).toBeVisible();

  const label = 'Claude Code · claude-sonnet-fake · 公司网关';
  const picker = page.getByRole('button', {
    name: 'Agent 和模型',
    exact: true,
  });
  await openNewTask(page);
  await expect(picker).toHaveText(label);
  await page.getByLabel('要做的事').fill('[[apimessage]]');
  await page.getByLabel('要做的事').press('Enter');
  await expect(page.getByText(/模型请求：200/)).toBeVisible();

  // Going to log in can be taken back.
  await openSettings(page, '账号');
  const signIn = page
    .getByRole('region', { name: '账号' })
    .getByRole('button', { name: '登录' });
  await signIn.click();
  await form.getByRole('button', { name: '先在这台电脑上使用' }).click();
  await signIn.click();
  await form.getByLabel('服务端地址').fill(r.network!.url);
  await form.getByLabel('登录名').fill(admin.login);
  await form.getByLabel('密码').fill(admin.password);
  await form.getByRole('button', { name: '登录', exact: true }).click();

  // Left out at first, it is still offered with the providers.
  const ask = page.getByRole('alertdialog', {
    name: '把这台电脑上的设置加入账号？',
  });
  await expect(ask).toContainText(
    '模型供应商「公司网关」和 Claude Code 的模型设置',
  );
  await ask.getByRole('button', { name: '先不加' }).click();
  await expect(ask).toHaveCount(0);
  await openSettings(page, '模型供应商');
  await expect(card).toHaveCount(0);
  const left = section.getByRole('group', { name: '没有加入账号的设置' });
  await left.getByRole('button', { name: '加入账号' }).click();
  await expect(card).toContainText('这台已有密钥');
  await expect(left).toHaveCount(0);

  // The task from before is there, and new ones start on the model that came along.
  await openNewTask(page);
  await expect(picker).toHaveText(label);
  await expect(groups(page).getByText('[[apimessage]]').first()).toBeVisible();

  // Logging out leads back to the login page, not past it.
  await openSettings(page, '账号');
  const acct = page.getByRole('region', { name: '账号' });
  await acct.getByRole('button', { name: '退出登录' }).click();
  await acct
    .getByRole('alertdialog', { name: '退出登录' })
    .getByRole('button', { name: '退出登录' })
    .click();
  await expect(form).toBeVisible();
});
