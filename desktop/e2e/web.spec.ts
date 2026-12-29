import fs from 'node:fs';
import http from 'node:http';
import type net from 'node:net';
import path from 'node:path';
import { expect, type Page, test } from '@playwright/test';
import {
  admin,
  launchWeb,
  loginWeb,
  openNewTask,
  openSettings,
  riftdCall,
  pick,
  pickModel,
  pressAtCommit,
  startFakeAnthropic,
  taskGroup,
} from './launch';

let close: (() => Promise<void>) | undefined;
test.afterEach(async () => {
  await close?.();
  close = undefined;
});

test('the web app signs in, runs and approves a task on a device, opens its terminal, and signs out', async () => {
  const rig = await launchWeb();
  close = rig.close;
  const { page } = rig;

  const form = page.getByRole('form', { name: '登录' });
  await expect(form.getByLabel('服务端地址')).toHaveCount(0);
  await expect(form.getByText('我有邀请链接')).toHaveCount(0);
  await form.getByLabel('登录名').fill(admin.login);
  await form.getByLabel('密码').fill('not the password');
  await form.getByRole('button', { name: '登录' }).click();
  await expect(form.getByRole('alert')).toHaveText('登录名或密码不对');
  await loginWeb(page);

  // No "this device" anywhere: the task starts on box, in box's project.
  await openNewTask(page);
  await expect(
    page.getByRole('button', { name: '执行设备', exact: true }),
  ).toContainText('box', {
    timeout: 15_000,
  });
  await expect(
    page.getByRole('button', { name: '项目', exact: true }),
  ).toHaveAttribute('title', rig.workdir, { timeout: 20_000 });
  await pick(page, '权限模式', '每次询问');
  await page.getByLabel('要做的事').fill('[[bash go test ./...]]');
  await page.getByLabel('要做的事').press('Enter');

  const group = taskGroup(page, 'proj');
  await expect(taskGroup(page, '等你处理')).toContainText('想执行命令');
  // The sidebar hears of the request before the task view shows it, and ⌘↵ answers the card.
  await expect(page.getByRole('region', { name: '权限确认' })).toBeVisible();
  await page.keyboard.press('Meta+Enter');
  await expect(group.locator('.ic.done')).toHaveCount(1, {
    timeout: 15_000,
  });
  await page.getByText('运行 go test ./...').click();
  await expect(page.getByText('ok: go test ./...')).toBeVisible();
  // A reload brings the list back first; opening the task loads its conversation from box.
  await page.reload();
  await group.getByText('[[bash go test ./...]]').click({ timeout: 30_000 });
  await page.getByText('运行 go test ./...').click();
  await expect(page.getByText('ok: go test ./...')).toBeVisible();
  const onBox = await riftdCall(rig.box.socket, 'GET', '/v1/tasks');
  expect((onBox.data as unknown[]).length).toBe(1);

  // The terminal runs on box, through the server.
  await page.getByRole('button', { name: '右侧栏' }).click();
  await page
    .getByRole('region', { name: '添加面板' })
    .getByRole('button', { name: /^终端/ })
    .click();
  const term = page.getByRole('tabpanel', { name: '终端' });
  await expect(term.getByRole('status')).toHaveCount(0, { timeout: 15_000 });
  await term.locator('.term-box').click();
  await page.keyboard.type('pwd');
  await page.keyboard.press('Enter');
  await expect(term.locator('.xterm-rows')).toContainText(rig.workdir);

  // Settings has nothing about a computer of its own.
  await openSettings(page, '账号');
  await expect(
    page.getByRole('navigation', { name: '设置分类' }),
  ).not.toContainText('本机后台服务');
  const acct = page.getByRole('region', { name: '账号' });
  await expect(acct).toContainText(admin.login);
  await acct.getByRole('button', { name: '退出登录' }).click();
  await acct
    .getByRole('alertdialog', { name: '退出登录' })
    .getByRole('button', { name: '退出登录' })
    .click();
  await expect(form).toBeVisible();
  await page.reload();
  await expect(form).toBeVisible({ timeout: 30_000 });
});

test('the web app gives its browser tab and the home screen an icon, before anyone signs in', async () => {
  const rig = await launchWeb({ withDevice: false });
  close = rig.close;
  // Loading them as images holds them to the same Content-Security-Policy as the browser's own request.
  const icons = await rig.page.evaluate(() =>
    Promise.all(
      [...document.querySelectorAll<HTMLLinkElement>('link[rel$="icon"]')].map(
        async (link) => {
          const img = new Image();
          img.src = link.href;
          await img.decode();
          return `${link.rel} ${link.sizes.value} ${img.naturalWidth}`;
        },
      ),
    ),
  );
  expect(icons).toEqual([
    'icon 16x16 16',
    'icon 32x32 32',
    'icon 192x192 192',
    'apple-touch-icon 180x180 180',
  ]);
});

test('the web app keeps the login page, and what was typed there, while rift-server does not answer', async () => {
  const rig = await launchWeb({ withDevice: false });
  close = rig.close;
  const { page } = rig;
  const form = page.getByRole('form', { name: '登录' });
  await form.getByLabel('登录名').fill(admin.login);
  await form.getByLabel('密码').fill('whatever');
  await page.route('**/web/api/**', (r) => r.abort());
  await form.getByRole('button', { name: '登录' }).click();
  await expect(form.getByRole('alert')).toHaveText('连不上 Rift 服务端');
  // Longer than it takes to count the connection as lost.
  await page.waitForTimeout(6_000);
  await expect(form.getByLabel('登录名')).toHaveValue(admin.login);
  await page.unroute('**/web/api/**');
  await loginWeb(page);
});

// A permission card can be on the task page the moment it first shows, when its events arrived together; ⌘↵
// pressed that soon, with the input not focused yet, still has to approve it.
test('the web app answers ⌘↵ on a permission card as soon as it is committed', async () => {
  const rig = await launchWeb();
  close = rig.close;
  const { page } = rig;

  await loginWeb(page);
  await openNewTask(page);
  await expect(
    page.getByRole('button', { name: '执行设备', exact: true }),
  ).toContainText('box', { timeout: 15_000 });
  await expect(
    page.getByRole('button', { name: '项目', exact: true }),
  ).toHaveAttribute('title', rig.workdir, { timeout: 20_000 });
  await pick(page, '权限模式', '每次询问');
  await pressAtCommit(page, '[aria-label="权限确认"]', 'Enter');
  await page.getByLabel('要做的事').fill('[[bash go test ./...]]');
  await page.getByLabel('要做的事').press('Enter');
  await expect(taskGroup(page, 'proj').locator('.ic.done')).toHaveCount(1, {
    timeout: 15_000,
  });
});

test('the web app starts a task on a model provider the device already has, and manages providers without keys', async () => {
  const key = 'sk-e2e-web';
  const fake = await startFakeAnthropic(key);
  const rig = await launchWeb();
  close = async () => {
    await rig.close();
    await fake.stop();
  };
  const { page } = rig;
  const made = await riftdCall(rig.box.socket, 'POST', '/v1/providers', {
    kind: 'api_anthropic',
    name: '公司网关',
    base_url: fake.url,
    models: [{ id: 'claude-sonnet-fake' }],
    api_key: key,
    sharing: 'custom',
    revision: 0,
  });
  expect(made.status).toBe(200);
  const provider = (made.data as { provider: { id: string } }).provider.id;
  await loginWeb(page);

  await openNewTask(page);
  await expect(
    page.getByRole('button', { name: '项目', exact: true }),
  ).toHaveAttribute('title', rig.workdir, { timeout: 20_000 });
  await pickModel(page, 'Claude Code', 'claude-sonnet-fake', '公司网关');
  await expect(
    page.getByText('Agent 使用模型供应商「公司网关」'),
  ).toBeVisible();
  await page.getByLabel('要做的事').fill('[[apimessage]]');
  await page.getByLabel('要做的事').press('Enter');
  await expect(page.locator('.say').last()).toContainText('模型请求：200', {
    timeout: 20_000,
  });

  // The web shows the same providers as the desktop, read through the online device, and changes how a device
  // reaches one there; a key is never typed in here, nor a provider added (decision 0110).
  await openSettings(page, '模型供应商');
  const section = page.getByRole('region', { name: '模型供应商' });
  const card = section.getByLabel('供应商 公司网关');
  await expect(card).toBeVisible({ timeout: 20_000 });
  await expect(section).toContainText(
    '网页版可以查看和修改供应商，但不能添加供应商或填写密钥',
  );
  await expect(
    section.getByRole('button', { name: '添加供应商' }),
  ).toBeDisabled();
  // The status line, not the menu's own choices, says how box reaches it.
  const route = card.getByLabel('box 的连接方式').locator('.pv-dm');
  await expect(route).toHaveText('本机直连 · 这台已有密钥');
  await card.getByLabel('box 怎么使用').selectOption('off');
  await expect(route).toHaveText(
    '不使用 · 这台已有密钥 · 这台设备已关闭这个供应商',
  );
  await card.getByLabel('box 怎么使用').selectOption('direct');
  await expect(route).toHaveText('本机直连 · 这台已有密钥');

  // Agent settings read box's models and providers on the web as on the desktop, and save a default on one.
  await openSettings(page, 'Agent 配置');
  const agents = page.getByRole('region', { name: 'Agent 配置' });
  await expect(
    agents.getByLabel('设备', { exact: true }).locator('option:checked'),
  ).toHaveText('box');
  const models = agents.getByRole('region', { name: '模型', exact: true });
  await models
    .getByLabel('默认模型')
    .selectOption(`${provider}\nclaude-sonnet-fake`);
  await models.getByRole('button', { name: '保存' }).click();
  await expect(models.getByText('已保存')).toBeVisible();
  await openSettings(page, '模型供应商');

  // Editing goes; the key field does not take one.
  await card.getByRole('button', { name: '编辑' }).click();
  const edit = page.getByRole('form', { name: '编辑供应商' });
  await expect(edit.getByLabel('密钥', { exact: true })).toBeDisabled();
  await expect(edit).toContainText('网页版不能填写密钥');
  await edit.getByRole('button', { name: '取消' }).click();
});

test('the web app adds a project on a device by browsing its folders', async () => {
  const rig = await launchWeb();
  close = rig.close;
  const { page } = rig;
  fs.mkdirSync(path.join(rig.box.home, 'site', 'docs'), { recursive: true });
  const site = fs.realpathSync(path.join(rig.box.home, 'site'));
  await loginWeb(page);

  await openSettings(page, '项目');
  const box = page.getByRole('group', { name: 'box 的项目' });
  await expect(box).toContainText('proj', { timeout: 20_000 });
  await box.getByRole('button', { name: '在 box 上添加项目' }).click();
  const dialog = page.getByRole('dialog', { name: '在「box」上添加项目' });
  const folders = dialog.getByRole('list', { name: '文件夹' });
  // It starts at box's home folder; going in and back up works like a file browser.
  await folders.getByRole('button', { name: 'site' }).click();
  await expect(folders.getByRole('button', { name: 'docs' })).toBeVisible();
  await dialog.getByRole('button', { name: '上一级' }).click();
  await expect(folders.getByRole('button', { name: 'proj' })).toBeVisible();
  await folders.getByRole('button', { name: 'site' }).click();
  await expect(dialog.getByText(site, { exact: true })).toBeVisible();
  await dialog.getByRole('button', { name: '添加这个文件夹' }).click();
  await expect(dialog).toHaveCount(0);
  await expect(box.getByRole('button', { name: /^site/ })).toBeVisible();
  const dirs = await riftdCall(rig.box.socket, 'GET', '/v1/workdirs');
  expect(dirs.data).toContain(site);

  // A new task on box can add one from the project menu too.
  await openNewTask(page);
  await page.getByRole('button', { name: '项目', exact: true }).click();
  await page
    .getByRole('listbox', { name: '选择项目' })
    .getByRole('option', { name: '添加项目…' })
    .click();
  await expect(
    page.getByRole('dialog', { name: '在「box」上添加项目' }),
  ).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog')).toHaveCount(0);
});

test('with no device online, a new task says where to get one', async () => {
  const rig = await launchWeb({ withDevice: false });
  close = rig.close;
  const { page } = rig;
  await loginWeb(page);
  await openNewTask(page);
  await expect(page.getByText('现在没有在线的设备')).toBeVisible();
});

// Chrome drops a page's path from the address bar in the sandbox, so this also covers routers (decision 0168).
test('the web app opens a page served on a device in a tab of its own, out of reach of the login', async () => {
  const site = http.createServer((req, res) => {
    if (req.url === '/app.js') {
      res.writeHead(200, { 'Content-Type': 'text/javascript' });
      return res.end(`
        const show = () => { document.querySelector('h1').textContent = window.location.pathname; };
        show();
        document.querySelector('button').onclick = () => { history.pushState(null, '', '/two'); show(); };
        fetch('/api').then((r) => r.text()).then((t) => { document.querySelector('p').textContent = t; });
      `);
    }
    if (req.url === '/api') return res.end(`api ${req.headers.host}`);
    res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
    res.end(
      '<h1></h1><p></p><button>走</button><script src="/app.js"></script>',
    );
  });
  await new Promise<void>((r) => site.listen(0, '127.0.0.1', r));
  const port = (site.address() as net.AddressInfo).port;
  const rig = await launchWeb();
  close = async () => {
    await rig.close();
    site.closeAllConnections();
    await new Promise((r) => site.close(r));
  };
  const { page } = rig;
  await loginWeb(page);
  await openNewTask(page);
  await expect(
    page.getByRole('button', { name: '项目', exact: true }),
  ).toHaveAttribute('title', rig.workdir, { timeout: 20_000 });
  await page.getByLabel('要做的事').fill('预览');
  await page.getByLabel('要做的事').press('Enter');
  await expect(page.getByText('收到：预览')).toBeVisible();
  await page.getByRole('button', { name: '右侧栏' }).click();
  await page
    .getByRole('region', { name: '添加面板' })
    .getByRole('button', { name: /^浏览器/ })
    .click();
  const panel = page.getByRole('tabpanel', { name: '浏览器' });
  await expect(panel).toContainText('服务端能看到网页内容');
  const open = panel.getByRole('button', { name: '在新标签页打开' });
  await panel.getByLabel('地址').fill('localhost:1');
  await open.click();
  await expect(panel.getByRole('alert')).toContainText('没有服务在运行');

  await panel.getByLabel('地址').fill(`localhost:${port}/one`);
  const popup = page.context().waitForEvent('page');
  await open.click();
  const tab = await popup;
  await expect(tab.locator('h1')).toHaveText('/one', { timeout: 20_000 });
  await expect(tab.locator('p')).toHaveText(`api localhost:${port}`);
  await tab.getByRole('button', { name: '走' }).click();
  await expect(tab.locator('h1')).toHaveText('/two');
  await tab.reload();
  await expect(tab.locator('h1')).toHaveText('/two');
  expect(await tab.evaluate(() => [self.origin, window.opener])).toEqual([
    'null',
    null,
  ]);
  await tab.close();
});

// cramped names what of a settings page cannot be read or reached: words in a column of a few characters, a control that
// sticks out of its card or the window, and words that run below a control.
const cramped = (page: Page) =>
  page.evaluate(() => {
    const bad: string[] = [];
    const meets = (a: DOMRect, b: DOMRect) =>
      Math.min(a.right, b.right) - Math.max(a.left, b.left) > 1 &&
      Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top) > 1;
    const seen = (r: DOMRect) => r.width > 0 && r.height > 0;
    const root = document.querySelector('.page')!;
    for (const el of root.querySelectorAll('button, input, select, .pv-seg')) {
      const r = el.getBoundingClientRect();
      if (!seen(r)) continue;
      const card = el.closest('.grp, .boss-start')?.getBoundingClientRect();
      const name = el.getAttribute('aria-label') || el.textContent;
      if (r.right > innerWidth || (card && r.right > card.right + 1))
        bad.push(`out: ${name}`);
    }
    for (const el of root.querySelectorAll<HTMLElement>('*')) {
      const own = [...el.childNodes].filter(
        (n) => n.nodeType === Node.TEXT_NODE && n.textContent!.trim(),
      );
      if (own.length === 0 || el.closest('button, select, textarea')) continue;
      const lines = own.flatMap((n) => {
        const range = document.createRange();
        range.selectNodeContents(n);
        return [...range.getClientRects()].filter(seen);
      });
      const text = el.textContent!.trim();
      const wide = Math.max(0, ...lines.map((l) => l.width));
      const size = parseFloat(getComputedStyle(el).fontSize);
      const rows = new Set(lines.map((l) => Math.round(l.top))).size;
      if (rows > 2 && wide < 6 * size) bad.push(`narrow: ${text}`);
      for (const c of el
        .closest('.gr')
        ?.querySelectorAll('button, input, select') ?? [])
        if (lines.some((l) => meets(l, c.getBoundingClientRect())))
          bad.push(`below a control: ${text}`);
    }
    return bad;
  });

test('settings can be read and used in a browser as narrow as a phone', async () => {
  test.setTimeout(120_000);
  const rig = await launchWeb();
  close = rig.close;
  const { page, box, workdir } = rig;
  await riftdCall(box.socket, 'POST', '/v1/tasks', {
    agent: 'claude-code',
    workdir,
    permission_mode: 'ask',
    prompt: '会员中心换一版首页',
    client_msg_id: 'm1',
  });
  await loginWeb(page);
  await openSettings(page, '总管');
  await page.getByRole('button', { name: '展开没有总管的项目' }).click();
  await page.getByRole('button', { name: 'proj归小北' }).click();
  await page.getByRole('button', { name: '让小北开始工作' }).click();
  await expect(page.locator('.head .title')).toHaveText('小北');

  const fits = async () => {
    for (const width of [390, 360]) {
      await page.setViewportSize({ width, height: 800 });
      await expect.poll(() => cramped(page)).toEqual([]);
    }
    await page.setViewportSize({ width: 1280, height: 800 });
  };
  for (const [category, there] of [
    ['通用', '“最近”保留多久'],
    ['界面', '浅色模式'],
    ['项目', '添加项目…'],
    ['任务和对话', '会员中心换一版首页'],
    ['Agent 配置', '默认推理强度'],
    ['总管', '小北在工作'],
    ['模型供应商', '设备上登录的 Agent 账号'],
    ['记忆', '让 Agent 使用记忆'],
  ])
    await test.step(category, async () => {
      await openSettings(page, category);
      const words = page.locator('.page').getByText(there).first();
      await expect(words).toBeVisible({ timeout: 20_000 });
      // An open one is called something else, so the next is the first.
      const shut = page.getByRole('button', { name: /^展开：/ });
      for (let n = await shut.count(); n > 0; n--) {
        await shut.first().click();
        await expect(shut).toHaveCount(n - 1);
      }
      await fits();
      // What a page is for is still there: the name of a task, and which device is shown.
      await page.setViewportSize({ width: 360, height: 800 });
      await expect(words).toBeVisible();
      await page.setViewportSize({ width: 1280, height: 800 });
    });
  await openSettings(page, '设备');
  await page.locator('.drow').first().click();
  await expect(
    page
      .getByText('插着电源时保持唤醒')
      .or(page.getByText('对话文件夹'))
      .first(),
  ).toBeVisible({ timeout: 20_000 });
  await fits();
  await openSettings(page, '项目');
  await page.locator('.prow').first().click();
  await expect(page.getByText('继承设备默认').first()).toBeVisible({
    timeout: 20_000,
  });
  await fits();
});
