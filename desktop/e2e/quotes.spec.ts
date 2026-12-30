import * as path from 'node:path';
import { expect, type Page, test } from '@playwright/test';
import { launchWeb, loginWeb, openSettings, riftdCall } from './launch';
import type { Event, Task } from '../../shared/types';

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
  await expect(page.getByRole('button', { name: '回到最新' })).toHaveCount(0);

  // Further up, it is what was in sight that they come back to, in the same place, also from another conversation.
  await page.setViewportSize({ width: 1200, height: 420 });
  const feed = page.locator('.feed');
  const top = () => sent.evaluate((el) => el.getBoundingClientRect().top);
  await feed.hover();
  await page.mouse.wheel(0, -120);
  await expect(page.getByRole('button', { name: /^回到最新/ })).toBeVisible();
  await page.waitForTimeout(500);
  const before = await top();
  // A real click would first scroll it into view.
  await sent.getByRole('button').first().dispatchEvent('click');
  await page.getByRole('button', { name: '回到刚才的位置' }).click();
  await expect
    .poll(async () => Math.abs((await top()) - before))
    .toBeLessThan(3);
  await sent
    .getByRole('button', { name: /来自「会员按年收多少/ })
    .dispatchEvent('click');
  await expect(page.locator('.head .title')).toHaveText('会员按年收多少？');
  await shot(page, '6-other');
  await page.getByRole('button', { name: /^回到会员页再加一段/ }).click();
  await expect(page.locator('.head .title')).toHaveText(
    '会员页再加一段收费说明',
  );
  await expect
    .poll(async () => Math.abs((await top()) - before))
    .toBeLessThan(3);
});

test('takes all of another conversation along: short in full, long as an outline with a file', async () => {
  const rig = await launchWeb();
  close = rig.close;
  const { page } = rig;
  let n = 0;
  const call = (path: string, body: unknown) =>
    riftdCall(rig.box.socket, 'POST', path, body);
  const make = async (prompt: string) => {
    const r = await call('/v1/tasks', {
      agent: 'claude-code',
      workdir: rig.workdir,
      permission_mode: 'ask',
      prompt,
      client_msg_id: `w${n++}`,
    });
    return (r.data as Task).id;
  };
  await make('会员怎么收费？');
  await make(`首页改版怎么排？\n\n${'不做轮播，只放一张大图。'.repeat(500)}`);
  const here = await make('写首页');
  await loginWeb(page);
  await page.locator('.side-list .item', { hasText: '写首页' }).first().click();
  await expect(page.getByText('收到：写首页')).toBeVisible({ timeout: 20_000 });

  const picker = page.getByRole('dialog', { name: '引用' });
  const whole = async (title: RegExp) => {
    await page.getByRole('button', { name: '引用', exact: true }).click();
    await picker.getByRole('button', { name: title }).click();
    await picker.getByRole('radio', { name: '整个对话' }).click();
    await expect(picker.getByText(/条消息，/)).toBeVisible();
  };
  await whole(/会员怎么收费/);
  await shot(page, 'w1-short');
  await picker.getByRole('button', { name: '引用整个对话' }).click();
  await whole(/首页改版怎么排/);
  await expect(picker.getByText(/完整原文存成一份文件/)).toBeVisible();
  await shot(page, 'w2-long');
  await picker.getByRole('button', { name: '引用整个对话' }).click();
  await page.getByLabel('消息', { exact: true }).fill('按这两段来');
  await shot(page, 'w3-composer');
  await page.getByRole('button', { name: '发送' }).click();

  const sent = page.locator('.me', { hasText: '按这两段来' });
  await expect(sent).toContainText('2 条消息，全文都带上了');
  await expect(sent).toContainText('先给目录，原文它自己翻看');
  await shot(page, 'w4-sent');
  const r = await riftdCall(
    rig.box.socket,
    'GET',
    `/v1/tasks/${here}/events?since=0&limit=1000`,
  );
  const said = (r.data as Event[]).findLast((e) => e.type === 'user_message')!;
  expect(said.attachments?.map((a) => a.name)).toEqual([
    expect.stringMatching(/^整个对话-首页改版怎么排.*\.md$/),
  ]);
  expect(said.text).toContain('这是目录，不是全文');
});

test('a message goes once however often it is sent, and is kept when it could not go', async () => {
  test.setTimeout(180_000);
  const rig = await launchWeb();
  close = rig.close;
  const { page, box } = rig;
  const make = async (prompt: string, n: number) => {
    await riftdCall(box.socket, 'POST', '/v1/tasks', {
      agent: 'claude-code',
      workdir: rig.workdir,
      permission_mode: 'ask',
      prompt,
      client_msg_id: `o${n}`,
    });
  };
  await make(
    `首页改版怎么排？\n\n${'不做轮播，只放一张大图。'.repeat(500)}`,
    1,
  );
  await make('写首页', 2);
  await loginWeb(page);
  await page.locator('.side-list .item', { hasText: '写首页' }).first().click();
  await expect(page.getByText('收到：写首页')).toBeVisible({ timeout: 20_000 });

  const input = page.getByLabel('消息', { exact: true });
  const composer = page.locator('.composer');
  const strip = composer.getByRole('list', { name: '引用' });
  const alert = composer.getByRole('alert');
  const quoteAll = async () => {
    await page.getByRole('button', { name: '引用', exact: true }).click();
    const picker = page.getByRole('dialog', { name: '引用' });
    await picker.getByRole('button', { name: /首页改版怎么排/ }).click();
    await picker.getByRole('radio', { name: '整个对话' }).click();
    await picker.getByRole('button', { name: '引用整个对话' }).click();
    await expect(strip.getByRole('listitem')).toHaveCount(1);
  };
  const posts: string[] = [];
  page.on('request', (r) => {
    if (r.method() === 'POST')
      posts.push(new URL(r.url()).pathname.split('/').pop()!);
  });
  const posted = (what: string) => posts.filter((p) => p === what).length;

  // The file with all of it takes a while to get there.
  let go = () => {};
  const held = new Promise<void>((r) => (go = r));
  await page.route('**/attachments', async (r) => {
    await held;
    await r.continue();
  });
  await quoteAll();
  await input.fill('按这段来');
  await input.press('Enter');
  await input.press('Enter');
  await expect.poll(() => posted('attachments')).toBeGreaterThan(0);
  await input.press('Enter');
  go();
  await expect(strip).toHaveCount(0);
  await expect(input).toHaveValue('');
  await expect(page.getByText(/^收到：按这段来/)).toBeVisible();
  expect([posted('attachments'), posted('messages')]).toEqual([1, 1]);
  await expect(page.locator('.me', { hasText: '按这段来' })).toHaveCount(1);
  await page.unroute('**/attachments');

  // It could not go: all of it is still there, to be sent again.
  await quoteAll();
  await input.fill('还是按这段');
  await page.route('**/messages', (r) =>
    r.fulfill({ status: 502, json: { error: '设备没有回答' } }),
  );
  await input.press('Enter');
  await expect(alert).toHaveText('设备没有回答');
  await expect(input).toHaveValue('还是按这段');
  await expect(strip.getByRole('listitem')).toHaveCount(1);
  await page.unroute('**/messages');
  await input.press('Enter');
  await expect(strip).toHaveCount(0);
  await expect(page.locator('.me', { hasText: '还是按这段' })).toHaveCount(1);

  // While its device is away it says so instead of trying.
  await box.stop();
  // The page asks for the devices every 15 seconds.
  await expect(
    page.getByRole('status').filter({ hasText: 'box 离线' }),
  ).toBeVisible({ timeout: 60_000 });
  await input.fill('等你上线');
  posts.length = 0;
  await input.press('Enter');
  await expect(alert).toHaveText('连不上任务所在的设备');
  await expect(input).toHaveValue('等你上线');
  expect(posted('messages')).toBe(0);
  await box.restart();
  await expect(alert).toHaveCount(0, { timeout: 60_000 });
  await input.press('Enter');
  await expect(page.locator('.me', { hasText: '等你上线' })).toHaveCount(1);
  await expect(input).toHaveValue('');
});

// begin has 小北 look after the project and give two things away, and tells their ids by their names on the board.
async function withWork(page: Page, socket: string) {
  await openSettings(page, '总管');
  await page.getByRole('button', { name: '展开没有总管的项目' }).click();
  await page.getByRole('button', { name: 'proj归小北' }).click();
  await page.getByRole('button', { name: '让小北开始工作' }).click();
  await expect(page.locator('.head .title')).toHaveText('小北');
  const box = page.getByLabel('消息', { exact: true });
  const ids: Record<string, string> = {};
  for (const [text, title] of [
    ['排查 pay SSR', '付款页改版'],
    ['压缩 hero 图', '首页打开得更快一点'],
  ]) {
    await box.fill(
      `[[rift start_task {"text":"${text}","project":"proj","title":"${title}"}]]`,
    );
    await box.press('Enter');
    await expect(
      page.getByRole('button', { name: `「${title}」这一轮做完了` }),
    ).toBeVisible({ timeout: 20_000 });
    const { data } = await riftdCall(socket, 'GET', '/v1/tasks');
    ids[title] = (data as Task[]).find((t) => t.title === text)!.id;
  }
  await expect(page.getByRole('button', { name: '中断' })).toHaveCount(0);
  return { box, ids };
}

test('has a message to a boss be about a task picked beside it, and leads there', async () => {
  const rig = await launchWeb();
  close = rig.close;
  const { page } = rig;
  await loginWeb(page);
  await page.setViewportSize({ width: 1440, height: 860 });
  const { box, ids } = await withWork(page, rig.box.socket);
  const beside = page.getByRole('complementary', { name: '右侧栏' });
  const strip = page.locator('.composer').getByRole('list', { name: '引用' });
  for (const line of [/^\d 件已完成/, /^刚结束 \d 件/]) {
    const fold = beside.getByRole('button', { name: line });
    if (await fold.count()) await fold.click();
  }
  const pay = beside.getByRole('button', { name: '引用：付款页改版' });
  const home = beside.getByRole('button', { name: '引用：首页打开得更快一点' });

  // What was typed stays, and the user goes on typing; a second click takes it back.
  await box.fill('先上这件');
  await pay.click();
  await expect(strip).toContainText('任务「付款页改版」');
  await expect(strip).not.toContainText('rift-task');
  await expect(pay).toHaveAttribute('aria-pressed', 'true');
  await expect(box).toBeFocused();
  await expect(box).toHaveValue('先上这件');
  await pay.click();
  await expect(strip).toHaveCount(0);
  await pay.click();
  await home.click();
  await expect(strip.getByRole('listitem')).toHaveCount(2);
  await shot(page, '10-work-beside');

  // It is still there when the page comes back.
  await page
    .locator('.side-list .item', { hasText: '排查 pay SSR' })
    .first()
    .click();
  await page.locator('.boss-row .item').first().click();
  await expect(strip.getByRole('listitem')).toHaveCount(2);
  await strip.getByRole('button', { name: '取消引用' }).nth(1).click();
  await expect(home).toHaveAttribute('aria-pressed', 'false');
  await box.press('Enter');

  // The agent is told which it is.
  const answer = page.locator('.say', { hasText: '收到：先上这件' });
  await expect(answer).toContainText('kind="work"');
  await expect(answer).toContainText('付款页改版');
  const events = (await riftdCall(rig.box.socket, 'GET', '/v1/tasks'))
    .data as Task[];
  const boss = events.find((t) => t.role === 'boss')!;
  const said = (
    (await riftdCall(rig.box.socket, 'GET', `/v1/tasks/${boss.id}/events`))
      .data as Event[]
  ).findLast((e) => e.type === 'assistant_text');
  expect(said?.text).toContain(`rift-task:${ids['付款页改版']}`);
  expect(said?.text).not.toContain(' task="');

  // From the message it leads to the task, and back.
  const sent = page.locator('.me', { hasText: '先上这件' });
  await shot(page, '11-work-sent');
  await sent.getByRole('button', { name: /任务「付款页改版」/ }).click();
  await expect(page.locator('.head .title')).toHaveText('排查 pay SSR');
  await page.getByRole('button', { name: /^回到小北的对话/ }).click();
  await expect(sent).toBeVisible();

  // Where the page lies over the conversation, it makes way.
  await page.setViewportSize({ width: 900, height: 800 });
  await page.getByRole('button', { name: /^右侧栏/ }).click();
  for (const line of [/^\d 件已完成/, /^刚结束 \d 件/]) {
    const fold = beside.getByRole('button', { name: line });
    if (await fold.count()) await fold.click();
  }
  await home.click();
  await expect(beside).toHaveCount(0);
  await expect(strip).toContainText('任务「首页打开得更快一点」');
  await expect(box).toBeFocused();

  // Once it is deleted, what was kept of it shows.
  await riftdCall(rig.box.socket, 'DELETE', `/v1/tasks/${ids['付款页改版']}`);
  await expect(page.locator('.side-list')).not.toContainText('排查 pay SSR');
  await sent.getByRole('button', { name: /任务「付款页改版」/ }).click();
  const kept = page.getByRole('dialog', { name: '引用的内容' });
  await expect(kept).toContainText('这个任务已经删除');
  await expect(kept).not.toContainText('rift-task');
});
