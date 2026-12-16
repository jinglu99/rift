import { expect, test } from '@playwright/test';
import {
  addProfile,
  launch,
  openNewTask,
  openSettings,
  pick,
  type Rig,
  riftdCall,
} from './launch';

let rig: Rig | undefined;
test.afterEach(async () => {
  await rig?.close();
  rig = undefined;
});

const reply = (rig: Rig, text: string) =>
  rig.page.locator('.say').filter({ hasText: text });

test('add an Agent profile in settings, start a task with it, and change its effort for that task only', async () => {
  rig = await launch();
  const { page } = rig;

  await openSettings(page, 'Agent 配置');
  const section = page.getByRole('region', { name: 'Agent 配置' });
  await section.getByRole('button', { name: '添加配置' }).click();
  const form = page.getByRole('form', { name: '添加配置' });
  await form.getByLabel('名称').fill('深想');
  await form
    .getByLabel('模型', { exact: true })
    .selectOption({ label: 'Claude Opus 4.6' });
  await form
    .getByRole('radiogroup', { name: '默认推理强度' })
    .getByRole('radio', { name: '高', exact: true })
    .click();
  // agy has no effort, so choosing it clears and locks the level.
  await form.getByRole('radio', { name: 'Antigravity' }).click();
  await expect(
    form.getByRole('radio', { name: '默认', exact: true }),
  ).toBeDisabled();
  await form.getByRole('radio', { name: 'Claude Code' }).click();
  await form
    .getByLabel('模型', { exact: true })
    .selectOption({ label: 'Claude Opus 4.6' });
  await form.getByRole('radio', { name: '高', exact: true }).click();
  await form.getByRole('button', { name: '保存' }).click();

  const row = section.locator('[aria-label="Agent 配置 深想"]');
  await expect(row).toContainText('claude-opus-4-6');
  await expect(row).toContainText('推理强度高');

  // The composer's level overrides the profile's for this task.
  await openNewTask(page);
  await pick(page, 'Agent 配置', '深想');
  const picker = page.getByRole('button', { name: 'Agent 配置', exact: true });
  await expect(picker).toHaveText('深想');
  await pick(page, 'Agent 配置', '低');
  await expect(picker).toHaveText('深想 · 低');
  await page.getByLabel('要做的事').fill('[[effort]]');
  await page.getByLabel('要做的事').press('Enter');
  await expect(reply(rig, '推理强度：low')).toBeVisible({ timeout: 20_000 });

  // On the task page the level changes for this conversation; the profile keeps its own.
  await expect(picker).toHaveText('深想 · 低');
  await pick(page, 'Agent 配置', '最高');
  await expect(picker).toHaveText('深想 · 最高');
  await page.getByLabel('消息').fill('[[effort]]');
  await page.getByLabel('消息').press('Enter');
  await expect(reply(rig, '推理强度：max')).toBeVisible({ timeout: 20_000 });
  await openSettings(page, 'Agent 配置');
  await expect(row).toContainText('推理强度高');

  // Deleting asks first, then the profile is gone from every list.
  await row.getByRole('button', { name: '编辑' }).click();
  await page.getByRole('button', { name: '删除配置' }).click();
  await page
    .getByRole('alertdialog', { name: /删除「深想」/ })
    .getByRole('button', { name: '删除' })
    .click();
  await expect(row).toHaveCount(0);
  await openNewTask(page);
  await page.getByRole('button', { name: 'Agent 配置', exact: true }).click();
  await expect(
    page
      .getByRole('menu', { name: 'Agent 配置' })
      .getByRole('menuitemradio', { name: '深想' }),
  ).toHaveCount(0);
});

test('saving over a change made elsewhere says so and shows the newer profile', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  await addProfile(r.socket, { name: '日常' });
  await openSettings(page, 'Agent 配置');
  await page
    .locator('[aria-label="Agent 配置 日常"]')
    .getByRole('button', { name: '编辑' })
    .click();
  const form = page.getByRole('form', { name: '编辑配置' });
  await expect(form.getByLabel('名称')).toHaveValue('日常');

  // Another device renames it while this form is open.
  const list = await riftdCall(
    r.socket,
    'GET',
    '/v1/account/server/agent-profiles',
  );
  const p = (
    list.data as { profiles: { id: string; name: string; revision: number }[] }
  ).profiles.find((x) => x.name === '日常')!;
  const put = await riftdCall(
    r.socket,
    'PUT',
    `/v1/account/server/agent-profiles/${p.id}`,
    {
      name: '别处改的',
      agent: 'claude-code',
      provider_id: '',
      model: '',
      effort: '',
      revision: p.revision,
    },
  );
  expect(put.status).toBe(200);

  await form.getByLabel('名称').fill('我改的');
  await form.getByRole('button', { name: '保存' }).click();
  await expect(form.getByRole('alert')).toContainText('刚在别处改过');
  await expect(form.getByLabel('名称')).toHaveValue('别处改的');
});
