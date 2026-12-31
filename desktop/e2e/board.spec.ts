import { expect, test } from '@playwright/test';
import {
  launch,
  launchWeb,
  loginWeb,
  openSettings,
  reloadToTasks,
  riftdCall,
  taskGroup,
} from './launch';

let close: (() => Promise<void>) | undefined;
test.afterEach(async () => {
  await close?.();
  close = undefined;
});

test('something goes over the board: added, agreed to, done by a task, talked about, sent back and done', async () => {
  const rig = await launch();
  close = rig.close;
  const { page } = rig;
  await page.getByRole('button', { name: /^任务板/ }).click();
  const board = page.getByRole('main', { name: '任务板' });
  await expect(board.getByRole('heading', { name: '还没有事' })).toBeVisible();

  await board.getByRole('button', { name: '加一件事' }).click();
  const form = page.getByRole('alertdialog');
  await expect(form.getByLabel('什么事')).toBeFocused();
  await form.getByLabel('什么事').fill('登录改成手机号');
  await form.getByLabel('哪个项目').selectOption({ label: 'proj' });
  await form.getByLabel('开始前要我同意').check();
  await form.getByRole('button', { name: '加上' }).click();
  await expect(
    board.getByRole('heading', { name: '有 1 件事等你' }),
  ).toBeVisible();
  await expect(page.getByLabel('1 件等你')).toBeVisible();

  // Asking has nothing done.
  await board.getByRole('button', { name: '不做会怎样？' }).click();
  await expect(board.getByText('问题：不做会怎样？')).toBeVisible({
    timeout: 20_000,
  });

  await board.getByRole('button', { name: '同意', exact: true }).click();
  await board.getByRole('button', { name: '开始做', exact: true }).click();
  // It begins at once, and the user stays on the board.
  await expect(
    board.getByRole('heading', { name: '有 1 件事等你' }),
  ).toBeVisible({ timeout: 20_000 });
  await expect(taskGroup(page, 'proj').locator('.ic.done')).toHaveCount(1, {
    timeout: 20_000,
  });

  await page.getByRole('button', { name: /^任务板/ }).click();
  await board.getByRole('radio', { name: '卡片' }).click();
  const you = board.getByRole('region', { name: '等你' });
  await you.getByRole('button', { name: '还有问题', exact: true }).click();
  await page.getByLabel('哪里不对').fill('还要验证码');
  await page.getByRole('button', { name: '退回去改' }).click();
  await expect(
    you.getByRole('button', { name: '没问题', exact: true }),
  ).toBeVisible({
    timeout: 20_000,
  });
  await you.getByRole('button', { name: '没问题', exact: true }).click();
  await board.getByRole('button', { name: /^已结束/ }).click();
  await board.getByLabel('搜索已结束的事').fill('手机号');
  await expect(
    board.getByRole('button', { name: /^登录改成手机号/ }),
  ).toContainText('还要验证码');
});

test('what a boss has to check is apart from what goes on, and what was not done is kept with its reason', async () => {
  const rig = await launch();
  close = rig.close;
  const { page } = rig;
  await openSettings(page, '总管');
  await page.getByRole('button', { name: '展开没有总管的项目' }).click();
  await page.getByRole('button', { name: 'proj归小北' }).click();
  await page.getByRole('button', { name: '让小北开始工作' }).click();
  const say = async (text: string) => {
    const box = page.getByLabel('消息', { exact: true });
    await box.fill(text);
    await box.press('Enter');
  };
  // Its conversation is called what it was told; the line about it goes by its title on the board.
  const give = async (title: string, text: string, told: string | RegExp) => {
    await say(
      `[[rift start_task ${JSON.stringify({ text, title, project: 'proj' })}]]`,
    );
    await expect(page.getByRole('button', { name: told })).toBeVisible({
      timeout: 20_000,
    });
  };
  // What its boss has to check asks nothing of the user: it is a line of progress (decision 0290).
  await give('登录不再掉线', '[[edit login.go package x]]', /^进展/);
  await give('比较三种登录方式', '查一下', '「比较三种登录方式」这一轮做完了');

  await page.getByRole('button', { name: /^任务板/ }).click();
  const board = page.getByRole('main', { name: '任务板' });
  // A plan is there to be read at once; code is not there to be used.
  await expect(
    board.getByRole('heading', { name: '有 1 件事等你' }),
  ).toBeVisible();
  const finished = board.getByRole('region', { name: '已完成' });
  await expect(finished).toContainText('能试了会到「等你」');
  await finished.getByRole('button', { name: /^登录不再掉线/ }).click();
  await expect(board).toContainText('活干完了，等总管检查，现在还不能用');
  await expect(board.getByText('已写入 login.go')).toBeHidden();
  await board.getByText('交给总管的说明').click();
  await expect(board.getByText('已写入 login.go')).toBeVisible();

  // In a wide window it has a column of its own, in a narrow one it is below what goes on.
  await board.getByRole('radio', { name: '卡片' }).click();
  await expect(finished).toContainText('还不能用，检查完叫你');
  const next = board.getByRole('region', { name: '接下来' });
  const left = async (r: typeof next) => (await r.boundingBox())!.x;
  const now = board.getByRole('region', { name: '正在做' });
  await page.setViewportSize({ width: 1000, height: 800 });
  await expect.poll(() => left(finished)).toBe(await left(now));
  await page.setViewportSize({ width: 1500, height: 800 });
  await expect
    .poll(async () => (await left(finished)) > (await left(now)))
    .toBe(true);
  expect(await left(finished)).toBeLessThan(await left(next));

  // Nobody has to wait for the check: it ends in its place, and can be taken back until the user leaves the board.
  const end = finished.getByRole('button', { name: '结束：登录不再掉线' });
  const undo = finished.getByRole('button', { name: '撤回：登录不再掉线' });
  // What was open in the list still is, over the cards.
  await board.getByRole('button', { name: '关上' }).click();
  await end.click();
  await expect(finished).toContainText('已结束，没检查过，未必能用');
  await undo.click();
  await expect(finished).toContainText('还不能用，检查完叫你');
  await finished.getByRole('button', { name: /^登录不再掉线/ }).click();
  const one = board.getByRole('region', { name: '登录不再掉线' });
  await one.getByRole('button', { name: '结束：登录不再掉线' }).click();
  await expect(one).toContainText('没检查过，未必能用，也不会再叫你试');
  await expect(undo).toBeVisible();
  await one.getByRole('button', { name: '撤回：登录不再掉线' }).click();
  await expect(one).toContainText('“结束”是不等检查了');
  await one.getByRole('button', { name: '关上' }).click();
  await end.click();
  await expect(undo).toBeVisible();
  await page.locator('.boss-row .item').click();
  await page.getByRole('button', { name: /^任务板/ }).click();
  await expect(finished).toHaveCount(0);
  await expect(board.getByRole('button', { name: /^已结束/ })).toContainText(
    '登录不再掉线',
  );

  const you = board.getByRole('region', { name: '等你' });
  await you.getByRole('button', { name: /^比较三种登录方式/ }).click();
  await board.getByRole('button', { name: '更多' }).click();
  await page.getByRole('menuitem', { name: '不做了' }).click();
  await page.getByLabel('为什么不做（可以不写）').fill('先不换');
  await page.getByRole('button', { name: '不做了' }).click();
  await board.getByRole('button', { name: '关上' }).click();
  await board.getByRole('button', { name: /^已结束/ }).click();
  await board.getByRole('radio', { name: '没做的' }).click();
  const row = board.getByRole('button', { name: /^比较三种登录方式/ });
  await expect(row).toContainText('先不换');
  await expect(row).toContainText('不做了');
  await row.click();
  await board.getByRole('button', { name: '拿回来' }).click();
  await expect(you).toContainText('比较三种登录方式');
});

test('a category is told to begin by itself, and paused from the board', async () => {
  const rig = await launch();
  close = rig.close;
  const { page } = rig;
  await openSettings(page, '总管');
  const on = page.getByRole('switch', { name: /空闲时自己找活干$/ });
  await expect(on).not.toBeChecked();
  await on.click();
  await page.getByRole('button', { name: /^增大.*每天最多几件/ }).click();
  await page.getByRole('button', { name: '关闭设置' }).click();
  await page.getByRole('button', { name: /^任务板/ }).click();
  const board = page.getByRole('main', { name: '任务板' });
  await expect(board).toContainText('今天做了 0 件，最多 6 件');
  await board.getByRole('button', { name: '暂停' }).click();
  await expect(board).not.toContainText('今天做了');
  await openSettings(page, '总管');
  await expect(on).not.toBeChecked();
});

// Decision 0279.
test('what is on a computer that went away stays in its column, grey and with nothing to press, until that is back', async () => {
  const rig = await launch();
  close = rig.close;
  const { page } = rig;
  const box = await rig.network!.addDevice('box');
  const add = async (socket: string, title: string) =>
    (await riftdCall(socket, 'POST', '/v1/todos', { title, major: '花钱' }))
      .data as { id: string; version: number };
  await add(rig.socket, '这台的事');
  const there = await add(box.socket, '那台的事');
  const toBoard = async () => {
    await page.getByRole('button', { name: /^任务板/ }).click();
    await board.getByRole('radio', { name: '卡片' }).click();
  };
  const board = page.getByRole('main', { name: '任务板' });
  const you = board.getByRole('region', { name: '等你' });
  const card = you.getByRole('article').filter({ hasText: '那台的事' });
  await toBoard();
  await expect(card).toContainText(/box · .*你加的/, {
    timeout: 20_000,
  });
  await expect(card.getByRole('button', { name: '同意' })).toBeVisible();
  await expect(page.getByLabel('2 件等你')).toBeVisible();

  await box.stop();
  const grey = async () => {
    await expect(card).toContainText('box 离线', { timeout: 60_000 });
    await expect(card).toContainText('离线前：要你同意才开始');
    await expect(card.getByRole('button')).toHaveCount(1);
    await expect(
      board.getByRole('heading', { name: '有 1 件事等你' }),
    ).toBeVisible();
    await expect(page.getByLabel('1 件等你')).toBeVisible();
    await expect(board.getByRole('note').first()).toContainText(
      '其中 1 件当时在等你，没算进这 1 件',
    );
  };
  await grey();

  await reloadToTasks(page);
  await toBoard();
  await grey();
  await card.getByRole('button').click();
  const thing = board.getByRole('region', { name: '那台的事' });
  await expect(thing).toContainText('「box」离线了，连上后才能点「同意」');
  await expect(thing.getByRole('button', { name: '同意' })).toHaveCount(0);
  await expect(thing.getByLabel('接着聊这件事')).toBeDisabled();
  await thing.getByRole('button', { name: '关上' }).click();

  // It is as it is there now, not as it was.
  await box.restart();
  await riftdCall(box.socket, 'PATCH', `/v1/todos/${there.id}`, {
    version: there.version,
    title: '那台的事改过了',
  });
  await expect(
    you.getByRole('article').filter({ hasText: '那台的事改过了' }),
  ).toBeVisible({ timeout: 60_000 });
  await expect(you.getByRole('article')).toHaveCount(2);
  await expect(board.getByText(/离线/)).toHaveCount(0);
});

test('the web keeps nothing of a computer that went away', async () => {
  const rig = await launchWeb();
  close = rig.close;
  const { page, box } = rig;
  await riftdCall(box.socket, 'POST', '/v1/todos', {
    title: '只在那台上的事',
    major: '花钱',
  });
  await loginWeb(page);
  await page.getByRole('button', { name: /^任务板/ }).click();
  const board = page.getByRole('main', { name: '任务板' });
  await board.getByRole('button', { name: /^只在那台上的事/ }).click();
  await expect(
    board.getByRole('region', { name: '只在那台上的事' }),
  ).toBeVisible();
  await box.stop();
  await expect(
    board.getByRole('heading', { name: '电脑都离线了' }),
  ).toBeVisible({ timeout: 90_000 });
  await expect(board.getByRole('note')).toHaveText(
    '看不到「box」上的事：现在离线',
  );
  await expect(board.getByRole('status')).toHaveText(
    '「box」离线了，连上后才能看这件事',
  );
  await expect(page.getByText('只在那台上的事')).toHaveCount(0);
  const stored = await page.evaluate(() => JSON.stringify(localStorage));
  expect(stored).not.toContain('只在那台上的事');
});

test('what is kept of a computer goes when that leaves the account, and all of it with the login', async () => {
  test.slow();
  const rig = await launch();
  close = rig.close;
  const { page } = rig;
  const board = page.getByRole('main', { name: '任务板' });
  const kept = () =>
    page.evaluate(() => localStorage.getItem('rift.lastboard') ?? '');
  const add = async (name: string) => {
    const d = await rig.network!.addDevice(name);
    await riftdCall(d.socket, 'POST', '/v1/todos', { title: `${name} 上的事` });
    const { data } = await riftdCall(d.socket, 'GET', '/v1/info');
    return { ...d, id: (data as { device_id: string }).device_id };
  };
  const box = await add('box');
  const nas = await add('nas');
  await page.getByRole('button', { name: /^任务板/ }).click();
  for (const name of ['box', 'nas'])
    await expect(
      board.getByRole('button', { name: `${name} 上的事 在「${name}」上` }),
    ).toBeVisible({ timeout: 30_000 });
  // Nothing that can be begun is there once they are away.
  await expect(board.getByText('去打开')).toBeVisible();
  for (const d of [box, nas]) await d.stop();
  for (const name of ['box', 'nas'])
    await expect(
      board.getByRole('button', { name: `${name} 上的事 ${name} 离线` }),
    ).toBeVisible({ timeout: 60_000 });
  await expect(board.getByText('去打开')).toHaveCount(0);
  await expect.poll(kept).toContain('box 上的事');

  const gone = await riftdCall(
    rig.socket,
    'DELETE',
    `/v1/account/server/devices/${box.id}`,
  );
  expect(gone.status).toBeLessThan(300);
  await expect(board.getByText('box 上的事')).toHaveCount(0, {
    timeout: 60_000,
  });
  await expect.poll(kept).not.toContain('box 上的事');
  expect(await kept()).toContain('nas 上的事');

  await openSettings(page, '账号');
  await page.getByRole('button', { name: '退出登录' }).click();
  await page
    .getByRole('alertdialog', { name: '退出登录' })
    .getByRole('button', { name: '退出登录' })
    .click();
  await expect(page.getByRole('form', { name: '登录' })).toBeVisible({
    timeout: 20_000,
  });
  await expect.poll(kept).toBe('');
});
