import { expect, test } from '@playwright/test';
import {
  addProfile,
  launch,
  openNewTask,
  openSettings,
  type Rig,
  pick,
} from './launch';

let rig: Rig | undefined;
test.afterEach(async () => {
  await rig?.close();
  rig = undefined;
});

const reply = (rig: Rig, text: string) =>
  expect(rig.page.locator('.say').filter({ hasText: text })).toBeVisible();

async function newTask(rig: Rig, prompt: string, plan = false) {
  const { page } = rig;
  await openNewTask(page);
  await expect(
    page.getByRole('button', { name: '项目', exact: true }),
  ).toHaveAttribute('title', rig.workdir);
  await pick(page, '权限模式', '自动');
  if (plan) {
    await togglePlan(rig);
    await expectPlan(rig, true);
  }
  await page.getByLabel('要做的事').fill(prompt);
  await page.getByLabel('要做的事').press('Enter');
}

// Planning lives in the permission menu; each check opens it, reads the switch and closes it again.
const permMenu = (rig: Rig) =>
  rig.page.getByRole('button', { name: '权限模式' });
const planItem = (rig: Rig) =>
  rig.page.getByRole('menuitemcheckbox', { name: /先出计划/ });
async function expectPlan(rig: Rig, on: boolean) {
  await permMenu(rig).click();
  await expect(planItem(rig)).toHaveAttribute('aria-checked', String(on));
  await permMenu(rig).click();
  await expect(planItem(rig)).toHaveCount(0);
}
async function togglePlan(rig: Rig) {
  await permMenu(rig).click();
  await planItem(rig).click();
}

test('a plan-first task waits for the plan, then leaves planning', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '加个登录', true);
  const card = page.getByRole('region', { name: '计划审批' });
  await expect(card.getByText('计划已写好，等你确认')).toBeVisible();
  await expectPlan(rig, true);
  await page.keyboard.press('Meta+Enter');
  await expect(card).toHaveCount(0);
  await reply(rig, '开始按计划做');
  await expectPlan(rig, false);
});

test('an agy task can leave planning from the permission menu', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  await addProfile(r.socket, { agent: 'agy', name: 'Antigravity' });
  await openSettings(page, 'Agent 配置');
  await openNewTask(page);
  await pick(page, 'Agent 配置', 'Antigravity');
  await pick(page, '权限模式', '完全放行');
  await togglePlan(rig);
  await expectPlan(rig, true);
  await page.getByLabel('要做的事').fill('你好');
  await page.getByLabel('要做的事').press('Enter');
  await reply(rig, 'agy收到：你好');
  await expectPlan(rig, true);
  await togglePlan(rig);
  await expectPlan(rig, false);
  await page.getByLabel('消息').fill('[[bash ls]]');
  await page.getByLabel('消息').press('Enter');
  await reply(rig, '执行成功：ls');
});

test('the composer switches planning on and off mid-task', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '你好');
  await reply(rig, '收到：你好');
  await togglePlan(rig);
  await expectPlan(rig, true);
  await page.getByLabel('消息').fill('加个登录');
  await page.getByLabel('消息').press('Enter');
  const card = page.getByRole('region', { name: '计划审批' });
  await expect(card).toBeVisible();
  await card.getByRole('button', { name: '继续完善' }).click();
  await expect(card).toHaveCount(0);
  await togglePlan(rig);
  await expectPlan(rig, false);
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
  await expectPlan(rig, true);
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
  await expectPlan(rig, false);
});
