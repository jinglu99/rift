import { expect, test } from '@playwright/test';
import {
  launch,
  openNewTask,
  openSettings,
  type Rig,
  setAgentPrefs,
} from './launch';

let rig: Rig | undefined;
test.afterEach(async () => {
  await rig?.close();
  rig = undefined;
});

const reply = (rig: Rig, text: string) =>
  rig.page.locator('.say').filter({ hasText: text });

test('an agent default model, effort and hidden models shape the composer, and a task changes its effort alone', async () => {
  rig = await launch();
  const { page } = rig;

  await openSettings(page, 'Agent 配置');
  const models = page
    .getByRole('region', { name: 'Agent 配置' })
    .getByRole('region', { name: '模型', exact: true });
  await models
    .getByLabel('默认模型')
    .selectOption({ label: 'Claude Opus 4.6' });
  await models
    .getByRole('radiogroup', { name: '默认推理强度' })
    .getByRole('radio', { name: '高', exact: true })
    .click();
  await models.getByRole('checkbox', { name: 'Claude Haiku 4.5' }).uncheck();
  await models.getByRole('button', { name: '保存' }).click();
  await expect(models.getByText('已保存')).toBeVisible();

  // agy has no effort.
  await page
    .getByRole('navigation', { name: 'Agent' })
    .getByRole('button', { name: /Antigravity/ })
    .click();
  await expect(models.getByText('默认推理强度')).toHaveCount(0);

  // A new task starts from the default; a hidden model is left out of the menu.
  await openNewTask(page);
  const picker = page.getByRole('button', {
    name: 'Agent 和模型',
    exact: true,
  });
  await expect(picker).toHaveText('Claude Code · Claude Opus 4.6');
  await picker.click();
  const menu = page.getByRole('menu', { name: 'Agent 和模型' });
  await expect(
    menu.getByRole('menuitemradio', { name: 'Claude Sonnet 4.6' }),
  ).toBeVisible();
  await expect(
    menu.getByRole('menuitemradio', { name: 'Claude Haiku 4.5' }),
  ).toHaveCount(0);
  const effort = menu.getByRole('group', { name: '推理强度' });
  await expect(
    effort.getByRole('menuitemradio', { name: '高', exact: true }),
  ).toHaveAttribute('aria-checked', 'true');
  await effort.getByRole('menuitemradio', { name: '低', exact: true }).click();
  await page.keyboard.press('Escape');
  await page.getByLabel('要做的事').fill('[[effort]]');
  await page.getByLabel('要做的事').press('Enter');
  await expect(reply(rig, '推理强度：low')).toBeVisible({ timeout: 20_000 });

  // On the task page the level changes for this conversation; the agent keeps its own default.
  await picker.click();
  await menu
    .getByRole('group', { name: '推理强度' })
    .getByRole('menuitemradio', { name: '最高', exact: true })
    .click();
  await page.keyboard.press('Escape');
  await page.getByLabel('消息', { exact: true }).fill('[[effort]]');
  await page.getByLabel('消息', { exact: true }).press('Enter');
  await expect(reply(rig, '推理强度：max')).toBeVisible({ timeout: 20_000 });
  await openSettings(page, 'Agent 配置');
  await expect(
    models
      .getByRole('radiogroup', { name: '默认推理强度' })
      .getByRole('radio', { name: '高', exact: true }),
  ).toHaveAttribute('aria-checked', 'true');
});

test('saving over a change made elsewhere says so and shows the newer settings', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  await openSettings(page, 'Agent 配置');
  const models = page
    .getByRole('region', { name: 'Agent 配置' })
    .getByRole('region', { name: '模型', exact: true });
  const select = models.getByLabel('默认模型');
  // It has that value before the settings were read as well, and cannot be changed until then.
  await expect(select).toBeEnabled();
  await expect(select).toHaveValue('\n');

  // Another device saves first while this page is open.
  await setAgentPrefs(r.socket, 'claude-code', {
    default_model: 'claude-opus-4-6',
  });

  await select.selectOption({ label: 'Claude Sonnet 4.6' });
  await models.getByRole('button', { name: '保存' }).click();
  await expect(models.getByRole('alert')).toContainText('刚在别处改过');
  await expect(select).toHaveValue('\nclaude-opus-4-6');
});
