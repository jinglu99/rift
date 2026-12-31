import { expect, type Page, test } from '@playwright/test';
import {
  launchWeb,
  loginWeb,
  openNewTask,
  openSettings,
  pick,
  riftdCall,
  taskGroup,
  turnTo,
  type WebRig,
} from './launch';
import type { Task } from '../../shared/types';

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
    line: feed.getByRole('separator', { name: '以下是新消息' }),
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
        return (r.data as Task[]).find((x) => x.id === id)?.status;
      })
      .toMatch(/idle|interrupted/);
  // arrived waits until riftd has so much of an answer, whether or not anybody looks at it.
  const arrived = (text: string) =>
    expect
      .poll(async () => {
        const at = `/v1/tasks/${id}/events?before=0&limit=100`;
        return JSON.stringify((await riftdCall(box.socket, 'GET', at)).data);
      })
      .toContain(text);
  return {
    leave: () => openNewTask(page),
    say,
    arrived,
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
  // Opened with less than a screen of it there, the feed could not scroll far enough, and would not move later.
  await t.arrived('第 60 段');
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

test('a line stands above what is new for as long as the reader is there, and is gone the next time', async () => {
  const t = await start();
  await expect(t.line).toHaveCount(0);
  await t.leave();
  await t.talk();
  await t.row.click();
  await expect(t.line).toBeInViewport();
  const above = async () => {
    const line = (await t.line.boundingBox())!;
    const next = (await t.feed
      .getByText('第 1 段', { exact: true })
      .boundingBox())!;
    return next.y - (line.y + line.height);
  };
  expect(await above()).toBeGreaterThan(0);
  expect(await above()).toBeLessThan(40);
  // Neither going on nor what comes in moves it.
  await t.latest.click();
  await t.say('看着的时候说的');
  await expect(t.feed.getByText('收到：看着的时候说的')).toBeInViewport();
  await t.ends();
  await expect(t.line).toHaveCount(1);
  expect(await above()).toBeLessThan(40);

  await t.leave();
  await t.row.click();
  await expect(t.feed.getByText('收到：看着的时候说的')).toBeInViewport();
  await expect(t.line).toHaveCount(0);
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
  // A scroll can be told of before the feed knows that it is smaller; here it always is.
  await t.feed.evaluate((el) =>
    window.addEventListener('resize', () =>
      el.dispatchEvent(new Event('scroll')),
    ),
  );
  await t.page.setViewportSize({ width: 1280, height: 600 });
  await expect.poll(t.gap).toBeLessThanOrEqual(1);
  const held = await t.top();
  await t.say('[[stream]]');
  await expect(t.latest).toBeVisible();
  expect(await t.top()).toBe(held);
});

test('it stays at its end as well when that came to be the end without a scroll', async () => {
  const t = await start();
  await t.talk();
  await t.leave();
  await t.say('[[slow 400]]');
  await t.ends();
  const pad = (px: number) =>
    t.page.evaluate((px) => {
      const style =
        document.querySelector('#pad') ?? document.createElement('style');
      style.id = 'pad';
      style.textContent = `.feed .col { padding-bottom: ${px}px !important }`;
      document.head.append(style);
    }, px);
  await pad(700);
  await t.row.click();
  await expect(t.latest).toBeVisible();
  // What is below gets shorter, until next to nothing is left of it.
  await pad(700 - (await t.gap()) + 20);
  await expect.poll(t.gap).toBeLessThanOrEqual(21);
  await t.page.setViewportSize({ width: 1280, height: 600 });
  await expect.poll(t.gap).toBeLessThanOrEqual(1);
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

test('something major that waits below is told of, and one click away', async () => {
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
  await t.say('先说一句');
  await expect(t.feed.getByText('收到：先说一句')).toBeVisible();
  await t.ends();
  const row = taskGroup(page, '总管')
    .locator('.boss-row .item')
    .filter({ hasText: '小北' });
  const card = (title: string) => page.getByRole('article', { name: title });
  const ask = async (title: string) => {
    await t.say(
      `[[rift add_todo {"title":"${title}","text":"要重新登录","major":"收不回来","project":"proj"}]]`,
    );
    await t.ends();
  };

  await t.leave();
  await t.talk();
  await ask('删掉旧的登录方式');
  await row.click();
  // What is new comes first, and nothing of it is passed over.
  await expect(t.line).toBeInViewport();
  // The face and the name of the boss are between the line and its words.
  expect(await t.below('第 1 段')).toBeLessThan(200);
  const one = page.getByRole('button', { name: '有 1 件等你批准' });
  await expect(one).toBeVisible();
  await expect(t.latest).toHaveCount(0);
  await expect(card('删掉旧的登录方式')).not.toBeInViewport();
  await one.click();
  await expect(card('删掉旧的登录方式')).toBeInViewport();
  await expect(one).toHaveCount(0);
  // It only leads there.
  await expect(
    card('删掉旧的登录方式').getByRole('button', { name: '批准', exact: true }),
  ).toBeVisible();

  // Seen before or not, both wait.
  await t.leave();
  await t.talk();
  await ask('换掉域名');
  await page.setViewportSize({ width: 1280, height: 480 });
  await row.click();
  await page.getByRole('button', { name: '有 2 件等你批准' }).click();
  await expect(card('删掉旧的登录方式')).toBeInViewport();
  await expect(page.getByRole('button', { name: /件等你批准/ })).toHaveCount(0);

  // With all of them settled there is only the way to the latest.
  for (const title of ['删掉旧的登录方式', '换掉域名']) {
    const c = card(title);
    if (await c.locator('.ask-b').isHidden())
      await c.getByRole('button', { name: title }).click();
    await c.getByRole('button', { name: '批准', exact: true }).click();
    await expect(c).toHaveCount(0);
  }
  await t.feed.hover();
  await page.mouse.wheel(0, -2000);
  await expect(t.latest).toBeVisible();
  await expect(page.getByRole('button', { name: /件等你批准/ })).toHaveCount(0);
});

// words is an answer that takes a few lines, more of them the narrower the window.
const words = (n: string) =>
  `${n}：${'这一段很长，窗口变窄以后会多占几行。'.repeat(12)}`;

// away has the window out of the user's sight, as one that is hidden or closed on a Mac, or back.
const away = (page: Page, on: boolean) =>
  page.evaluate((on) => {
    document.hasFocus = () => !on;
    Object.defineProperty(document, 'visibilityState', {
      configurable: true,
      get: () => (on ? 'hidden' : 'visible'),
    });
    if (on) window.dispatchEvent(new Event('blur'));
    document.dispatchEvent(new Event('visibilitychange'));
    if (!on) window.dispatchEvent(new Event('focus'));
  }, on);

// withBoss signs in and has 小北 at work, with its conversation open.
async function withBoss() {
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
  await t.say('先说一句');
  await expect(t.feed.getByText('收到：先说一句')).toBeInViewport();
  await t.ends();
  // answers has it answer more than fits on the screen. One that was broken off counts for nothing.
  const answers = async () => {
    for (const n of ['甲', '乙', '丙', '丁', '戊', '己']) {
      await t.say(words(n));
      await t.ends();
    }
  };
  return { t, page, answers, count: page.getByLabel(/条没看过$/).first() };
}

test('what comes in while the window is put away is new once it is back', async () => {
  const { t, page, answers, count } = await withBoss();
  await away(page, true);
  await answers();
  await expect(count).toBeVisible();
  await away(page, false);
  await expect(t.line).toBeInViewport();
  await expect(t.feed.getByText(/^收到：甲/)).toBeInViewport();
  await expect(t.latest).toBeVisible();
  // Past the second in which how far they read is told.
  await page.waitForTimeout(2_500);
  await expect(count).toBeVisible();
  await t.latest.click();
  await expect(count).toHaveCount(0);

  // With nothing missed it goes on as before.
  await away(page, true);
  await away(page, false);
  await page.waitForTimeout(5_500);
  await t.say('回来以后说的');
  await expect(t.feed.getByText('收到：回来以后说的')).toBeInViewport();
  await expect(t.latest).toHaveCount(0);
});

test('the reader stays where they were led to when the browser moves the page as more comes in', async () => {
  const t = await start();
  await t.leave();
  await t.talk();
  await t.row.click();
  await expect(t.line).toBeInViewport();
  // Its scroll anchoring moves the page together with what is put in, when it holds something further down still.
  const moved = await t.feed.evaluateHandle((feed) => {
    const count = { n: 0 };
    for (const name of ['appendChild', 'insertBefore'] as const) {
      const real = Node.prototype[name] as (...a: unknown[]) => Node;
      Object.assign(Node.prototype, {
        [name](this: Node, ...args: unknown[]) {
          const put = real.apply(this, args);
          if (feed.contains(this)) {
            feed.scrollTop = feed.scrollHeight;
            count.n++;
          }
          return put;
        },
      });
    }
    return count;
  });
  await t.say('后来又说的');
  await expect(t.feed.getByText('收到：后来又说的')).toBeAttached();
  await t.ends();
  expect(await moved.evaluate((c) => c.n)).toBeGreaterThan(0);
  await expect(t.line).toBeInViewport();
  await expect(t.latest).toBeVisible();
});

test('a message that is slow to go leaves the conversation the user went on to alone', async () => {
  const { t, page, answers, count } = await withBoss();
  await openNewTask(page);
  await page
    .getByRole('radiogroup', { name: '和谁聊' })
    .getByRole('radio', { name: /新的 Agent/ })
    .click();
  await page.getByLabel('要做的事').fill('另一件事');
  await page.getByLabel('要做的事').press('Enter');
  await expect(page.getByText('收到：另一件事')).toBeVisible();
  await answers();
  const other = page.locator('.side-list .item', { hasText: '另一件事' });
  const boss = page.locator('.boss-row').getByText('小北').first();
  let ends = () => {};
  const send = async (fails: boolean) => {
    const gone = new Promise<void>((r) => (ends = r));
    await page.route('**/messages', async (r) => {
      await gone;
      if (fails)
        await r.fulfill({ status: 502, json: { error: '那台设备没有回应' } });
      else await r.continue();
    });
    const box = page.getByLabel('消息', { exact: true });
    await box.fill('慢慢发');
    await box.press('Enter');
    await turnTo(page, '总管');
    await boss.click();
    await expect(page.locator('.head .title')).toHaveText('小北');
  };
  const done = async () => {
    const answered = page.waitForResponse((r) => r.url().endsWith('/messages'));
    ends();
    await answered;
    await page.waitForTimeout(500);
    await page.unroute('**/messages');
  };

  await send(true);
  await expect(t.line).toBeInViewport();
  const held = await t.top();
  await done();
  expect(await t.top()).toBe(held);
  await expect(count).toBeVisible();
  await expect(page.getByText('那台设备没有回应')).toHaveCount(0);
  // It is told where it was sent.
  await turnTo(page, '任务');
  await other.first().click();
  await expect(page.getByText('那台设备没有回应')).toBeVisible();

  await send(false);
  await expect(t.latest).toBeVisible();
  const again = await t.top();
  await done();
  expect(await t.top()).toBe(again);
  await expect(count).toBeVisible();
});

test('left before all of it was read, it opens where the reader stopped, also after going back and forth', async () => {
  const t = await start();
  await t.leave();
  for (const n of ['甲', '乙', '丙', '丁', '戊', '己', '庚', '辛']) {
    await t.say(words(n));
    await t.ends();
  }
  const answer = (n: string) => t.feed.getByText(`收到：${words(n)}`);
  const below = async (n: string) =>
    (await answer(n).boundingBox())!.y - (await t.feed.boundingBox())!.y;
  await t.row.click();
  await expect(answer('甲')).toBeInViewport();
  expect(await below('甲')).toBeLessThan(160);
  // Down to where two more were in sight as a whole.
  await t.feed.hover();
  const to = (await below('丁')) - 300;
  await t.page.mouse.wheel(0, to);
  await expect.poll(() => below('丁')).toBeLessThan(320);
  const next = await t.feed.evaluate((el) => {
    const end = el.getBoundingClientRect().bottom;
    return [...el.querySelectorAll('.say')]
      .find((x) => x.getBoundingClientRect().bottom > end + 1)!
      .textContent!.slice(3, 4);
  });
  await t.leave();
  await t.row.click();
  await expect(answer(next)).toBeInViewport();
  expect(await below(next)).toBeLessThan(160);
  // Once they were at the end there is nothing left to go on with.
  await t.latest.click();
  await expect.poll(t.gap).toBeLessThanOrEqual(1);
  await t.leave();
  await t.row.click();
  await expect.poll(t.gap).toBeLessThanOrEqual(1);
  await expect(t.latest).toHaveCount(0);
});

test('a reader further up keeps their place while the window changes', async () => {
  const t = await start();
  for (const n of ['甲', '乙', '丙', '丁', '戊', '己', '庚', '辛']) {
    await t.say(words(n));
    await t.ends();
  }
  await expect.poll(t.gap).toBeLessThanOrEqual(1);
  await t.feed.hover();
  await t.page.mouse.wheel(0, -500);
  await expect(t.latest).toBeVisible();
  // What is at the top of the screen, and how far from it.
  const first = () =>
    t.feed.evaluate((el) => {
      const top = el.getBoundingClientRect().top;
      const x = [...el.querySelectorAll('.say')].find(
        (x) => x.getBoundingClientRect().bottom > top,
      )!;
      return {
        text: x.textContent!.slice(0, 4),
        y: Math.round(x.getBoundingClientRect().top - top),
      };
    });
  const before = await first();
  for (const [width, height] of [
    [760, 800],
    [1400, 800],
    [900, 500],
    [1280, 800],
  ]) {
    await t.page.setViewportSize({ width, height });
    await t.page.waitForTimeout(150);
    const now = await first();
    expect(now.text).toBe(before.text);
  }
  expect(Math.abs((await first()).y - before.y)).toBeLessThan(80);
});

test('it does not show its end first', async () => {
  const t = await start();
  await t.leave();
  await t.talk();
  await t.page.reload();
  await t.row.waitFor({ timeout: 30_000 });
  // The end of it comes in live before the rest is loaded.
  await t.say('[[stream]]');
  await t.page.waitForTimeout(1000);
  await t.page.evaluate(() => {
    const seen: string[] = [];
    Object.assign(window, { seen });
    const look = () => {
      const el = document.querySelector<HTMLElement>('.feed');
      if (el && el.style.visibility !== 'hidden' && el.querySelector('.say'))
        seen.push(
          el.scrollHeight - el.scrollTop - el.clientHeight <= 48
            ? 'end'
            : 'above',
        );
      requestAnimationFrame(look);
    };
    look();
  });
  await t.row.click();
  await expect(t.latest).toBeVisible();
  const seen = () =>
    t.page.evaluate(() => (window as unknown as { seen: string[] }).seen);
  // The button comes in the same go as the conversation; the look at that is one frame later.
  await expect.poll(seen).not.toHaveLength(0);
  expect((await seen())[0]).toBe('above');
  await expect(t.line).toBeInViewport();
  expect(await seen()).not.toContain('end');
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
  await expect(t.line).toBeInViewport();
  await expect(t.feed.getByText('收到：第一句')).toBeAttached();
});
