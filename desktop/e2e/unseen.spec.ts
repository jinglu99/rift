import { expect, type Page, test } from '@playwright/test';
import {
  launchWeb,
  loginWeb,
  openNewTask,
  openSettings,
  pick,
  riftdCall,
  taskGroup,
  type WebRig,
} from './launch';

let rig: WebRig | undefined;
test.afterEach(async () => {
  await rig?.close();
  rig = undefined;
});

const feedOf = (page: Page) => {
  const feed = page.locator('.feed');
  return {
    feed,
    gap: () =>
      feed.evaluate((el) => el.scrollHeight - el.scrollTop - el.clientHeight),
    top: () => feed.evaluate((el) => el.scrollTop),
    height: () => feed.evaluate((el) => el.scrollHeight),
    // How far below the top of the feed a text starts.
    below: async (text: string) => {
      const box = await feed.getByText(text, { exact: true }).boundingBox();
      return box!.y - (await feed.boundingBox())!.y;
    },
    latest: page.getByRole('button', { name: '回到最新' }),
  };
};

// from is what a test does with one task and sees of it.
function from(page: Page, box: WebRig['box'], id: string) {
  let n = 0;
  const post = async (what: string, body: unknown) => {
    const at = `/v1/tasks/${id}/${what}`;
    const r = await riftdCall(box.socket, 'POST', at, body);
    expect(r.status).toBeLessThan(300);
  };
  // say is the user writing to it from somewhere else.
  const say = (text: string) =>
    post('messages', { text, client_msg_id: `m${n++}` });
  const ends = () =>
    expect
      .poll(async () => {
        const r = await riftdCall(box.socket, 'GET', '/v1/tasks');
        return (r.data as { status: string }[])[0].status;
      })
      .toMatch(/idle|interrupted/);
  return {
    leave: () => openNewTask(page),
    say,
    ends,
    // talk has it answer more than fits on the screen.
    talk: async () => {
      await say('[[stream]]');
      await page.waitForTimeout(500);
      await post('interrupt', {});
      await ends();
    },
    ...feedOf(page),
  };
}

// start signs in and has one task the user has read to its end, and then left for the new-task page.
async function start(mode?: string) {
  rig = await launchWeb();
  const { page, box } = rig;
  await loginWeb(page);
  await openNewTask(page);
  await expect(
    page.getByRole('button', { name: '项目', exact: true }),
  ).toHaveAttribute('title', rig.workdir, { timeout: 20_000 });
  if (mode) await pick(page, '权限模式', mode);
  await page.getByLabel('要做的事').fill('第一句');
  await page.getByLabel('要做的事').press('Enter');
  await expect(page.getByText('收到：第一句')).toBeVisible();
  const row = taskGroup(page, 'proj').getByText('第一句');
  await expect(taskGroup(page, 'proj').locator('.ic.done')).toHaveCount(1);
  const list = await riftdCall(box.socket, 'GET', '/v1/tasks');
  const [{ id }] = list.data as { id: string }[];
  return { page, row, ...from(page, box, id) };
}

test('a task with something new opens at the first of it, and output does not move it on until 回到最新', async () => {
  const t = await start();
  await t.leave();
  await t.say('[[stream]]');
  await t.row.click();
  await expect(t.feed.getByText('第 60 段', { exact: true })).toBeAttached();
  // A little of what was there before stays above it.
  const y = await t.below('第 1 段');
  expect(y).toBeGreaterThan(40);
  expect(y).toBeLessThan(160);
  await expect(t.latest).toBeVisible();
  const held = await t.top();
  const before = await t.height();
  await expect.poll(t.height).toBeGreaterThan(before + 100);
  expect(await t.top()).toBe(held);

  await t.latest.click();
  await expect(t.latest).toHaveCount(0);
  await expect.poll(t.gap).toBeLessThanOrEqual(1);
  const after = await t.height();
  await expect.poll(t.height).toBeGreaterThan(after + 100);
  expect(await t.gap()).toBeLessThanOrEqual(1);

  // Left at its newest and with nothing new since, it opens there again.
  await t.page.getByRole('button', { name: '中断' }).first().click();
  await t.ends();
  await t.leave();
  await t.row.click();
  await expect.poll(t.gap).toBeLessThanOrEqual(1);
  await expect(t.latest).toHaveCount(0);
});

test('something short that is new does not take the reader along once more comes', async () => {
  const t = await start();
  await t.talk();
  await t.leave();
  await t.say('[[slow 400]]');
  await t.ends();
  await t.row.click();
  // All of it is in sight, at the very end.
  await expect.poll(t.gap).toBeLessThanOrEqual(1);
  await expect(t.latest).toHaveCount(0);
  const held = await t.top();
  await t.say('[[stream]]');
  await expect(t.latest).toBeVisible();
  expect(await t.top()).toBe(held);
});

test('the conversation stays at its end while the window changes', async () => {
  const t = await start();
  await t.say('[[stream]]');
  await expect(t.feed.getByText('第 60 段', { exact: true })).toBeVisible();
  await t.page.getByRole('button', { name: '中断' }).first().click();
  await t.ends();
  await expect.poll(t.gap).toBeLessThanOrEqual(1);
  for (const [width, height] of [
    [1280, 560],
    [760, 560],
    [1400, 900],
    [820, 480],
  ]) {
    await t.page.setViewportSize({ width, height });
    await expect.poll(t.gap).toBeLessThanOrEqual(1);
    await expect(t.latest).toHaveCount(0);
  }
  // Someone reading further up is left there.
  await t.feed.hover();
  await t.page.mouse.wheel(0, -600);
  await expect(t.latest).toBeVisible();
  await t.page.setViewportSize({ width: 820, height: 700 });
  await expect(t.latest).toBeVisible();
  expect(await t.gap()).toBeGreaterThan(48);
});

test('what needs a yes stays in sight above, and is where its card leads', async () => {
  const t = await start('每次询问');
  const card = t.page.getByRole('region', { name: '权限确认' });
  const yes = card.getByRole('button', { name: /^批准/ });
  await t.leave();
  await t.talk();
  await t.row.click();
  await expect(t.latest).toBeVisible();
  await t.say('[[bash go test ./...]]');
  await expect(yes).toBeInViewport();
  expect(await t.gap()).toBeGreaterThan(48);
  // On its page already, it leads there all the same.
  await taskGroup(t.page, '等你处理').getByText('第一句').click();
  await expect.poll(t.gap).toBeLessThanOrEqual(1);
  await yes.click();
  await t.ends();

  // There is as much new above it, but this is what they come for.
  await t.leave();
  await t.talk();
  await t.say('[[bash go vet ./...]]');
  await taskGroup(t.page, '等你处理').getByText('第一句').click();
  await expect(yes).toBeInViewport();
  await expect.poll(t.gap).toBeLessThanOrEqual(1);
});

test('a new card for something major is not left out of sight at the end of a boss', async () => {
  rig = await launchWeb();
  const { page, box } = rig;
  await loginWeb(page);
  await openSettings(page, '总管');
  await page.getByRole('button', { name: '展开没有总管的项目' }).click();
  await page.getByRole('button', { name: 'proj归小北' }).click();
  await page.getByRole('button', { name: '让小北开始工作' }).click();
  await expect(page.locator('.head .title')).toHaveText('小北');
  const list = await riftdCall(box.socket, 'GET', '/v1/tasks');
  const [{ id }] = list.data as { id: string }[];
  const t = from(page, box, id);
  await t.ends();
  const row = taskGroup(page, '总管')
    .locator('.boss-row .item')
    .filter({ hasText: '小北' });
  const card = page.getByRole('article', { name: '删掉旧的登录方式' });

  await t.leave();
  await t.talk();
  await t.say(
    '[[rift add_todo {"title":"删掉旧的登录方式","text":"要重新登录","major":"收不回来","project":"proj"}]]',
  );
  await t.ends();
  await row.click();
  await expect(card).toBeInViewport();
  await expect(t.latest).toHaveCount(0);

  // Seen by now, it does not keep them from what is new.
  await t.leave();
  await t.talk();
  await row.click();
  await expect(t.latest).toBeVisible();
  await expect(card).not.toBeInViewport();
});

test('older pages are loaded until the first new message is there', async () => {
  const t = await start();
  await t.leave();
  await t.say('[[thinksteps]]');
  await t.ends();
  for (const n of [1, 2]) {
    await t.say(`[[many ${100 + n}]]`);
    await t.ends();
  }
  await t.page.reload();
  await t.row.click({ timeout: 30_000 });
  // The first answer is far above the latest page.
  await expect(t.feed.getByText('[[thinksteps]]')).toBeInViewport({
    timeout: 20_000,
  });
  await expect(t.feed.getByText('收到：第一句')).toBeInViewport();
});
