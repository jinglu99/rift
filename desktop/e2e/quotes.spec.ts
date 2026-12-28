import * as path from 'node:path';
import { expect, type Page, test } from '@playwright/test';
import { launchWeb, loginWeb, riftdCall } from './launch';
import type { Task } from '../../shared/types';

let close: (() => Promise<void>) | undefined;
test.afterEach(async () => {
  await close?.();
  close = undefined;
});

const shots = process.env.RIFT_SHOTS;
const shot = async (page: Page, name: string) => {
  if (shots) await page.screenshot({ path: path.join(shots, `${name}.png`) });
};

test('quotes an answer, a part of it and another conversation, and leads back to each', async () => {
  const rig = await launchWeb();
  close = rig.close;
  const { page } = rig;
  const make = async (prompt: string, n: number) => {
    const r = await riftdCall(rig.box.socket, 'POST', '/v1/tasks', {
      agent: 'claude-code',
      workdir: rig.workdir,
      permission_mode: 'ask',
      prompt,
      client_msg_id: `m${n}`,
    });
    return (r.data as Task).id;
  };
  await make('会员按年收多少？', 1);
  await make('会员页再加一段收费说明', 2);
  await loginWeb(page);

  const row = (title: string) =>
    page.locator('.side-list .item', { hasText: title }).first();
  await row('会员页再加一段收费说明').click();
  const box = page.getByLabel('消息', { exact: true });
  const quote = page.getByRole('button', { name: '引用这次回复' });
  await expect(quote).toBeVisible({ timeout: 20_000 });
  await shot(page, '1-icon');

  // All of an answer, from the line that says when it was.
  await quote.click();
  const strip = page.locator('.composer').getByRole('list', { name: '引用' });
  await expect(strip.getByRole('listitem')).toHaveCount(1);
  await expect(page.getByRole('button', { name: '发送' })).toBeDisabled();

  // A piece of what the user said.
  await page.locator('.me-text').first().dblclick();
  await page.getByRole('button', { name: '引用这段' }).click();
  await expect(strip.getByRole('listitem')).toHaveCount(2);

  // Something from another conversation.
  await page.getByRole('button', { name: '引用', exact: true }).click();
  const picker = page.getByRole('dialog', { name: '引用' });
  await picker.getByRole('button', { name: /会员按年收多少/ }).click();
  await picker.getByRole('checkbox', { name: /^你/ }).check();
  await shot(page, '2-picker');
  await picker.getByRole('button', { name: '引用 1 条' }).click();
  await expect(strip.getByRole('listitem')).toHaveCount(3);
  await expect(strip).toContainText('来自「会员按年收多少？」');
  await quote.click();
  await box.fill('按这几条来');
  await shot(page, '3-composer');
  await box.press('Enter');

  const sent = page.locator('.me', { hasText: '按这几条来' });
  await expect(sent.getByRole('listitem')).toHaveCount(3);
  // The agent repeats what it got: whose words they are, but not where in Rift; the screen shows no tags of its own.
  await expect(sent).not.toContainText('quoted_message');
  const answer = page.locator('.say', { hasText: '收到：按这几条来' });
  await expect(answer).toContainText('chat="会员按年收多少？"');
  await expect(answer).not.toContainText('task=');
  await expect(strip).toHaveCount(0);
  await shot(page, '4-sent');

  // Each leads to where it was said, and back.
  await sent.getByRole('button').first().click();
  await expect(page.locator('.msg-flash')).toBeVisible();
  await shot(page, '5-jump');
  await page.getByRole('button', { name: '回到刚才的位置' }).click();
  await sent.getByRole('button', { name: /来自「会员按年收多少/ }).click();
  await expect(page.locator('.head .title')).toHaveText('会员按年收多少？');
  await shot(page, '6-other');
  await page.getByRole('button', { name: /^回到会员页再加一段/ }).click();
  await expect(page.locator('.head .title')).toHaveText(
    '会员页再加一段收费说明',
  );
});
