import { expect, test } from '@playwright/test';
import { launch, type Rig } from './launch';

let rig: Rig | undefined;
test.afterEach(async () => {
  await rig?.close();
  rig = undefined;
});

async function newTask(rig: Rig, prompt: string, mode = 'ask') {
  const { page } = rig;
  await page.getByRole('button', { name: /^新建任务/ }).click();
  await expect(
    page.getByRole('button', { name: '项目', exact: true }),
  ).toHaveAttribute('title', rig.workdir);
  await page.getByLabel('权限').selectOption(mode);
  await page.getByLabel('要做的事').fill(prompt);
  await page.getByLabel('要做的事').press('Enter');
}

const reply = (rig: Rig, text: string) =>
  expect(rig.page.locator('.say').filter({ hasText: text })).toBeVisible();

test('answers single and multi choice questions even when everything is allowed', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[ask]]', 'all');
  const card = page.getByRole('region', { name: '提问' });
  await expect(card.getByText('Claude 有问题想问你')).toBeVisible();
  await expect(page.getByRole('region', { name: '权限确认' })).toHaveCount(0);
  const db = card.getByRole('group', { name: '用哪种数据库？' });
  const feat = card.getByRole('group', { name: '要哪些功能？' });
  await expect(db.getByText('数据库', { exact: true })).toBeVisible();
  await expect(db.getByText('单文件，适合本机')).toBeVisible();
  const submit = card.getByRole('button', { name: '提交回答' });

  await db.getByRole('radio', { name: /Postgres/ }).click();
  await db.getByRole('radio', { name: /SQLite/ }).click();
  await expect(db.getByRole('radio', { name: /SQLite/ })).toHaveAttribute(
    'aria-checked',
    'true',
  );
  await expect(db.getByRole('radio', { name: /Postgres/ })).toHaveAttribute(
    'aria-checked',
    'false',
  );
  await expect(submit).toBeDisabled();
  await page.keyboard.press('Meta+Enter');
  await expect(card).toBeVisible();

  await feat.getByRole('checkbox', { name: /登录/ }).click();
  await feat.getByRole('checkbox', { name: /导出/ }).click();
  await expect(submit).toBeEnabled();
  await page.keyboard.press('Meta+Enter');
  await expect(card).toHaveCount(0);
  await reply(
    rig,
    '你的回答："用哪种数据库？"="SQLite", "要哪些功能？"="登录, 导出"',
  );

  const step = page.locator('details.tool').filter({ hasText: '提问' });
  await expect(step).toContainText('已回答');
  await step.locator('summary').click();
  await expect(step.locator('.step-qa')).toContainText('登录、导出');
  await expect(step.locator('pre')).toHaveCount(0);
});

test('answers with its own words through 其他', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[ask]]');
  const card = page.getByRole('region', { name: '提问' });
  const db = card.getByRole('group', { name: '用哪种数据库？' });
  const feat = card.getByRole('group', { name: '要哪些功能？' });
  await db.getByRole('radio', { name: /其他/ }).click();
  await feat.getByRole('checkbox', { name: /搜索/ }).click();
  await feat.getByRole('checkbox', { name: /其他/ }).click();
  const submit = card.getByRole('button', { name: '提交回答' });
  await expect(submit).toBeDisabled();
  await card.getByLabel('其他：用哪种数据库？').fill('MySQL');
  await card.getByLabel('其他：要哪些功能？').fill('通知');
  await submit.click();
  await reply(rig, '"用哪种数据库？"="MySQL", "要哪些功能？"="搜索, 通知"');
});

test('skipping the questions lets Claude carry on', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[ask]]');
  const card = page.getByRole('region', { name: '提问' });
  await card.getByRole('button', { name: '跳过' }).click();
  await expect(card).toHaveCount(0);
  await reply(rig, '好的，不问了，我按默认的来');
  await expect(
    page.locator('details.tool').filter({ hasText: '提问' }),
  ).toContainText('已跳过');
});

test('approves a plan with ⌘↵', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[plan]]', 'all');
  const card = page.getByRole('region', { name: '计划审批' });
  await expect(card.getByText('计划已写好，等你确认')).toBeVisible();
  await expect(card.getByRole('heading', { name: '计划' })).toBeVisible();
  await expect(card.locator('code').filter({ hasText: 'users' })).toBeVisible();
  await page.keyboard.press('Meta+Enter');
  await expect(card).toHaveCount(0);
  await reply(rig, '开始按计划做');
  const step = page.locator('details.tool').filter({ hasText: '计划' });
  await expect(step).toContainText('已批准');
  await step.locator('summary').click();
  await expect(step.locator('.step-plan')).toContainText('写登录接口');
});

test('继续完善 sends the typed text as the revision request', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[plan]]');
  const card = page.getByRole('region', { name: '计划审批' });
  await expect(card).toBeVisible();
  await page.getByLabel('消息').fill('加上回滚步骤');
  await card.getByRole('button', { name: '继续完善' }).click();
  await expect(card).toHaveCount(0);
  await reply(rig, '好的，我按你的意见改计划：加上回滚步骤');
  const step = page.locator('details.tool').filter({ hasText: '计划' });
  await expect(step).toContainText('已退回修改');
  await step.locator('summary').click();
  await expect(step.locator('.step-plan')).toContainText(
    '修改意见：加上回滚步骤',
  );
});
