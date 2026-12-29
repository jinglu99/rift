import { expect, type Page, test } from '@playwright/test';
import {
  launch,
  launchWeb,
  loginWeb,
  openNewTask,
  openSettings,
  pick,
  riftdCall,
  type Rig,
} from './launch';

let close: (() => Promise<void>) | undefined;
test.afterEach(async () => {
  await close?.();
  close = undefined;
});

const value = 'e2e-secret-value';

const section = (page: Page) => page.getByRole('region', { name: '环境变量' });

async function addVar(page: Page, name: string, note: string) {
  await openSettings(page, '环境变量');
  await section(page).getByRole('button', { name: '添加变量' }).click();
  const form = page.getByRole('form', { name: '添加变量' });
  await form.getByLabel('名字').fill(name);
  await form.getByLabel('说明').fill(note);
  await form.getByLabel('值', { exact: true }).fill(value);
  await form.getByRole('button', { name: '保存' }).click();
}

async function newTask(rig: Rig, prompt: string, mode = '每次询问') {
  const { page } = rig;
  await openNewTask(page);
  await expect(
    page.getByRole('button', { name: '项目', exact: true }),
  ).toHaveAttribute('title', rig.workdir);
  await pick(page, '权限模式', mode);
  await page.getByLabel('要做的事').fill(prompt);
  await page.getByLabel('要做的事').press('Enter');
}

test('manage variables in settings without ever seeing a saved value again', async () => {
  const rig = await launch();
  close = rig.close;
  const { page } = rig;
  await openSettings(page, '环境变量');
  await expect(section(page).getByText('还没有环境变量')).toBeVisible();

  await section(page).getByRole('button', { name: '添加变量' }).click();
  const form = page.getByRole('form', { name: '添加变量' });
  await expect(form.getByRole('checkbox', { name: /desk/ })).toBeChecked();
  await form.getByLabel('名字').fill('PATH');
  await form.getByLabel('值', { exact: true }).fill('short');
  await expect(form.getByText('不会在命令输出里自动打码')).toBeVisible();
  await form.getByRole('button', { name: '保存' }).click();
  await expect(form.getByRole('alert')).toContainText('PATH 是系统要用的名字');
  await form.getByRole('button', { name: '取消' }).click();

  await addVar(page, 'ACME_APP_KEY', '查数用');
  const row = section(page).getByRole('group', { name: 'ACME_APP_KEY' });
  await expect(row).toContainText('查数用');
  await expect(row).toContainText('desk（本机）');
  await expect(row).not.toContainText('送达');

  // The same name again is refused, and what was typed stays.
  await addVar(page, 'acme_app_key', 'x');
  await expect(
    page.getByRole('form', { name: '添加变量' }).getByRole('alert'),
  ).toContainText('已经有叫');

  // Editing the note leaves the value alone and does not show it.
  await openSettings(page, '环境变量');
  await row.getByRole('button', { name: '编辑' }).click();
  const edit = page.getByRole('form', { name: '编辑变量' });
  await expect(edit.getByLabel('值', { exact: true })).toHaveValue('');
  await edit.getByLabel('说明').fill('查昨天的数');
  await edit.getByRole('button', { name: '保存' }).click();
  await expect(row).toContainText('查昨天的数');
  expect(await page.content()).not.toContain(value);

  // Logging out would lose it, and says so.
  await openSettings(page, '账号');
  await page.getByRole('button', { name: '退出登录' }).click();
  const leave = page.getByRole('alertdialog', { name: '删除并退出' });
  await expect(leave).toContainText('有 1 个环境变量的值只存在这台电脑上');
  await leave.getByRole('button', { name: '取消' }).click();

  await openSettings(page, '环境变量');
  await row.getByRole('button', { name: '删除' }).click();
  await page
    .getByRole('alertdialog')
    .getByRole('button', { name: '删除' })
    .click();
  await expect(section(page).getByText('还没有环境变量')).toBeVisible();
});

test('a command uses an approved variable, and its output never shows the value', async () => {
  const rig = await launch();
  close = rig.close;
  const { page } = rig;
  await addVar(page, 'ACME_APP_KEY', '查数用');
  await expect(section(page).getByText('查数用')).toBeVisible();
  await newTask(
    rig,
    `[[run rift-env ACME_APP_KEY -- sh -c 'echo got $ACME_APP_KEY']]`,
  );
  const card = page.getByRole('region', { name: '权限确认' });
  await expect(card).toContainText('会用到这些环境变量');
  await expect(card).toContainText('查数用');
  await card.getByRole('button', { name: /^批准/ }).click();
  // A step opened before its turn is over folds again.
  await expect(page.locator('.turn-end')).toHaveCount(1);
  await page.getByText(/^运行 rift-env/).click();
  await expect(page.getByText('got [ACME_APP_KEY]')).toBeVisible();
  expect(await page.content()).not.toContain(value);

  // The agent saves a credential it found; the card says where it goes.
  await page
    .getByLabel('消息', { exact: true })
    .fill('[[run echo found-credential | rift-env --set FOUND]]');
  await page.getByLabel('消息', { exact: true }).press('Enter');
  await expect(card).toContainText('会把结果保存成环境变量');
  await expect(card).toContainText('新变量，只保存在这台设备');
  await expect(card.getByText('总是允许')).toHaveCount(0);
  await card.getByRole('button', { name: /^批准/ }).click();
  await expect(card).toHaveCount(0);
  // Before the command is done it is not saved, and the page looks again only every five seconds.
  await expect(page.locator('.turn-end')).toHaveCount(2);
  await openSettings(page, '环境变量');
  await expect(
    section(page).getByRole('group', { name: 'FOUND' }),
  ).toBeVisible();
});

test('the agent asks for a variable and goes on once it is typed in, also on another device', async () => {
  const rig = await launch();
  close = rig.close;
  const { page } = rig;
  // Full access still stops here: nobody else has the value.
  await newTask(rig, '[[request_env BLOG_KEY 部署博客]]', '完全放行');
  const card = page.getByRole('region', { name: '申请环境变量' });
  await expect(card).toContainText('BLOG_KEY');
  await expect(card).toContainText('部署博客');
  await card.getByRole('button', { name: '保存并继续' }).click();
  await expect(card.getByRole('alert')).toHaveText('请填写值');
  await card.getByLabel('值', { exact: true }).fill(value);
  await card.getByRole('button', { name: '保存并继续' }).click();
  await expect(card).toHaveCount(0);
  await expect(page.locator('.say').getByText('申请完了')).toBeVisible();
  expect(await page.content()).not.toContain(value);

  // The task runs on box, the value is typed in here: it goes there before the task goes on.
  const box = await rig.network!.addDevice('box');
  const task = async () => {
    const { data } = await riftdCall(rig.socket, 'GET', '/v1/devices');
    const d = (data as { info: { name: string; device_id: string } }[]).find(
      (x) => x.info.name === 'box',
    );
    return d?.info.device_id ?? '';
  };
  await expect.poll(task, { timeout: 20_000 }).not.toBe('');
  const { data, status } = await riftdCall(box.socket, 'POST', '/v1/tasks', {
    chat: true,
    agent: 'claude-code',
    permission_mode: 'ask',
    prompt: '[[request_env BOX_KEY 在 box 上用]]',
    client_msg_id: 'box-1',
  });
  expect(status, JSON.stringify(data)).toBeLessThan(300);
  await page.getByText('[[request_env BOX_KEY').first().click();
  await expect(card).toContainText('BOX_KEY');
  await expect(card.getByRole('checkbox', { name: /box/ })).toBeChecked();
  await card.getByLabel('值', { exact: true }).fill(value);
  await card.getByRole('button', { name: '保存并继续' }).click();
  await expect(card).toHaveCount(0, { timeout: 25_000 });
  const onBox = await riftdCall(box.socket, 'GET', '/v1/env-vars');
  expect(
    (
      onBox.data as { vars: { var: { name: string }; has_value: boolean }[] }
    ).vars.find((v) => v.var.name === 'BOX_KEY')?.has_value,
  ).toBe(true);
});

test('a plain variable is seen, edited and on every device, and the agent just has it', async () => {
  const rig = await launch();
  close = rig.close;
  const { page } = rig;
  const box = await rig.network!.addDevice('box');
  await openSettings(page, '环境变量');
  await section(page).getByRole('button', { name: '添加变量' }).click();
  const form = page.getByRole('form', { name: '添加变量' });
  await expect(form.getByRole('radio', { name: '秘密' })).toBeChecked();
  await form.getByRole('radio', { name: '普通' }).click();
  await expect(form.getByRole('checkbox')).toHaveCount(0);

  // Something like a password is asked about first, and nothing is saved until the user has decided.
  await form.getByLabel('名字').fill('DB_PASSWORD');
  await form.getByLabel('值', { exact: true }).fill('hunter2-hunter2');
  await form.getByRole('button', { name: '保存' }).click();
  const doubt = page.getByRole('alertdialog', { name: '像是密码或密钥' });
  await doubt.getByRole('button', { name: '改为秘密' }).click();
  await expect(form.getByRole('radio', { name: '秘密' })).toBeChecked();
  await expect(form.getByRole('checkbox', { name: /desk/ })).toBeChecked();
  await form.getByRole('radio', { name: '普通' }).click();
  await form.getByLabel('名字').fill('DB_HOST');
  await form.getByLabel('值', { exact: true }).fill('db.test.example.com');
  await form.getByRole('button', { name: '保存' }).click();

  const plain = section(page).getByRole('group', { name: '普通' });
  const row = section(page).getByRole('group', { name: 'DB_HOST' });
  await expect(plain.getByText('db.test.example.com')).toBeVisible();
  const onBox = async () => {
    const { data } = await riftdCall(box.socket, 'GET', '/v1/env-vars');
    return (
      data as { vars?: { var: { name: string }; value?: string }[] }
    ).vars?.find((v) => v.var.name === 'DB_HOST')?.value;
  };
  await expect.poll(onBox, { timeout: 30_000 }).toBe('db.test.example.com');
  // box reports the value just after taking it, and the page asks again every 5 s: it may see that only the second time.
  await expect(row).toContainText('所有设备', { timeout: 15_000 });

  await row.getByRole('button', { name: '编辑' }).click();
  const edit = page.getByRole('form', { name: '编辑变量' });
  const field = edit.getByLabel('值', { exact: true });
  await expect(field).toHaveValue('db.test.example.com');
  await field.fill('db2.test.example.com');
  await edit.getByRole('button', { name: '保存' }).click();
  await expect.poll(onBox, { timeout: 30_000 }).toBe('db2.test.example.com');

  await newTask(rig, '[[env:DB_HOST]]');
  await expect(
    page.locator('.say').getByText('DB_HOST=db2.test.example.com'),
  ).toBeVisible();
  await expect(page.getByRole('region', { name: '权限确认' })).toHaveCount(0);

  // Made a secret it keeps its value, which is then neither shown nor on the device that was not picked.
  await openSettings(page, '环境变量');
  await row.getByRole('button', { name: '编辑' }).click();
  await edit.getByRole('radio', { name: '秘密' }).click();
  await edit.getByRole('button', { name: '保存' }).click();
  await expect(
    section(page)
      .getByRole('group', { name: '秘密' })
      .getByRole('group', { name: 'DB_HOST' }),
  ).toBeVisible();
  await expect(section(page).getByText('db2.test.example.com')).toHaveCount(0);
  await expect.poll(onBox, { timeout: 30_000 }).toBeUndefined();

  // The other way takes the value anew.
  await row.getByRole('button', { name: '编辑' }).click();
  await edit.getByRole('radio', { name: '普通' }).click();
  await expect(edit.getByLabel('值', { exact: true })).toHaveValue('');
  await edit.getByRole('button', { name: '保存' }).click();
  await expect(edit.getByRole('alert')).toHaveText('请填写值');
  // Told that it looks like a credential, the user may still have it plain.
  await edit.getByLabel('名字').fill('DEMO_TOKEN');
  await edit.getByLabel('值', { exact: true }).fill('public-demo-token-1');
  await edit.getByRole('button', { name: '保存' }).click();
  await doubt.getByRole('button', { name: '仍然存为普通' }).click();
  await expect(plain.getByRole('group', { name: 'DEMO_TOKEN' })).toContainText(
    'public-demo-token-1',
  );
  await expect(row).toHaveCount(0);
});

test('the web app shows the variables and changes nothing', async () => {
  const rig = await launchWeb();
  close = rig.close;
  const { page } = rig;
  const { status } = await riftdCall(rig.box.socket, 'POST', '/v1/env-vars', {
    name: 'TOKEN',
    note: '查数用',
    value,
    device_ids: [],
    revision: 0,
  });
  expect(status).toBe(200);
  const plain = await riftdCall(rig.box.socket, 'POST', '/v1/env-vars', {
    name: 'DB_HOST',
    kind: 'plain',
    value: 'db.test.example.com',
    device_ids: [],
    revision: 0,
  });
  expect(plain.status).toBe(200);
  await loginWeb(page);
  await openSettings(page, '环境变量');
  await expect(section(page).getByText('db.test.example.com')).toBeVisible({
    timeout: 20_000,
  });
  const row = section(page).getByRole('group', { name: 'TOKEN' });
  await expect(row).toContainText('查数用', { timeout: 20_000 });
  await expect(row).toContainText('box');
  await expect(section(page)).toContainText('网页版只能查看');
  await expect(row.getByRole('button')).toHaveCount(0);
  await expect(
    section(page).getByRole('button', { name: '添加变量' }),
  ).toHaveCount(0);
});
