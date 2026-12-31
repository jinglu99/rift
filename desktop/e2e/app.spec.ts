import { expect, type Locator, test } from '@playwright/test';
import { execFileSync, spawnSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import {
  admin,
  bundledRiftd,
  launch,
  type Rig,
  repoVersion,
  openNewTask,
  reloadToTasks,
  riftdCall,
  pick,
  expectPicked,
  pressAtCommit,
  groups,
  taskGroup,
} from './launch';

let rig: Rig | undefined;
test.afterEach(async () => {
  await rig?.close();
  rig = undefined;
});

async function newTask(rig: Rig, prompt: string, mode?: string) {
  const { page } = rig;
  await openNewTask(page);
  await expect(
    page.getByRole('button', { name: '项目', exact: true }),
  ).toHaveAttribute('title', rig.workdir);
  if (mode) await pick(page, '权限模式', mode);
  await page.getByLabel('要做的事').fill(prompt);
  await page.getByLabel('要做的事').press('Enter');
}

test('a device that is not logged in opens on the login page; after logging in, new task offers this device', async () => {
  const r = await launch({ loggedIn: false });
  rig = r;
  const { page } = r;
  const form = page.getByRole('form', { name: '登录' });
  await expect(form).toBeVisible();
  await expect(page.getByRole('button', { name: /^新建\s*⌘N/ })).toHaveCount(0);

  await form.getByLabel('服务端地址').fill(r.network!.url);
  await form.getByLabel('登录名').fill(admin.login);
  await form.getByLabel('密码').fill('not the password');
  await form.getByRole('button', { name: '登录' }).click();
  await expect(form.getByRole('alert')).not.toBeEmpty();
  await expect(form.getByLabel('密码')).toHaveValue('');
  await form.getByLabel('密码').fill(admin.password);
  await form.getByRole('button', { name: '登录' }).click();

  await expect(page.getByText('要做什么？')).toBeVisible();
  // A new account can start at once with the agent's own default model; the menu leads to its settings.
  const model = page.getByRole('button', { name: 'Agent 和模型', exact: true });
  await expect(model).toHaveText('Claude Code · 默认模型');
  await page.getByLabel('要做的事').fill('hi');
  await expect(page.getByRole('button', { name: '开始' })).toBeEnabled();
  await model.click();
  await page
    .getByRole('menu', { name: 'Agent 和模型' })
    .getByRole('menuitem', { name: '管理 Agent 配置…' })
    .click();
  await expect(
    page
      .getByRole('region', { name: 'Agent 配置' })
      .getByRole('navigation', { name: 'Agent' })
      .getByRole('button', { name: /Claude Code/ }),
  ).toHaveAttribute('aria-current', 'page');
  await page.getByRole('button', { name: '关闭设置' }).click();
  await expect(page.getByText('还没有任务')).toBeVisible();
});

test('the app ships riftd of the same version', () => {
  const r = spawnSync(bundledRiftd(), ['version'], { encoding: 'utf8' });
  expect(r.status).toBe(0);
  expect(r.stdout.trim()).toBe(repoVersion());
});

test('new task waits for approval, ⌘↵ approves, and it finishes', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[bash go test ./...]]', '每次询问');

  const dock = page.getByRole('region', { name: '权限确认' });
  await expect(dock.getByText('想执行命令')).toBeVisible();
  await expect(dock.getByText('go test ./...', { exact: true })).toBeVisible();
  // It is on top of the list while it waits, and only there; its project keeps its head. Its page has the buttons.
  const needsMe = taskGroup(page, '等你处理');
  const dir = taskGroup(page, 'proj');
  await expect(needsMe).toContainText('[[bash go test ./...]]');
  await expect(needsMe).toContainText('proj · 想执行命令');
  await expect(needsMe.getByRole('button', { name: '批准' })).toHaveCount(0);
  await expect(dir.locator('.sec')).toHaveAttribute('title', /\/proj$/);
  await expect(dir.locator('.item')).toHaveCount(0);

  await reloadToTasks(page);
  await needsMe.getByText('[[bash go test ./...]]').click();
  // After the reload the list holds only snapshots; opening the task loads the request it waits on.
  await expect(page.getByRole('region', { name: '权限确认' })).toBeVisible();

  // A step opened while its turn waits for approval folds again once the turn is over.
  const row = page.getByText('运行 go test ./...');
  await row.click();
  await expect(page.locator('pre.full')).toBeVisible();

  await page.keyboard.press('Meta+Enter');
  await expect(dock).toHaveCount(0);
  await expect(dir.locator('.ic.done')).toHaveCount(1);
  await expect(needsMe).toHaveCount(0);
  await expect(page.locator('pre.full')).toBeHidden();
  await expect(page.getByText('ok: go test ./...')).toBeHidden();
  await row.click();
  await expect(page.getByText('ok: go test ./...')).toBeVisible();
});

test('a long conversation loads its latest page first and older pages on demand', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[many 60]]');
  await expect(page.getByText('全部完成')).toBeVisible({ timeout: 30_000 });
  await expect(taskGroup(page, 'proj').locator('.ic.done')).toHaveCount(1);
  await reloadToTasks(page);
  await taskGroup(page, 'proj').getByText('[[many 60]]').click();
  const feed = page.locator('.feed');
  await expect(feed.getByText('全部完成')).toBeVisible();
  // The prompt is older than the latest page, so it is not loaded until the reader asks for more.
  await expect(feed.getByText('[[many 60]]')).toHaveCount(0);
  await expect(
    feed.getByRole('button', { name: '加载更早的消息' }),
  ).toBeVisible();
  // Scrolling to the top asks for the older page.
  await feed.evaluate((el) => {
    el.scrollTop = 0;
    el.dispatchEvent(new Event('scroll'));
  });
  await expect(feed.getByText('[[many 60]]')).toBeVisible();
  await expect(feed.getByText('已加载全部对话')).toBeVisible();
});

test('a new conversation never speaks of older messages', async () => {
  rig = await launch();
  const { page } = rig;
  // A line that shows for a moment and goes away counts too.
  const lines = await page.evaluateHandle(() => {
    const seen = { count: 0 };
    new MutationObserver(() => {
      if (document.querySelector('.feed .earlier')) seen.count++;
    }).observe(document.body, { childList: true, subtree: true });
    return seen;
  });
  await newTask(rig, 'hi');
  await expect(page.locator('.feed').getByText('hi').first()).toBeVisible();
  await expect(taskGroup(page, 'proj').locator('.ic.done')).toHaveCount(1);
  expect(await lines.evaluate((s) => s.count)).toBe(0);
});

test('a command in the background stays in sight when it began before the latest page', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[longtask bash 300000 bg]]');
  const bar = page.getByLabel('正在运行的后台任务');
  await expect(page.getByText('已在后台启动')).toBeVisible();
  await expect(bar).toBeVisible();
  await page.getByLabel('消息', { exact: true }).fill('[[many 60]]');
  await page.getByLabel('消息', { exact: true }).press('Enter');
  await expect(page.getByText('全部完成')).toBeVisible({ timeout: 30_000 });
  await reloadToTasks(page);
  await taskGroup(page, 'proj').getByText('[[longtask').first().click();
  const feed = page.locator('.feed');
  await expect(feed.getByText('全部完成')).toBeVisible();
  await expect(feed.getByText('[[longtask bash 300000 bg]]')).toHaveCount(0);
  await expect(bar).toBeVisible();
  await bar.getByRole('button', { name: '终止' }).click();
  await expect(bar).toHaveCount(0);
});

test('new tasks default to 自动: reading a file goes through, a command still asks', async () => {
  rig = await launch();
  const { page } = rig;
  await openNewTask(page);
  await expectPicked(page, '权限模式', '自动');
  // A card that shows for a moment and goes away counts too.
  const cards = await page.evaluateHandle(() => {
    const seen = { count: 0 };
    new MutationObserver(() => {
      if (document.querySelector('[aria-label="权限确认"]')) seen.count++;
    }).observe(document.body, { childList: true, subtree: true });
    return seen;
  });
  await newTask(rig, `[[read ${rig.workdir}/README.md]]`);
  const dock = page.getByRole('region', { name: '权限确认' });
  await expect(groups(page).locator('.ic.done')).toHaveCount(1);
  expect(await cards.evaluate((s) => s.count)).toBe(0);
  await page.getByText('读取 README.md').click();
  await expect(
    page.getByText(`ok: ${rig.workdir}/README.md`, { exact: true }),
  ).toBeVisible();

  await page.getByLabel('消息', { exact: true }).fill('[[bash go test ./...]]');
  await page.getByLabel('消息', { exact: true }).press('Enter');
  await expect(dock.getByText('想执行命令')).toBeVisible();
});

test('typing / lists Claude commands, picks one and sends it as typed', async () => {
  rig = await launch();
  const { page } = rig;
  await openNewTask(page);
  await expect(
    page.getByRole('button', { name: '项目', exact: true }),
  ).toHaveAttribute('title', rig.workdir);
  const prompt = page.getByLabel('要做的事');
  await prompt.pressSequentially('/');
  const menu = page.getByRole('listbox', { name: '斜杠命令' });
  await expect(menu.getByRole('option')).toHaveCount(4);
  await expect(menu.getByRole('option').first()).toContainText(
    '<optional custom summarization instructions>',
  );
  await prompt.pressSequentially('rev');
  await expect(menu.getByRole('option')).toHaveCount(1);
  await expect(menu.getByRole('option')).toContainText('[pr-number]');
  await prompt.press('Enter');
  await expect(prompt).toHaveValue('/review ');
  await expect(menu).toHaveCount(0);
  await prompt.pressSequentially('12');
  await prompt.press('Enter');
  await expect(
    page.locator('.say', { hasText: '收到：/review 12' }),
  ).toBeVisible();

  const input = page.getByLabel('消息', { exact: true });
  await input.pressSequentially('/co');
  await expect(menu.getByRole('option').first()).toContainText('/compact');
  await input.press('ArrowDown');
  await expect(menu.getByRole('option').nth(1)).toHaveAttribute(
    'aria-selected',
    'true',
  );
  await input.press('Tab');
  await expect(input).toHaveValue('/cost ');
  await input.fill('/c');
  await expect(menu).toBeVisible();
  await input.press('Escape');
  await expect(menu).toHaveCount(0);
  await expect(input).toHaveValue('/c');
  await input.fill('/cost');
  await input.press('Escape');
  await input.press('Enter');
  await expect(page.locator('.say', { hasText: '收到：/cost' })).toBeVisible();
});

test('deny with a reason, then always allow a command prefix', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[bash rm -rf build]]', '每次询问');
  const dock = page.getByRole('region', { name: '权限确认' });
  await expect(dock).toBeVisible();
  await page.getByLabel('消息', { exact: true }).fill('别删 build');
  await dock.getByRole('button', { name: '拒绝并说明…' }).click();
  await expect(dock).toHaveCount(0);
  await expect(page.getByText('你拒绝了')).toBeVisible();

  await page.getByLabel('消息', { exact: true }).fill('[[bash go test ./a]]');
  await page.getByLabel('消息', { exact: true }).press('Enter');
  await dock.getByRole('button', { name: '本任务内总是允许 go test' }).click();
  // The step shows as soon as the agent asks, and Enter is ignored while the request waits: wait for the turn to end.
  await expect(dock).toHaveCount(0);
  await expect(page.getByText('已执行')).toBeVisible();
  await page.getByLabel('消息', { exact: true }).fill('[[bash go test ./b]]');
  await page.getByLabel('消息', { exact: true }).press('Enter');
  await expect(page.getByText('运行 go test ./b')).toBeVisible();
  await expect(groups(page).locator('.ic.done')).toHaveCount(1);
  await expect(dock).toHaveCount(0);
});

test('folds steps, shows a sub-agent as a card and renders Markdown', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[steps]]');

  const summary = page.getByText('运行了 2 条命令，读取 1 个文件');
  await expect(summary).toBeVisible();
  await expect(page.locator('.say strong', { hasText: 'vet' })).toBeVisible();
  await expect(page.locator('.say code', { hasText: 'go test' })).toBeVisible();
  await expect(page.getByText('运行 go vet ./...')).toBeHidden();
  await summary.click();
  await page.getByText('运行 go vet ./...', { exact: true }).click();
  await expect(page.locator('pre.full', { hasText: '第二行' })).toBeVisible();
  await expect(page.getByText('vet ok')).toBeVisible();

  await page.getByLabel('消息', { exact: true }).fill('[[subagent]]');
  await page.getByLabel('消息', { exact: true }).press('Enter');
  const card = page.locator('.agent');
  await expect(card.getByText('子 agent · 查找入口')).toBeVisible();
  await expect(card.getByText('已完成 · 1 步')).toBeVisible();
  await expect(page.getByText('运行 ls cmd')).toBeHidden();
  await expect(page.getByRole('link', { name: '说明' })).toHaveAttribute(
    'href',
    'https://example.com/rift',
  );

  await card.locator('.open').click();
  const side = page.getByRole('complementary', { name: '右侧栏' });
  const drawer = page.getByRole('tabpanel', { name: '子 agent' });
  await expect(drawer.getByLabel('指令')).toHaveText('找到 riftd 的入口');
  await expect(drawer.getByText('运行 ls cmd')).toBeVisible();
  await expect(
    drawer.getByText('入口在 cmd/riftd', { exact: true }),
  ).toBeVisible();
  await expect(drawer.getByLabel('结果')).toContainText(
    '入口在 cmd/riftd/main.go',
  );
  await drawer.getByText('运行 ls cmd').click();
  await expect(
    drawer.locator('pre', { hasText: 'riftd' }).last(),
  ).toBeVisible();

  await page.keyboard.press('Escape');
  await expect(side).toHaveCount(0);

  // The review and sub-agent panels are tabs side by side; clicking a card switches to the sub-agent one.
  await card.locator('.open').click();
  await expect(drawer).toBeVisible();
  await page.keyboard.press('Meta+d');
  await expect(drawer).toHaveCount(0);
  await expect(page.getByRole('tabpanel', { name: '审查' })).toBeVisible();
  await card.locator('.open').click();
  await expect(drawer).toBeVisible();
  await expect(page.getByRole('tabpanel', { name: '审查' })).toHaveCount(0);
  await side.getByRole('button', { name: '关闭子 agent' }).click();
  await expect(drawer).toHaveCount(0);
  await expect(page.getByRole('tab', { name: /^审查/ })).toHaveAttribute(
    'aria-selected',
    'true',
  );
});

test('steps opened while the agent works fold when its turn ends; opened later, they stay open', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[steps 8000]]');

  const summary = page.getByText('运行了 2 条命令，读取 1 个文件');
  const vet = page.getByText('运行 go vet ./...', { exact: true });
  const full = page.locator('pre.full', { hasText: '第二行' });
  // While it works its newest steps are in sight under the line that sums them up.
  await expect(page.locator('.tl-head')).toHaveText(
    '运行了 2 条命令，读取 1 个文件',
  );
  await expect(page.locator('.step-rows .tl-row')).toHaveCount(3);
  await vet.click();
  await expect(full).toBeVisible();
  await expect(page.getByText('vet ok')).toBeVisible();
  // The turn is still running: it has no end yet.
  await expect(page.locator('.turn-end')).toHaveCount(0);

  // The fake agent waits 8 seconds before it replies, longer than an expectation waits by default.
  await expect(page.locator('.turn-end')).toHaveCount(1, { timeout: 15_000 });
  await expect(page.locator('.say strong', { hasText: 'vet' })).toBeVisible();
  await expect(full).toBeHidden();
  await expect(page.getByText('vet ok')).toBeHidden();
  await expect(vet).toBeHidden();
  await expect(page.locator('.tl-row')).toHaveCount(0);

  // Opened after the turn, the group stays open through the next one.
  await summary.click();
  await vet.click();
  await expect(full).toBeVisible();
  await page.getByLabel('消息', { exact: true }).fill('[[steps]]');
  await page.getByLabel('消息', { exact: true }).press('Enter');
  await expect(page.locator('.turn-end')).toHaveCount(2);
  await expect(full.first()).toBeVisible();
});

test('opens nested sub-agents in the drawer and marks a failed result', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[nested]]');
  await expect(page.getByText('梳理完了')).toBeVisible();

  await page
    .locator('.agent', { hasText: '梳理入口' })
    .locator('.open')
    .click();
  const drawer = page.getByRole('tabpanel', { name: '子 agent' });
  await expect(drawer.getByLabel('指令').locator('strong')).toHaveText('riftd');
  await expect(
    drawer.locator('.say code', { hasText: 'cmd/riftd' }),
  ).toBeVisible();
  await expect(drawer.getByRole('button', { name: '返回上一层' })).toHaveCount(
    0,
  );
  await expect(drawer.getByRole('button', { name: '返回列表' })).toBeVisible();

  const inner = drawer.locator('.agent', { hasText: '确认 main 函数' });
  await expect(inner.getByText('出错 · 1 步')).toBeVisible();
  await inner.locator('.open').click();
  await expect(drawer.getByLabel('指令')).toHaveText('读 cmd/riftd/main.go');
  await expect(drawer.getByText('读取 cmd/riftd/main.go')).toBeVisible();
  await expect(drawer.getByLabel('结果')).toHaveClass(/err/);
  await expect(drawer.getByLabel('结果')).toContainText('没找到 main 函数');

  await drawer.getByRole('button', { name: '返回上一层' }).click();
  await expect(drawer.getByLabel('指令')).toContainText('找到 riftd 的入口');
  await expect(drawer.getByLabel('结果')).not.toHaveClass(/err/);
});

test('drags the side panel wider, keeps it after a reload, double-click restores it', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[subagent]]');
  const card = page.locator('.agent');
  await expect(card.getByText('已完成 · 1 步')).toBeVisible();
  const changes = page.getByRole('complementary', { name: '右侧栏' });
  const drawer = changes;
  const handle = page.getByRole('separator', { name: '调整侧栏宽度' });
  const width = async (panel: typeof changes) =>
    Math.round((await panel.boundingBox())!.width);
  const drag = async (dx: number) => {
    const b = (await handle.boundingBox())!;
    const x = b.x + b.width / 2;
    const y = b.y + 200;
    await page.mouse.move(x, y);
    await page.mouse.down();
    await page.mouse.move(x + dx / 2, y, { steps: 4 });
    await page.mouse.move(x + dx, y, { steps: 4 });
    await page.mouse.up();
  };

  await page.getByRole('button', { name: '右侧栏' }).click();
  await expect.poll(() => width(changes)).toBe(360);
  await drag(-100);
  await expect.poll(() => width(changes)).toBe(460);

  // Every panel uses the same width.
  await card.locator('.open').click();
  await expect(page.getByRole('tabpanel', { name: '子 agent' })).toBeVisible();
  await expect.poll(() => width(drawer)).toBe(460);

  // Dragging past the limit leaves the conversation 420px.
  const max = (await page.evaluate(() => window.innerWidth)) - 264 - 420;
  await drag(-400);
  await expect.poll(() => width(drawer)).toBe(max);
  await drag(1000);
  await expect.poll(() => width(drawer)).toBe(280);
  await drag(-180);
  await expect.poll(() => width(drawer)).toBe(460);

  await reloadToTasks(page);
  await groups(page).getByText('[[subagent]]').click();
  await expect.poll(() => width(changes)).toBe(460);

  await handle.dblclick();
  await expect.poll(() => width(changes)).toBe(360);
  await reloadToTasks(page);
  await groups(page).getByText('[[subagent]]').click();
  await expect.poll(() => width(changes)).toBe(360);
});

test('the add-panel page lists every panel as available and opens review', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[edits]]');
  await expect(page.getByText('改好了', { exact: true })).toBeVisible();

  const toggle = page.getByRole('button', { name: '右侧栏' });
  await expect(toggle).toHaveAttribute('aria-pressed', 'false');
  await toggle.click();
  await expect(toggle).toHaveAttribute('aria-pressed', 'true');
  const add = page.getByRole('region', { name: '添加面板' });
  await expect(add.getByRole('heading', { name: '添加面板' })).toBeVisible();
  await expect(add.getByText('右侧栏', { exact: true })).toBeVisible();
  await expect(add.getByText('也可通过顶部 + 按钮选择面板')).toBeVisible();
  await expect(add.getByRole('button')).toHaveCount(7);
  await expect(add.getByText('即将推出')).toHaveCount(0);
  await expect(add.getByRole('button', { name: /^审查/ })).toContainText('⌘D');
  for (const name of [
    '文件浏览器',
    '子 agent',
    '后台任务',
    '侧边追问',
    '浏览器',
    '终端',
  ])
    await expect(
      add.getByRole('button', { name: new RegExp(`^${name}`) }),
    ).toBeEnabled();

  await add.getByRole('button', { name: /^审查/ }).click();
  const review = page.getByRole('tabpanel', { name: '审查' });
  await expect(page.getByRole('tab', { name: '审查 2' })).toHaveAttribute(
    'aria-selected',
    'true',
  );
  const file = review.getByRole('button', {
    name: /^internal\/stream\/replay\.go/,
  });
  await expect(file).toContainText('+2');
  await expect(file).toContainText('−2');
  await expect(
    review.getByRole('button', { name: /^internal\/stream\/replay_test\.go/ }),
  ).toContainText('+3');
  await expect(review.locator('.diff')).toHaveCount(0);
  await file.click();
  const diff = review.getByLabel('internal/stream/replay.go 的差异');
  await expect(diff.locator('.hunk')).toHaveCount(2);
  await expect(diff.locator('.hl.m').first()).toContainText('h.since(last)');
  await expect(diff.locator('.hl.p').first()).toContainText(
    'h.since(last + 1)',
  );
  await expect(
    diff.locator('.hl:not(.p):not(.m)', { hasText: 'return evs' }),
  ).toBeVisible();
  await expect(diff.locator('.hl.p').last()).toContainText(
    '补发 last 之后的事件',
  );
  await file.click();
  await expect(diff).toHaveCount(0);

  // ⌘D opens the review panel from a closed sidebar or the add-panel page.
  await toggle.click();
  await expect(review).toHaveCount(0);
  await page.keyboard.press('Meta+d');
  await expect(review).toBeVisible();
  await page.getByRole('button', { name: '添加面板' }).click();
  await expect(add).toBeVisible();
  await page.keyboard.press('Meta+d');
  await expect(review).toBeVisible();
  await expect(page.getByRole('tab')).toHaveCount(1);

  await page.getByRole('button', { name: '关闭审查' }).click();
  await expect(page.getByRole('tab')).toHaveCount(0);
  await expect(add).toBeVisible();
});

test('the sub-agent panel lists nested sub-agents; a card opens it directly', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[nested]]');
  await expect(page.getByText('梳理完了')).toBeVisible();

  await page.getByRole('button', { name: '右侧栏' }).click();
  await page
    .getByRole('region', { name: '添加面板' })
    .getByRole('button', { name: /^子 agent/ })
    .click();
  const panel = page.getByRole('tabpanel', { name: '子 agent' });
  const rows = panel.locator('button.arow');
  await expect(rows).toHaveCount(2);
  await expect(rows.nth(0)).toContainText('梳理入口');
  await expect(rows.nth(0)).toContainText('已完成 · 2 步');
  await expect(rows.nth(1)).toContainText('确认 main 函数');
  await expect(rows.nth(1)).toContainText('出错 · 1 步');
  const indent = async (i: number) =>
    (await rows.nth(i).boundingBox())!.x +
    Number.parseFloat(
      await rows.nth(i).evaluate((el) => getComputedStyle(el).paddingLeft),
    );
  expect(await indent(1)).toBeGreaterThan(await indent(0));

  await rows.nth(1).click();
  await expect(panel.getByLabel('指令')).toHaveText('读 cmd/riftd/main.go');
  await panel.getByRole('button', { name: '返回上一层' }).click();
  await expect(panel.getByLabel('指令')).toContainText('找到 riftd 的入口');
  await panel.getByRole('button', { name: '返回列表' }).click();
  await expect(rows).toHaveCount(2);

  // Clicking the card in the conversation goes straight into that sub-agent.
  await page.getByRole('button', { name: '关闭子 agent' }).click();
  await page.getByRole('button', { name: '右侧栏' }).click();
  await expect(page.getByRole('complementary', { name: '右侧栏' })).toHaveCount(
    0,
  );
  await page
    .locator('.agent', { hasText: '梳理入口' })
    .locator('.open')
    .click();
  await expect(panel.getByLabel('指令')).toContainText('找到 riftd 的入口');
  await expect(page.getByRole('tab', { name: /^子 agent/ })).toHaveAttribute(
    'aria-selected',
    'true',
  );
});

test('each task keeps its own panels after a reload', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[edits]]');
  await expect(page.getByText('改好了', { exact: true })).toBeVisible();
  await page.keyboard.press('Meta+d');
  await page.locator('.agent', { hasText: '补注释' }).locator('.open').click();
  await expect(page.getByRole('tab')).toHaveCount(2);

  await newTask(rig, '你好');
  await expect(page.getByText('收到：你好')).toBeVisible();
  await expect(page.getByRole('complementary', { name: '右侧栏' })).toHaveCount(
    0,
  );

  await reloadToTasks(page);
  const tasks = groups(page);
  await tasks.getByText('[[edits]]').click();
  await expect(page.getByRole('tab')).toHaveText(['审查 2', '子 agent 1']);
  await expect(page.getByRole('tab', { name: /^子 agent/ })).toHaveAttribute(
    'aria-selected',
    'true',
  );
  await tasks.getByText('你好').click();
  await expect(page.getByRole('complementary', { name: '右侧栏' })).toHaveCount(
    0,
  );
});

// A task page can first show with a whole turn already there, when its events arrived together; ⌘D pressed that
// soon still has to reach it.
test('⌘D reaches the task page as soon as it is committed', async () => {
  rig = await launch();
  const { page } = rig;
  await openNewTask(page);
  await expect(
    page.getByRole('button', { name: '项目', exact: true }),
  ).toHaveAttribute('title', rig.workdir);
  await pressAtCommit(page, 'main.main textarea[aria-label="消息"]', 'd');
  await page.getByLabel('要做的事').fill('[[edits]]');
  await page.getByLabel('要做的事').press('Enter');
  await expect(page.getByText('改好了', { exact: true })).toBeVisible();
  await expect(page.getByRole('tab', { name: /^审查/ })).toBeVisible();
});

test('scrolling up stops following output until 回到最新', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[stream]]');
  await expect(page.getByText('第 60 段', { exact: true })).toBeVisible();

  const feed = page.locator('.feed');
  const gap = () =>
    feed.evaluate((el) => el.scrollHeight - el.scrollTop - el.clientHeight);
  const top = () => feed.evaluate((el) => el.scrollTop);
  const height = () => feed.evaluate((el) => el.scrollHeight);
  await expect.poll(gap).toBeLessThanOrEqual(1);
  const latest = page.getByRole('button', { name: '回到最新' });
  await expect(latest).toHaveCount(0);

  await feed.hover();
  await page.mouse.wheel(0, -600);
  await expect.poll(gap).toBeGreaterThan(48);
  await expect(latest).toBeVisible();
  const held = await top();
  const before = await height();
  await expect.poll(height).toBeGreaterThan(before + 100);
  expect(await top()).toBe(held);
  await expect(latest.getByLabel('有新输出')).toBeVisible();

  await latest.click();
  await expect(latest).toHaveCount(0);
  await expect.poll(gap).toBeLessThanOrEqual(1);
  const after = await height();
  await expect.poll(height).toBeGreaterThan(after + 100);
  expect(await gap()).toBeLessThanOrEqual(1);

  await page.getByRole('button', { name: '中断' }).first().click();
});

test('renames a task from its title or the sidebar menu', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '你好');
  await expect(page.getByText('收到：你好')).toBeVisible();
  const title = page.locator('.head .title:visible');
  const side = groups(page);
  const input = page.getByLabel('任务名称');
  const toast = page.locator('.toast');
  await expect(title).toHaveText('你好');

  await title.dblclick();
  await input.fill('跑一遍测试');
  await input.press('Escape');
  await expect(input).toHaveCount(0);
  await expect(title).toHaveText('你好');

  await title.dblclick();
  await input.fill('   ');
  await input.press('Enter');
  await expect(toast).toHaveText('没能改名：任务名称不能为空');
  await expect(title).toHaveText('你好');

  await title.dblclick();
  await input.fill('跑一遍测试');
  await input.press('Enter');
  await expect(title).toHaveText('跑一遍测试');
  await expect(side.getByText('跑一遍测试')).toBeVisible();
  await expect(page.getByText('收到：你好')).toHaveCount(1);

  await reloadToTasks(page);
  await side.getByText('跑一遍测试').click();
  await expect(title).toHaveText('跑一遍测试');

  await side.getByText('跑一遍测试').click({ button: 'right' });
  await page.getByRole('menuitem', { name: '重命名' }).click();
  await side.getByLabel('任务名称').fill('从侧边栏改');
  await side.getByLabel('任务名称').press('Enter');
  await expect(side.getByText('从侧边栏改')).toBeVisible();
  await expect(title).toHaveText('从侧边栏改');

  // Clicking away cancels; a rename riftd cannot take keeps the old title and says why.
  await side.getByText('从侧边栏改').click({ button: 'right' });
  await page.keyboard.press('Escape');
  await expect(page.getByRole('menu')).toHaveCount(0);
  await rig.stopRiftd();
  await title.dblclick();
  await input.fill('改不了');
  await input.press('Enter');
  await expect(toast).toContainText('没能改名');
  await expect(title).toHaveText('从侧边栏改');
  await rig.startRiftd();
});

test('reconnects after riftd restarts and catches up', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '你好');
  await expect(page.getByText('收到：你好')).toBeVisible();
  // The words come before the end of the turn: killed in between, riftd rightly takes it for cut off.
  await expect(page.locator('.turn-end')).toHaveCount(1);

  await rig.stopRiftd();
  await expect(page.getByText('本机后台服务 riftd 没有响应')).toBeVisible();
  await rig.startRiftd();
  await expect(page.getByText('本机后台服务 riftd 没有响应')).toHaveCount(0, {
    timeout: 15_000,
  });

  await page.getByLabel('消息', { exact: true }).fill('[[recall]]');
  await page.getByLabel('消息', { exact: true }).press('Enter');
  await expect(page.getByText('上一条：你好')).toBeVisible();
  await expect(page.getByText('收到：你好')).toHaveCount(1);
  await expect(page.getByText('这一轮没做完')).toHaveCount(0);
});

test('says the background service did not start, never asks for the terminal', async () => {
  rig = await launch({ withRiftd: false, loggedIn: false });
  const { page } = rig;
  const alert = page.getByRole('alert');
  await expect(alert).toContainText('后台服务没能启动');
  await expect(alert.locator('li.failed')).toHaveText('连接本机');
  await expect(alert).toContainText('~/.rift/riftd.log');
  await expect(alert.getByRole('button', { name: '打开日志' })).toBeVisible();
  await expect(alert.getByRole('button', { name: '重试' })).toBeVisible();
  // The startup page covers the window: no empty task list that looks like lost tasks.
  await expect(page.getByText('还没有任务')).toHaveCount(0);
  await expect(page.getByText('riftd up')).toHaveCount(0);
  await expect(page.getByText('终端')).toHaveCount(0);

  await alert.getByRole('button', { name: '重试' }).click();
  await expect(alert.getByRole('button', { name: '重试' })).toBeEnabled();
  await expect(alert).toContainText('后台服务没能启动');

  await rig.startRiftd();
  await expect(page.getByText('后台服务没能启动')).toHaveCount(0, {
    timeout: 15_000,
  });
  await expect(page.getByRole('form', { name: '登录' })).toBeVisible();
});

test('the renderer runs under a content security policy', async () => {
  rig = await launch();
  const csp = await rig.page
    .locator('meta[http-equiv="Content-Security-Policy"]')
    .getAttribute('content');
  expect(csp).toContain("script-src 'self'");
  expect(csp).not.toContain('unsafe-eval');
});

test('says the model service is being retried until the reply comes', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[retry 429 3 1500]]');
  const notice = page.locator('.banner-d', { hasText: '正在第' });
  await expect(notice).toContainText(
    '模型服务暂时出错（请求太频繁，429），正在第 1/10 次重试…',
  );
  await expect(notice).toContainText('正在第 3/10 次重试');
  await expect(page.locator('.feed').getByText('重试后成功')).toBeVisible({
    timeout: 15_000,
  });
  await expect(notice).toHaveCount(0);
});

test('a login the model service keeps refusing fails the task at once with one error', async () => {
  rig = await launch();
  const { page } = rig;
  // Claude Code alone would retry this for 30 s.
  await newTask(rig, '[[retry 401 10 3000]]');
  const error = page
    .locator('.feed')
    .getByText('Claude Code 未登录，请在终端运行 claude 登录后重试');
  await expect(error).toHaveCount(1, { timeout: 10_000 });
  await expect(page.getByRole('button', { name: '中断' })).toHaveCount(0);
  await expect(page.locator('.banner-d', { hasText: '正在第' })).toHaveCount(0);
  await expect(error).toHaveCount(1);
});

test('during a turn, queued messages wait for it and steered ones go in at once', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[slow]]');
  const input = page.getByLabel('消息', { exact: true });
  const queue = page.getByRole('region', { name: '排队的消息' });
  const mine = page.locator('.feed .me');
  await expect(page.getByRole('button', { name: '中断' }).last()).toBeVisible();

  await input.fill('改之前');
  await expect(page.getByRole('button', { name: /^插话/ })).toBeVisible();
  await input.press('Enter');
  await expect(queue).toContainText('改之前');
  await queue.getByRole('button', { name: '编辑' }).click();
  await queue.getByLabel('编辑排队的消息').fill('排队的话');
  await queue.getByLabel('编辑排队的消息').press('Enter');
  await expect(queue.getByLabel('编辑排队的消息')).toHaveCount(0);
  await expect(queue).toContainText('排队的话');
  await expect(queue).not.toContainText('改之前');

  await input.fill('撤回这条');
  await page.getByRole('button', { name: /^排队/ }).click();
  await expect(queue.locator('.qrow')).toHaveCount(2);
  await queue
    .locator('.qrow', { hasText: '撤回这条' })
    .getByRole('button', { name: '撤回' })
    .click();
  await expect(queue.locator('.qrow')).toHaveCount(1);

  await input.fill('插一句');
  await input.press('Meta+Enter');
  await expect(mine.filter({ hasText: '插一句' })).toBeVisible();
  await expect(mine.filter({ hasText: '排队的话' })).toHaveCount(0);
  await expect(queue).toContainText('排队的话');

  // The slow turn ends after 10 s; then the queued message goes out on its own.
  await expect(mine.filter({ hasText: '排队的话' })).toBeVisible({
    timeout: 30_000,
  });
  await expect(queue).toHaveCount(0);
  await expect(page.getByText('收到：排队的话')).toBeVisible({
    timeout: 15_000,
  });
  await expect(mine.filter({ hasText: '撤回这条' })).toHaveCount(0);
  await expect(mine).toHaveCount(3);
  // A message steered into a turn did not open one, so there is nothing to go back to before it.
  const back = page.getByRole('button', { name: '回退到这里' });
  await expect(back).toHaveCount(2);
  await expect(
    page
      .locator('.feed .me-row')
      .filter({ hasText: '插一句' })
      .getByRole('button', { name: '回退到这里' }),
  ).toHaveCount(0);
});

test('a queued message goes into the turn from the list, and an interrupted turn pauses the queue until 继续', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[slow 20000]]');
  const input = page.getByLabel('消息', { exact: true });
  const queue = page.getByRole('region', { name: '排队的消息' });
  const mine = page.locator('.feed .me');
  await expect(page.getByRole('button', { name: '中断' }).last()).toBeVisible();

  // 立即插话 hands one queued message to the running turn and leaves the others where they are.
  await input.fill('现在就说');
  await page.getByRole('button', { name: /^排队/ }).click();
  await input.fill('等一等');
  await page.getByRole('button', { name: /^排队/ }).click();
  await expect(queue.locator('.qrow')).toHaveCount(2);
  await queue
    .locator('.qrow', { hasText: '现在就说' })
    .getByRole('button', { name: '立即插话' })
    .click();
  await expect(mine.filter({ hasText: '现在就说' })).toBeVisible();
  await expect(queue.locator('.qrow')).toHaveCount(1);
  await expect(queue).toContainText('等一等');
  await expect(mine.filter({ hasText: '等一等' })).toHaveCount(0);

  // Interrupting the turn holds what is queued; 继续 sends it.
  await page.getByRole('button', { name: '中断' }).last().click();
  await expect(queue).toContainText('排队的消息已暂停');
  await expect(mine.filter({ hasText: '等一等' })).toHaveCount(0);
  await queue.getByRole('button', { name: '继续' }).click();
  await expect(mine.filter({ hasText: '等一等' })).toBeVisible();
  await expect(queue).toHaveCount(0);
  await expect(page.getByText('收到：等一等')).toBeVisible({
    timeout: 15_000,
  });
});

test('a running turn counts up; a finished one shows when it ended and how long it ran', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[slow 3000]]');
  await expect(page.getByText(/已运行 \d+ 秒/)).toBeVisible();
  const end = page.locator('.feed .turn-end > span');
  await expect(end).toHaveText(/^\d\d:\d\d · 用时 \d+ 秒$/, {
    timeout: 15_000,
  });
  await expect(page.getByText(/已运行/)).toHaveCount(0);
  const mine = page.locator('.feed .me').first();
  await expect(page.locator('.feed .me-time').first()).toHaveText(
    /^\d\d:\d\d$/,
  );
  await expect(mine).toHaveAttribute('title', /^\d{4}年\d+月\d+日 /);
});

test('the composer shows how full the context is, warns when nearly full and breaks it down on click', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '你好');
  const meter = page.getByRole('button', { name: /^上下文已用 \d+%$/ });
  await expect(meter).toHaveText('11%', { timeout: 15_000 });
  await expect(meter).not.toHaveClass(/warn|danger/);
  await meter.click();
  const pop = page.getByRole('dialog', { name: '上下文用量' });
  await expect(pop).toContainText('已用 21.5k / 200k');
  await expect(pop).toContainText('系统提示');
  await expect(pop).toContainText('对话消息');
  await expect(pop).not.toContainText('快满了');
  await page.keyboard.press('Escape');
  await expect(pop).toHaveCount(0);

  await page.getByLabel('消息', { exact: true }).fill('[[context 170000]]');
  await page.getByLabel('消息', { exact: true }).press('Enter');
  await expect(meter).toHaveText('85%', { timeout: 15_000 });
  await expect(meter).toHaveClass(/warn/);
  await meter.click();
  await expect(pop).toContainText('快满了，Claude 会自动压缩较早的对话');
});

test('forks a task at a finished turn into a new task that remembers up to there', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '一');
  const feed = page.locator('.feed');
  const forks = feed.getByRole('button', { name: '从这一轮分叉' });
  await expect(forks).toHaveCount(1, { timeout: 15_000 });
  await page.getByLabel('消息', { exact: true }).fill('二');
  await page.getByLabel('消息', { exact: true }).press('Enter');
  await expect(forks).toHaveCount(2, { timeout: 15_000 });
  await expect(
    page.getByRole('button', { name: '从最新一轮分叉' }),
  ).toBeEnabled();

  await forks.first().click();
  const dialog = page.getByRole('alertdialog', {
    name: '从这一轮分叉出新任务？',
  });
  await expect(dialog).toContainText('不会把文件恢复');
  await dialog.getByRole('button', { name: '分叉' }).click();
  await expect(dialog).toHaveCount(0);
  await expect(page.locator('.head .title')).toHaveText('一（分叉）', {
    timeout: 10_000,
  });
  await expect(feed.getByText('从「一」第 1 轮分叉')).toBeVisible();
  await expect(feed.locator('.me')).toHaveCount(1);

  await page.getByLabel('消息', { exact: true }).fill('[[history]]');
  await page.getByLabel('消息', { exact: true }).press('Enter');
  await expect(feed.getByText('历史：一', { exact: true })).toBeVisible({
    timeout: 15_000,
  });
});

test('rewinds to a message: the files go back, the message returns to the box and the agent forgets what came after', async () => {
  rig = await launch();
  const { page, workdir } = rig;
  await newTask(rig, '[[edit a.txt one]]');
  const feed = page.locator('.feed');
  const input = page.getByLabel('消息', { exact: true });
  const said = (text: string) => feed.getByText(text, { exact: true });
  await expect(said('已写入 a.txt')).toHaveCount(1, { timeout: 15_000 });
  await input.fill('[[edit a.txt two]]');
  await input.press('Enter');
  await expect(said('已写入 a.txt')).toHaveCount(2, { timeout: 15_000 });
  await input.fill('[[edit b.txt bee]]');
  await input.press('Enter');
  await expect(said('已写入 b.txt')).toBeVisible({ timeout: 15_000 });

  const second = feed.locator('.me-row').nth(1);
  const back = second.getByRole('button', { name: '回退到这里' });
  // Below the message, and there without pointing at it.
  const bubble = (await second.locator('.me').boundingBox())!;
  expect((await back.boundingBox())!.y).toBeGreaterThanOrEqual(
    bubble.y + bubble.height,
  );
  await expect(back).toBeEnabled({ timeout: 10_000 });
  await back.click();
  const dialog = page.getByRole('alertdialog', {
    name: '回退到这条消息之前？',
  });
  const files = dialog.getByRole('list', { name: '会恢复的文件' });
  await expect(files).toContainText('a.txt', { timeout: 15_000 });
  await expect(files).toContainText('b.txt');
  await expect(dialog.getByRole('radio', { name: /对话和代码/ })).toBeChecked();
  await expect(dialog).toContainText('在终端里跑命令改出的东西恢复不了');
  await dialog.getByRole('button', { name: '回退', exact: true }).click();
  await expect(dialog).toHaveCount(0, { timeout: 15_000 });

  await expect
    .poll(() => fs.readFileSync(path.join(workdir, 'a.txt'), 'utf8'))
    .toBe('one');
  expect(fs.existsSync(path.join(workdir, 'b.txt'))).toBe(false);
  await expect(feed.getByText('已回退 2 轮，恢复了 2 个文件')).toBeVisible();
  await expect(feed.locator('.me')).toHaveCount(1);
  await expect(input).toHaveValue('[[edit a.txt two]]');

  // The turns it went back on are still there to read, but not to go back to or fork from again.
  await feed.getByRole('button', { name: '显示' }).click();
  await expect(feed.locator('.me')).toHaveCount(3);
  await expect(feed.getByRole('button', { name: '回退到这里' })).toHaveCount(1);
  await expect(
    feed.getByRole('button', { name: '从这一轮分叉' }).last(),
  ).toBeDisabled();
  await feed.getByRole('button', { name: '收起' }).click();
  await expect(feed.locator('.me')).toHaveCount(1);

  await input.fill('[[history]]');
  await input.press('Enter');
  await expect(said('历史：[[edit a.txt one]]')).toBeVisible({
    timeout: 15_000,
  });
});

test('changes a message in place and sends it again: the files go back and the agent forgets what came after', async () => {
  rig = await launch();
  const { page, workdir } = rig;
  await newTask(rig, '[[edit a.txt one]]');
  const feed = page.locator('.feed');
  const input = page.getByLabel('消息', { exact: true });
  const said = (text: string) => feed.getByText(text, { exact: true });
  await expect(said('已写入 a.txt')).toHaveCount(1, { timeout: 15_000 });
  await input.fill('[[edit a.txt two]]');
  await input.press('Enter');
  await expect(said('已写入 a.txt')).toHaveCount(2, { timeout: 15_000 });
  await input.fill('还没发的话');

  const edit = feed
    .locator('.me-row')
    .nth(1)
    .getByRole('button', { name: '编辑后重试' });
  await expect(edit).toBeEnabled({ timeout: 10_000 });
  await edit.click();
  const box = page.getByLabel('修改这条消息');
  await expect(box).toBeFocused();
  await expect(box).toHaveValue('[[edit a.txt two]]');
  await box.press('Escape');
  await expect(box).toHaveCount(0);
  await expect(feed.locator('.me')).toHaveCount(2);

  await edit.click();
  await expect(
    page.getByRole('checkbox', { name: /恢复到这条消息发出之前/ }),
  ).toBeChecked({ timeout: 15_000 });
  await expect(feed.getByRole('list', { name: '会恢复的文件' })).toContainText(
    'a.txt',
  );
  await box.fill('[[history]]');
  await box.press('Enter');
  await expect(said('历史：[[edit a.txt one]]')).toBeVisible({
    timeout: 15_000,
  });
  expect(fs.readFileSync(path.join(workdir, 'a.txt'), 'utf8')).toBe('one');
  await expect(feed.getByText('已回退 1 轮，恢复了 1 个文件')).toBeVisible();
  await expect(box).toHaveCount(0);
  // A draft in the composer has nothing to do with it.
  await expect(input).toHaveValue('还没发的话');
});

test('forks into a new git worktree that carries the uncommitted changes and sits under the project with its branch', async () => {
  rig = await launch();
  const { page, workdir } = rig;
  const git = (...args: string[]) =>
    execFileSync(
      'git',
      ['-c', 'user.name=e2e', '-c', 'user.email=e2e@example.com', ...args],
      { cwd: workdir, env: { ...process.env, GIT_CONFIG_GLOBAL: '/dev/null' } },
    );
  git('init', '-q', '-b', 'main');
  fs.writeFileSync(path.join(workdir, 'a.txt'), 'one\n');
  git('add', '-A');
  git('commit', '-qm', 'init');
  fs.writeFileSync(path.join(workdir, 'draft.txt'), 'draft\n');

  await newTask(rig, '一');
  const feed = page.locator('.feed');
  const fork = feed.getByRole('button', { name: '从这一轮分叉' });
  await expect(fork).toHaveCount(1, { timeout: 15_000 });
  await fork.click();
  const dialog = page.getByRole('alertdialog', {
    name: '从这一轮分叉出新任务？',
  });
  await expect(
    dialog.getByRole('radio', { name: /留在当前目录/ }),
  ).toBeChecked();
  const wt = dialog.getByRole('radio', { name: /新建 worktree/ });
  await expect(wt).toBeEnabled();
  await wt.check();
  const branch = dialog.getByLabel('分支名');
  await expect(branch).toHaveValue(/^rift\/[0-9a-f]{6}$/);
  await branch.fill('rift/try');
  await expect(dialog.getByLabel('带上未提交的改动')).toBeChecked();
  await dialog.getByRole('button', { name: '分叉' }).click();
  await expect(dialog).toHaveCount(0);
  await expect(page.locator('.head .title')).toHaveText('一（分叉）', {
    timeout: 10_000,
  });

  // The worktree's task is in its project's group, the only one there is.
  await expect(groups(page)).toHaveCount(1);
  const row = taskGroup(page, 'proj').locator('.item', {
    hasText: '一（分叉）',
  });
  await expect(row.locator('.t-branch')).toHaveText('rift/try');
  await expect(
    row.getByRole('img', { name: '分叉出来的任务' }),
  ).toHaveAttribute('title', '从「一」分叉');

  await page.getByLabel('消息', { exact: true }).fill('[[pwd]]');
  await page.getByLabel('消息', { exact: true }).press('Enter');
  const cwd = feed.getByText(/^cwd: /);
  // The reply is streamed: wait for the whole path.
  await expect(cwd).toHaveText(/rift-try$/, { timeout: 15_000 });
  const dir = (await cwd.textContent())!.slice('cwd: '.length);
  expect(dir).toContain(path.join('Rift', 'worktrees'));
  expect(fs.readFileSync(path.join(dir, 'draft.txt'), 'utf8')).toBe('draft\n');
  expect(git('status', '--porcelain').toString()).toBe('?? draft.txt\n');
});

test('folds thinking between steps into their one line', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[thinksteps]]');
  const feed = page.locator('.feed');
  const line = feed.locator('.tool-group > summary .n');
  await expect(feed.locator('.tl-row', { hasText: '· 先看目录' })).toBeVisible({
    timeout: 10_000,
  });
  await expect(page.locator('.cthink')).toBeVisible();
  await expect(page.getByText('都看过了')).toBeVisible({ timeout: 10_000 });
  await expect(line).toHaveText('运行了 2 条命令，思考 3 次');
  await expect(feed.getByText('思考过程')).toHaveCount(3);
  await expect(feed.getByText('思考过程').first()).toBeHidden();
  await line.click();
  await feed.getByText('思考过程').nth(1).click();
  await expect(feed.getByText('再跑测试')).toBeVisible();
});

test('keeps a long thought a few lines high, with all of it in the right sidebar only', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[thinklong]]');
  const feed = page.locator('.feed');
  const row = feed.locator('.tb > .think');
  const thought = feed.getByLabel('思考过程');
  await expect(row.locator('.n')).toHaveText('思考中');
  await row.click();
  await expect(row.getByRole('button', { name: '看全文' })).toBeVisible();
  const height = async () => (await thought.boundingBox())!.height;
  const top = () => thought.evaluate((el) => el.scrollTop);
  expect(await height()).toBe(100);
  await expect(page.getByText('想得很长')).toBeVisible({ timeout: 10_000 });
  // Over, it is no higher, and still at the end it was read at.
  expect(await height()).toBe(100);
  expect(await top()).toBeGreaterThan(0);
  await row.click();
  await row.click();
  expect(await height()).toBe(100);
  expect(await top()).toBe(0);

  await row.getByRole('button', { name: '看全文' }).click();
  await expect(thought).toBeVisible();
  const panel = page.getByRole('tabpanel', { name: '思考过程' });
  await expect(panel.locator('.dthought')).toContainText('第 40 行想法');
  expect(await panel.locator('.dbody').evaluate((el) => el.scrollTop)).toBe(0);
});

test('says it is thinking, folds the thinking and opens steps in the right sidebar', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[think]]');
  const feed = page.locator('.feed');
  const row = feed.locator('.tb > .think');
  const thought = feed.getByLabel('思考过程');
  await expect(row.locator('.n')).toHaveText('思考中');
  await expect(page.locator('.cthink')).toBeVisible();
  await expect(thought).toHaveCount(0);
  await row.click();
  await expect(thought).toContainText('先看 Since 的查询条件。');
  await expect(row.locator('.n')).toHaveText('思考过程', { timeout: 10_000 });
  await expect(thought).toContainText('再确认一下调用方。');
  await expect(page.getByText('想好了：查询从下一条开始')).toBeVisible();
  await expect(page.locator('.cthink')).toHaveCount(0);
  await expect(feed.locator('.tl-row > .think')).toHaveCount(0);
  await row.click();
  await expect(thought).toHaveCount(0);

  const see = (scope: Locator) =>
    scope.getByRole('button', { name: '查看详情' });
  await row.hover();
  await see(row).click();
  await expect(
    page.getByRole('tabpanel', { name: '思考过程' }).locator('.dthought'),
  ).toHaveText(/^先看 Since 的查询条件。.*再确认一下调用方。$/);
  await expect(see(row)).toHaveAttribute('aria-pressed', 'true');

  await page.getByLabel('消息', { exact: true }).fill('[[steps]]');
  await page.getByLabel('消息', { exact: true }).press('Enter');
  await expect(page.locator('.turn-end')).toHaveCount(2);
  await page.getByText('运行了 2 条命令，读取 1 个文件').click();
  const step = feed.locator('.sub details.tool', {
    hasText: '运行 go test ./...',
  });
  await step.locator('summary').hover();
  await see(step).click();
  const cmd = page.getByRole('tabpanel', { name: '命令' });
  await expect(cmd.locator('.dcmd')).toHaveText('go test ./...');
  await expect(cmd.locator('.dout')).toHaveText('ok  rift/internal');
  await expect(page.getByRole('tab', { name: '思考过程' })).toHaveCount(0);
  await expect(see(row)).toHaveAttribute('aria-pressed', 'false');
  await expect(see(step)).toHaveAttribute('aria-pressed', 'true');
  await expect(step).not.toHaveAttribute('open');

  await page.getByLabel('消息', { exact: true }).fill('[[edits]]');
  await page.getByLabel('消息', { exact: true }).press('Enter');
  await expect(page.locator('.turn-end')).toHaveCount(3);
  await page.getByText('编辑 1 处，写入 1 个文件').click();
  const edit = feed.locator('.sub details.tool', {
    hasText: '编辑 internal/stream/replay.go',
  });
  await edit.locator('summary').hover();
  await see(edit).click();
  await expect(page.getByRole('tab', { name: /^审查/ })).toHaveAttribute(
    'aria-selected',
    'true',
  );
  await expect(
    page
      .getByRole('tabpanel', { name: '审查' })
      .getByRole('button', { name: /internal\/stream\/replay\.go/ }),
  ).toHaveAttribute('aria-expanded', 'true');
});

test('stops a running command on its own and moves a sub-agent to the background', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[longtask bash 60000]]');
  const step = page.locator('details.tool', { hasText: '运行 sleep 30' });
  await expect(step.locator('summary .run')).toHaveText('运行中');
  await expect(step.getByRole('button', { name: '转到后台' })).toBeVisible();
  await step.getByRole('button', { name: '终止' }).click();
  await expect(step.locator('summary .run')).toHaveText('已终止');
  await expect(step.getByRole('button', { name: '终止' })).toHaveCount(0);
  await expect(page.getByText('这一步被终止了')).toBeVisible();

  await page
    .getByLabel('消息', { exact: true })
    .fill('[[longtask agent 4000]]');
  await page.getByLabel('消息', { exact: true }).press('Enter');
  const card = page.locator('.agent', { hasText: '长时间检查' });
  await expect(card.getByText('运行中 · 0 步')).toBeVisible();
  await card.getByRole('button', { name: '转到后台' }).click();
  await expect(card.getByText('后台运行中 · 0 步')).toBeVisible();
  await expect(card.getByRole('button', { name: '转到后台' })).toHaveCount(0);
  await expect(card.getByRole('button', { name: '终止' })).toBeVisible();
  await expect(page.getByText('已转到后台', { exact: true })).toBeVisible();
  await card.locator('.open').click();
  const drawer = page.getByRole('tabpanel', { name: '子 agent' });
  await expect(drawer.locator('.adhead').getByText('后台运行中')).toBeVisible();
  await expect(card.getByText('已完成 · 0 步')).toBeVisible({
    timeout: 15_000,
  });
  await expect(drawer.locator('.adhead').getByText('已完成')).toBeVisible();
});

test('a command started in the background keeps running after the turn and can be stopped', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[longtask bash 60000 bg]]');
  await expect(page.getByText('已在后台启动')).toBeVisible();
  const step = page.locator('details.tool', { hasText: '运行 sleep 30' });
  await expect(step.locator('summary .run')).toHaveText('后台运行中');
  await expect(step.getByRole('button', { name: '转到后台' })).toHaveCount(0);
  await step.getByRole('button', { name: '终止' }).click();
  await expect(step.locator('summary .run')).toHaveText('已终止');
});

test('shows why a step could not be stopped or moved to the background', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[longtask bash 60000 nocontrol]]');
  const step = page.locator('details.tool', { hasText: '运行 sleep 30' });
  await step.getByRole('button', { name: '终止' }).click();
  await expect(page.getByRole('alert')).toContainText(
    '没能终止：stop_task is not supported in this context',
  );
  await step.getByRole('button', { name: '转到后台' }).click();
  await expect(page.getByRole('alert')).toContainText(
    '没能转到后台：background_tasks is not supported in this context',
  );
  await expect(step.locator('summary .run')).toHaveText('运行中');
});

async function openPanel(rig: Rig, name: string) {
  const { page } = rig;
  await page.getByRole('button', { name: '右侧栏' }).click();
  await page
    .getByRole('region', { name: '添加面板' })
    .getByRole('button', { name: new RegExp(`^${name}`) })
    .click();
  return page.getByRole('tabpanel', { name });
}

test("the background panel follows a background command's output and stops it", async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[longtask bash 60000 bg]]');
  await expect(page.getByText('已在后台启动')).toBeVisible();
  const panel = await openPanel(rig, '后台任务');
  await expect(page.getByRole('tab', { name: '后台任务 1' })).toHaveAttribute(
    'aria-selected',
    'true',
  );
  const row = panel.locator('.brow', { hasText: 'sleep 30' });
  await expect(row.locator('.run')).toHaveText('后台运行中');
  await expect(row).toContainText(/\d\d:\d\d 开始/);

  await row.locator('.arow').click();
  const out = panel.getByLabel('后台输出').locator('.bout');
  await expect(out).toContainText('第 1 行');
  // Still running, so the panel keeps reading newer output.
  await expect(out).toContainText('第 40 行', { timeout: 10_000 });
  await panel.locator('.adhead').getByRole('button', { name: '终止' }).click();
  await expect(panel.locator('.adhead .run')).toHaveText('已终止');
  await expect(panel.locator('.adhead').getByRole('button')).toHaveCount(1);
  const last = await out.textContent();
  await page.waitForTimeout(2500);
  await expect(out).toHaveText(last ?? '');

  await panel.getByRole('button', { name: '返回列表' }).click();
  await expect(row.locator('.run')).toHaveText('已终止');
  await expect(
    row.getByRole('button', { name: '终止', exact: true }),
  ).toHaveCount(0);
});

test('what runs in the background shows above the message box until it ends', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[longtask bash 60000 bg]]');
  const bar = page.getByRole('region', { name: '正在运行的后台任务' });
  await expect(bar).toContainText('sleep 30');
  // The turn is over, and the list says what still runs instead of a check mark.
  const row = taskGroup(page, 'proj').locator('.item');
  await expect(row).toContainText('后台运行中');
  await expect(row.locator('.ic .spin')).toBeVisible();

  await bar.getByRole('button', { name: /sleep 30/ }).click();
  const out = page.getByRole('tabpanel', { name: '后台任务' });
  await expect(out.getByLabel('后台输出')).toContainText('第 1 行');

  await bar.getByRole('button', { name: '终止' }).click();
  await expect(bar).toHaveCount(0);
  await expect(row).not.toContainText('后台运行中');
  await expect(row.locator('.ic.done')).toBeVisible();
  await expect(out.locator('.adhead .run')).toHaveText('已终止');
});

test('the background panel says why output cannot be read and opens background sub-agents', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[longtask bash 60000 bg nocontrol]]');
  await expect(page.getByText('已在后台启动')).toBeVisible();
  const panel = await openPanel(rig, '后台任务');
  await panel
    .locator('.brow', { hasText: 'sleep 30' })
    .locator('.arow')
    .click();
  await expect(panel.getByRole('alert')).toHaveText(
    '读不到输出：get_task_output is not available on this connection',
  );

  await page
    .getByLabel('消息', { exact: true })
    .fill('[[longtask agent 4000 bg]]');
  await page.getByLabel('消息', { exact: true }).press('Enter');
  await panel.getByRole('button', { name: '返回列表' }).click();
  const agentRow = panel.locator('.brow', { hasText: '长时间检查' });
  await expect(agentRow.locator('.run')).toHaveText('后台运行中');
  await agentRow.locator('.arow').click();
  const drawer = page.getByRole('tabpanel', { name: '子 agent' });
  await expect(drawer.locator('.adhead')).toContainText('长时间检查');
  // While it runs, the drawer shows neither Claude's receipt from launching it nor a result.
  await expect(drawer.getByText('Async agent launched')).toHaveCount(0);
  await expect(drawer.getByText('交回主 agent 的结果')).toHaveCount(0);
  // Its conclusion appears once it finishes, without the note Claude writes to the model.
  await expect(drawer.locator('.result')).toContainText('长时间检查完成');
  await expect(drawer.getByText(/harness/)).toHaveCount(0);
});

test('side questions answer in the panel only, survive a reload and say when the task is idle', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[longtask bash 60000 bg]]');
  await expect(page.getByText('已在后台启动')).toBeVisible();
  const side = await openPanel(rig, '侧边追问');
  await expect(page.getByRole('tab', { name: '侧边追问' })).toHaveText(
    '侧边追问',
  );
  const reopen = () =>
    groups(page).getByText('[[longtask bash 60000 bg]]').click();
  const ask = async (q: string) => {
    await side.getByRole('textbox', { name: '追问' }).fill(q);
    await side.getByRole('textbox', { name: '追问' }).press('Enter');
  };
  await ask('[[slowanswer]] 现在在做什么');
  await expect(side.getByText('思考中')).toBeVisible();
  await expect(side.getByRole('button', { name: '提问' })).toBeDisabled();
  await expect(
    side.getByText('侧边回答：[[slowanswer]] 现在在做什么（带着 0 条历史）'),
  ).toBeVisible({ timeout: 15_000 });
  await ask('还有呢');
  await expect(
    side.getByText('侧边回答：还有呢（带着 1 条历史）'),
  ).toBeVisible();
  await ask('[[refuse]] 再问');
  await expect(
    side.getByText(/^没有回答：side_question is not supported/),
  ).toBeVisible();

  const feed = page.locator('main');
  await expect(feed.getByText(/侧边回答/)).toHaveCount(0);
  await expect(feed.getByText('现在在做什么')).toHaveCount(0);
  await expect(
    page
      .locator('details.tool', { hasText: '运行 sleep 30' })
      .locator('summary .run'),
  ).toHaveText('后台运行中');

  await reloadToTasks(page);
  await reopen();
  await expect(
    side.getByText('侧边回答：还有呢（带着 1 条历史）'),
  ).toBeVisible();

  // After a restart Claude Code is not running; asking says so and starts nothing.
  await rig.stopRiftd();
  await rig.startRiftd();
  await reloadToTasks(page);
  await reopen();
  await expect(side.getByText('侧边回答：还有呢（带着 1 条历史）')).toBeVisible(
    {
      timeout: 15_000,
    },
  );
  await ask('现在呢');
  await expect(side.getByRole('alert')).toContainText('任务空闲时无法追问');
  await expect(side.getByRole('textbox', { name: '追问' })).toHaveValue(
    '现在呢',
  );
  await expect(side.locator('.sqitem')).toHaveCount(3);
});

// What the terminal panel shows; xterm draws its rows as DOM text.
const screen = (panel: Locator) => panel.locator('.xterm-rows');

async function run(rig: Rig, panel: Locator, cmd: string) {
  await panel.locator('.term-box').click();
  await rig.page.keyboard.type(cmd);
  await rig.page.keyboard.press('Enter');
}

test('the terminal runs commands in the project directory, keeps its shell while away, and closing the tab ends it', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[edits]]');
  await expect(page.getByText('改好了', { exact: true })).toBeVisible();
  const term = await openPanel(rig, '终端');
  await expect(term.getByRole('status')).toHaveCount(0, { timeout: 15_000 });
  await run(rig, term, 'pwd');
  await expect(screen(term)).toContainText(rig.workdir);
  await run(rig, term, 'export MARK=kept; echo "[$MARK]"');
  await expect(screen(term)).toContainText('[kept]');

  // Another task has its own panels; coming back finds the same shell and its output.
  await newTask(rig, '[[subagent]]');
  await expect(page.locator('.agent').getByText('已完成 · 1 步')).toBeVisible();
  await expect(page.getByRole('tabpanel', { name: '终端' })).toHaveCount(0);
  await groups(page).getByText('[[edits]]').click();
  const back = page.getByRole('tabpanel', { name: '终端' });
  await expect(screen(back)).toContainText('[kept]');
  await run(rig, back, 'echo "again[$MARK]"');
  await expect(screen(back)).toContainText('again[kept]');

  // Closing the tab ends the shell; the next terminal is a fresh one.
  // The sidebar stays open on the add-panel page, so 终端 is picked there rather than through the toggle.
  await page.getByRole('button', { name: '关闭终端' }).click();
  await expect(page.getByRole('tab', { name: '终端' })).toHaveCount(0);
  const add = page.getByRole('region', { name: '添加面板' });
  await expect(add).toBeVisible();
  await add.getByRole('button', { name: /^终端/ }).click();
  const fresh = page.getByRole('tabpanel', { name: '终端' });
  await expect(fresh.getByRole('status')).toHaveCount(0, { timeout: 15_000 });
  await run(rig, fresh, 'echo "fresh[$MARK]"');
  await expect(screen(fresh)).toContainText('fresh[]');
  await expect(screen(fresh)).not.toContainText('[kept]');
});

test('the terminal says why it cannot open and opens after 重试', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  await newTask(rig, '[[edits]]');
  await expect(page.getByText('改好了', { exact: true })).toBeVisible();
  const off = await riftdCall(r.socket, 'DELETE', '/v1/workdirs', {
    path: rig.workdir,
  });
  expect(off.status).toBe(200);
  const term = await openPanel(rig, '终端');
  await expect(term.getByRole('status')).toContainText(
    '项目目录已不在允许的工作目录里',
  );

  const on = await riftdCall(r.socket, 'POST', '/v1/workdirs', {
    path: rig.workdir,
  });
  expect(on.status).toBe(200);
  await term.getByRole('button', { name: '重试' }).click();
  await expect(term.getByRole('status')).toHaveCount(0, { timeout: 15_000 });
  await run(rig, term, 'pwd');
  await expect(screen(term)).toContainText(rig.workdir);
});

test('the composer picks Agent and model in one menu, and permission behind its icon', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  await newTask(rig, '[[model]]', '自动');
  await expect(
    page.locator('.say').filter({ hasText: '模型：' }),
  ).toBeVisible();

  const model = page.getByRole('button', { name: 'Agent 和模型', exact: true });
  await expect(model).toHaveText('Claude Code · 默认模型');
  await model.click();
  const menu = page.getByRole('menu', { name: 'Agent 和模型' });
  const agents = menu.getByRole('group', { name: 'Agent', exact: true });
  // Another agent's model is not simply taken: the menu says first what that comes to (decision 0267).
  await agents.getByRole('menuitemradio', { name: 'Antigravity' }).click();
  await menu.locator('.am-model').first().click();
  await expect(menu.getByText('换成 Antigravity 接着做？')).toBeVisible();
  await expect(menu.getByText('前面的对话会发给 Google')).toBeVisible();
  await expect(
    menu.getByRole('button', { name: '另开一个任务' }),
  ).toBeVisible();
  await agents.getByRole('menuitemradio', { name: 'Claude Code' }).click();
  await menu.getByRole('menuitemradio', { name: 'Claude Opus 4.6' }).click();
  await expect(menu).toHaveCount(0);
  await expect(model).toHaveText('Claude Code · Claude Opus 4.6');
  await page.getByLabel('消息', { exact: true }).fill('[[model]]');
  await page.getByLabel('消息', { exact: true }).press('Enter');
  await expect(
    page.locator('.say').filter({ hasText: '模型：claude-opus-4-6' }),
  ).toBeVisible();

  const perm = page.getByRole('button', { name: '权限模式' });
  await expect(perm).toHaveText('');
  await expect(perm).toHaveAttribute('title', /权限：自动/);
  await perm.click();
  await page.getByRole('menuitemradio', { name: '每次询问' }).click();
  await expect(perm).toHaveAttribute('title', /权限：每次询问/);
  await perm.click();
  await expect(
    page.getByRole('menuitemradio', { name: '每次询问' }),
  ).toHaveAttribute('aria-checked', 'true');
  await page.keyboard.press('Escape');
  await expect(page.getByRole('menu', { name: '权限模式' })).toHaveCount(0);
});

test('another agent goes on with a conversation, and the first comes back to it', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  await newTask(rig, '第一件事', '自动');
  await expect(
    page.locator('.say').filter({ hasText: '收到：第一件事' }),
  ).toBeVisible();
  const model = page.getByRole('button', { name: 'Agent 和模型', exact: true });
  const menu = page.getByRole('menu', { name: 'Agent 和模型' });
  const goTo = async (agent: string) => {
    await model.click();
    await menu
      .getByRole('group', { name: 'Agent', exact: true })
      .getByRole('menuitemradio', { name: agent })
      .click();
    await menu.locator('.am-model').first().click();
    await menu.getByRole('button', { name: '换过去' }).click();
    await expect(menu).toHaveCount(0);
    await expect(model).toContainText(agent);
  };
  const say = async (text: string) => {
    await page.getByLabel('消息', { exact: true }).fill(text);
    await page.getByLabel('消息', { exact: true }).press('Enter');
  };

  await goTo('Antigravity');
  const line = page.locator('.swline');
  await expect(line).toHaveText('从这里起由 Antigravity 接着做');
  await say('[[before]]');
  await expect(
    page.locator('.say').filter({ hasText: '用户：第一件事' }),
  ).toBeVisible();
  await expect(page.locator('.turn-end').last()).toContainText('Antigravity');
  await expect(page.locator('.turn-end').first()).toContainText('Claude Code');
  // What it was told can be looked at, and the whole of it.
  await line.getByRole('button', { name: '看交接内容' }).click();
  const told = page.getByRole('alertdialog', {
    name: '交给 Antigravity 的内容',
  });
  await expect(told.getByText('用户：第一件事')).toBeVisible();
  await told.getByRole('button', { name: /^完整原文/ }).click();
  const whole = page.getByRole('dialog', { name: '附件预览：完整原文.md' });
  await expect(whole.getByText('前面的对话原文')).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(whole).toHaveCount(0);
  await page.keyboard.press('Escape');
  await expect(told).toHaveCount(0);

  await goTo('Claude Code');
  await say('[[before]]');
  const back = page.locator('.say').filter({ hasText: '你离开这段对话以后' });
  await expect(back).toBeVisible();
  await expect(back).toContainText(/说过的话\s*用户：\[\[before\]\]/);
});

test('a task shows its folder and the branch it is on now', async () => {
  rig = await launch();
  const { page, workdir } = rig;
  const git = (...args: string[]) =>
    execFileSync('git', args, { cwd: workdir, stdio: 'pipe' });
  git('init', '-q');
  git('symbolic-ref', 'HEAD', 'refs/heads/dev');
  await newTask(rig, '你好');
  const head = page.locator('main .head');
  await expect(
    head.getByRole('button', {
      name: new RegExp(`^在哪里做：.*${path.basename(workdir)}，项目主文件夹$`),
    }),
  ).toBeVisible();
  await expect(head.getByTitle('当前分支：dev')).toBeVisible();

  git('symbolic-ref', 'HEAD', 'refs/heads/feature/next');
  await page.getByLabel('消息', { exact: true }).fill('[[steps]]');
  await page.getByLabel('消息', { exact: true }).press('Enter');
  await expect(head.getByTitle('当前分支：feature/next')).toBeVisible();
});

test('a new task can start in its own worktree from a chosen branch, and archiving can delete that worktree', async () => {
  const git = (cwd: string, ...args: string[]) =>
    execFileSync(
      'git',
      ['-c', 'user.name=e2e', '-c', 'user.email=e2e@example.com', ...args],
      { cwd, env: { ...process.env, GIT_CONFIG_GLOBAL: '/dev/null' } },
    );
  // The repo is ready before the app starts so the new-task page reads it once and sees main.
  rig = await launch({
    setup: (dir) => {
      git(dir, 'init', '-q', '-b', 'main');
      fs.writeFileSync(path.join(dir, 'a.txt'), 'one\n');
      git(dir, 'add', '-A');
      git(dir, 'commit', '-qm', 'init');
      git(dir, 'switch', '-q', '-c', 'dev');
      fs.writeFileSync(path.join(dir, 'dev.txt'), 'dev\n');
      git(dir, 'add', '-A');
      git(dir, 'commit', '-qm', 'dev');
      git(dir, 'switch', '-q', 'main');
    },
  });
  const { page, workdir } = rig;

  await openNewTask(page);
  await expect(
    page.getByRole('button', { name: '项目', exact: true }),
  ).toHaveAttribute('title', workdir);
  const wt = page.getByRole('checkbox', { name: /新建 worktree/ });
  await expect(wt).toBeEnabled({ timeout: 10_000 });
  await expect(wt).not.toBeChecked();
  await wt.check();
  const branch = page.getByLabel('新分支名');
  await expect(branch).toHaveValue(/^rift\/[0-9a-f]{6}$/);
  await branch.fill('rift/new');
  await page.getByRole('button', { name: '基于分支：main' }).click();
  const search = page.getByRole('textbox', { name: '搜索分支' });
  const rows = page
    .getByRole('listbox', { name: '分支', exact: true })
    .getByRole('option');
  await expect(search).toBeFocused();
  await expect(rows).toHaveCount(2);
  // dev has the later commit.
  await expect(rows).toHaveText([/^dev/, /^main/]);
  const order = page.getByLabel('分支排序');
  await expect(order).toHaveValue('recent');
  await order.selectOption('name');
  await expect(order).toHaveValue('name');
  await expect(search).toBeFocused();
  await search.fill('nope');
  await expect(page.getByText('没有匹配的分支')).toBeVisible();
  await search.fill('DE');
  await expect(rows).toHaveText(['dev']);
  await search.press('Enter');
  await expect(
    page.getByRole('button', { name: '基于分支：dev' }),
  ).toBeVisible();
  await page.getByLabel('要做的事').fill('[[pwd]]');
  await page.getByLabel('要做的事').press('Enter');

  const feed = page.locator('.feed');
  const cwd = feed.getByText(/^cwd: /);
  // The path comes in bit by bit.
  await expect(cwd).toHaveText(/rift-new$/, { timeout: 15_000 });
  const dir = (await cwd.textContent())!.slice('cwd: '.length).trim();
  expect(dir).toContain(path.join('Rift', 'worktrees'));
  expect(dir.endsWith('rift-new')).toBe(true);
  expect(fs.readFileSync(path.join(dir, 'dev.txt'), 'utf8')).toBe('dev\n');

  await expect(groups(page)).toHaveCount(1);
  const row = taskGroup(page, 'proj').locator('.item', {
    hasText: '[[pwd]]',
  });
  await expect(row.locator('.t-branch')).toHaveText('rift/new');

  await row.click({ button: 'right' });
  await page
    .getByRole('menu', { name: '任务操作' })
    .getByRole('menuitem', { name: '归档' })
    .click();
  const dialog = page.getByRole('alertdialog', { name: '归档「[[pwd]]」？' });
  await expect(dialog).toContainText('分支 rift/new 已经合并，会一起删除。');
  await dialog
    .getByRole('checkbox', { name: '同时删除 worktree 目录' })
    .check();
  await dialog.getByRole('button', { name: '归档并删除' }).click();
  await expect(dialog).toHaveCount(0);
  await expect.poll(() => fs.existsSync(dir)).toBe(false);
  // Nothing was committed on top of dev, so the branch goes too (decision 0138), a moment after the folder.
  await expect
    .poll(() => git(workdir, 'branch', '--list', 'rift/new').toString())
    .toBe('');
});

test('a chat forks straight into a new chat that shares its folder, as /branch does', async () => {
  rig = await launch();
  const { page } = rig;
  await openNewTask(page);
  await page.getByRole('button', { name: '项目', exact: true }).click();
  await page
    .getByRole('listbox', { name: '选择项目' })
    .getByRole('option', { name: '对话' })
    .click();
  await page.getByLabel('要做的事').fill('一');
  await page.getByLabel('要做的事').press('Enter');
  const feed = page.locator('.feed');
  const fork = feed.getByRole('button', { name: '从这一轮分叉' });
  await expect(fork).toBeEnabled({ timeout: 15_000 });
  await fork.click();
  await expect(page.getByRole('alertdialog')).toHaveCount(0);
  await expect(page.locator('.head .title')).toHaveText('一（分叉）', {
    timeout: 10_000,
  });
  const chats = taskGroup(page, '对话');
  await expect(chats.locator('.item')).toHaveCount(2);

  await page.getByLabel('消息', { exact: true }).fill('[[history]]');
  await page.getByLabel('消息', { exact: true }).press('Enter');
  await expect(feed.getByText('历史：一', { exact: true })).toBeVisible({
    timeout: 15_000,
  });

  await chats
    .locator('.item')
    .filter({ hasNotText: '分叉' })
    .click({ button: 'right' });
  await page
    .getByRole('menu', { name: '任务操作' })
    .getByRole('menuitem', { name: '归档' })
    .click();
  const dialog = page.getByRole('alertdialog');
  await expect(dialog).toContainText('还有 1 个对话在用这个文件夹');
  await dialog.getByRole('button', { name: '归档', exact: true }).click();
  await expect(chats.locator('.item')).toHaveCount(1);
});
