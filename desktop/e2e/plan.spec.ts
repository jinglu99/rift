import { expect, test } from '@playwright/test';
import { launch, type Rig } from './launch';

let rig: Rig | undefined;
test.afterEach(async () => {
  await rig?.close();
  rig = undefined;
});

const reply = (rig: Rig, text: string) =>
  expect(rig.page.locator('.say').filter({ hasText: text })).toBeVisible();

async function newTask(rig: Rig, prompt: string, plan = false) {
  const { page } = rig;
  await page.getByRole('button', { name: /^新建任务/ }).click();
  await expect(
    page.getByRole('button', { name: '项目', exact: true }),
  ).toHaveAttribute('title', rig.workdir);
  await page.getByLabel('权限').selectOption('auto');
  if (plan) await page.getByLabel('先出计划，确认后再动手').check();
  await page.getByLabel('要做的事').fill(prompt);
  await page.getByLabel('要做的事').press('Enter');
}

const planButton = (rig: Rig) =>
  rig.page.getByRole('button', { name: /^(先出计划|计划中)$/ });

test('a plan-first task waits for the plan, then leaves planning', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '加个登录', true);
  const card = page.getByRole('region', { name: '计划审批' });
  await expect(card.getByText('计划已写好，等你确认')).toBeVisible();
  await expect(planButton(rig)).toHaveText('计划中');
  await expect(planButton(rig)).toHaveAttribute('aria-pressed', 'true');
  await page.keyboard.press('Meta+Enter');
  await expect(card).toHaveCount(0);
  await reply(rig, '开始按计划做');
  await expect(planButton(rig)).toHaveText('先出计划');
  await expect(planButton(rig)).toHaveAttribute('aria-pressed', 'false');
});

test('the composer switches planning on and off mid-task', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '你好');
  await reply(rig, '收到：你好');
  await planButton(rig).click();
  await expect(planButton(rig)).toHaveText('计划中');
  await page.getByLabel('消息').fill('加个登录');
  await page.getByLabel('消息').press('Enter');
  const card = page.getByRole('region', { name: '计划审批' });
  await expect(card).toBeVisible();
  await card.getByRole('button', { name: '继续完善' }).click();
  await expect(card).toHaveCount(0);
  await planButton(rig).click();
  await expect(planButton(rig)).toHaveText('先出计划');
  await expect(planButton(rig)).toHaveAttribute('aria-pressed', 'false');
});

test('Claude asking to plan shows its own card', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[enterplan]]');
  const card = page.getByRole('region', { name: '进入计划模式' });
  await expect(card.getByText('Claude 想先出计划')).toBeVisible();
  await card.getByRole('button', { name: /好，先出计划/ }).click();
  await expect(card).toHaveCount(0);
  await reply(rig, '好，我先出计划');
  await expect(planButton(rig)).toHaveText('计划中');
});

test('declining the plan sends the typed text along', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[enterplan]]');
  const card = page.getByRole('region', { name: '进入计划模式' });
  await expect(card).toBeVisible();
  await page.getByLabel('消息').fill('只改 README');
  await card.getByRole('button', { name: '不用，直接做' }).click();
  await expect(card).toHaveCount(0);
  await reply(rig, '好的，不出计划，直接做：只改 README');
  await expect(planButton(rig)).toHaveText('先出计划');
});
