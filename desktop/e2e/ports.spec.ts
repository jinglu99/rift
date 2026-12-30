import { expect, type Page, test } from '@playwright/test';
import fs from 'node:fs';
import http from 'node:http';
import type net from 'node:net';
import path from 'node:path';
import type { Device, PortMap } from '../../shared/types';
import {
  type AddedDevice,
  launch,
  launchWeb,
  loginWeb,
  openNewTask,
  openSettings,
  pick,
  riftdCall,
  type Rig,
  type WebRig,
} from './launch';

let rig: Rig | WebRig | undefined;
const sites: http.Server[] = [];
test.afterEach(async () => {
  await rig?.close();
  rig = undefined;
  await Promise.all(sites.splice(0).map(stop));
});

const stop = (s: http.Server) =>
  new Promise((r) => {
    s.closeAllConnections();
    s.close(r);
  });

// serve starts a page; live makes it keep a connection for as long as it is shown, as one that reloads by itself does.
async function serve(live = false): Promise<{ s: http.Server; port: number }> {
  const s = http.createServer((req, res) => {
    if (req.url === '/live') {
      res.writeHead(200, { 'Content-Type': 'text/event-stream' });
      return void res.write('data: 1\n\n');
    }
    res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
    res.end(
      `<h1>商品页</h1>${live ? "<script>new EventSource('/live')</script>" : ''}`,
    );
  });
  sites.push(s);
  await new Promise<void>((r) => s.listen(0, '127.0.0.1', r));
  return { s, port: (s.address() as net.AddressInfo).port };
}

const button = (page: Page) => page.getByRole('button', { name: /^端口转发/ });
const panel = (page: Page) => page.getByRole('dialog', { name: '端口转发' });
const shot = (page: Page, name: string) =>
  page.screenshot({ path: test.info().outputPath(`${name}.png`) });

const deviceId = (page: Page, name: string) =>
  page.evaluate(async (n) => {
    const r = await window.rift.devices();
    return r.ok
      ? (r.data as Device[]).find((d) => d.info.name === n)!.info.device_id
      : '';
  }, name);
const openPort = (page: Page, device: string, port: number) =>
  page.evaluate(
    async ([d, p]) => {
      const r = await window.rift.openPort(d as string, p as number);
      return r.ok ? (r.data as PortMap).local_port : 0;
    },
    [device, port] as const,
  );

// onBox has a conversation on another device with the browser panel open beside it.
async function onBox(page: Page, box: AddedDevice) {
  const workdir = path.join(box.home, 'proj');
  fs.mkdirSync(workdir);
  const real = fs.realpathSync(workdir);
  expect(
    (await riftdCall(box.socket, 'POST', '/v1/workdirs', { path: real }))
      .status,
  ).toBe(200);
  await openSettings(page, '设备');
  await expect(page.getByRole('region', { name: 'box' })).toContainText(
    '空闲',
    { timeout: 20_000 },
  );
  await openNewTask(page);
  await pick(page, '执行设备', 'box');
  await expect(
    page.getByRole('button', { name: '项目', exact: true }),
  ).toHaveAttribute('title', real);
  await page.getByLabel('要做的事').fill('商品页加上评论');
  await page.getByLabel('要做的事').press('Enter');
  await expect(page.getByText('收到：商品页加上评论')).toBeVisible();
  await page.getByRole('button', { name: '右侧栏' }).click();
  await page
    .getByRole('region', { name: '添加面板' })
    .getByRole('button', { name: /^浏览器/ })
    .click();
  return page.getByRole('tabpanel', { name: '浏览器' });
}

test('the ports of other devices are listed beside the settings, closed there and opened again', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  const box = await r.network!.addDevice('box');
  await expect(button(page)).toHaveAccessibleName('端口转发');
  await button(page).click();
  await expect(panel(page)).toContainText('现在没有转发');
  await shot(page, 'empty');
  await page.keyboard.press('Escape');
  await expect(panel(page)).toHaveCount(0);

  const browser = await onBox(page, box);
  const shop = await serve(true);
  await browser.getByLabel('地址').fill(`localhost:${shop.port}`);
  await browser.getByLabel('地址').press('Enter');
  await expect(button(page)).toHaveAccessibleName('端口转发，1 个', {
    timeout: 20_000,
  });
  const quiet = await serve();
  const id = await deviceId(page, 'box');
  const moved = await openPort(page, id, quiet.port);
  expect(moved).not.toBe(quiet.port);

  await button(page).click();
  const list = panel(page).getByRole('list', { name: 'box' });
  const row = (port: number) =>
    list.getByRole('listitem').filter({ hasText: `端口 ${port}` });
  await expect(row(shop.port)).toContainText('任务：商品页加上评论');
  await expect(row(shop.port)).toContainText('有网页连着，不会自动关');
  await expect(row(quiet.port)).toContainText(
    `这台电脑的 ${quiet.port} 被占用，换成了 ${moved}`,
  );
  await expect(row(quiet.port)).toContainText('没有网页连着，30 分钟后自动关');
  await expect(row(quiet.port)).not.toContainText('任务：');
  await shot(page, 'two');

  // One is closed at once, and stays where it was to be opened again.
  await row(quiet.port)
    .getByRole('button', { name: /^关掉/ })
    .click();
  await expect(row(quiet.port)).toContainText('已关掉');
  await expect(button(page)).toHaveAccessibleName('端口转发，1 个');
  await row(quiet.port)
    .getByRole('button', { name: /^重新打开/ })
    .click();
  await expect(row(quiet.port)).toContainText('30 分钟后自动关');
  await expect(button(page)).toHaveAccessibleName('端口转发，2 个');

  // Its service has stopped: opening it says so instead of showing a page that does not load.
  await stop(quiet.s);
  await row(quiet.port)
    .getByRole('button', { name: /^打开/ })
    .click();
  await expect(row(quiet.port).getByRole('alert')).toContainText(
    '没连上：这个端口没有服务在运行',
  );
  await shot(page, 'stopped');

  // A page is being looked at, so closing them all asks first; Escape leaves only the question.
  await panel(page).getByRole('button', { name: '全部关掉' }).click();
  const ask = page.getByRole('alertdialog');
  await expect(ask).toContainText('关掉这台电脑上的 2 个转发？');
  await expect(ask).toContainText('「商品页加上评论」的网页正连着');
  await shot(page, 'ask');
  await page.keyboard.press('Escape');
  await expect(ask).toHaveCount(0);
  await expect(panel(page)).toBeVisible();
  await panel(page).getByRole('button', { name: '全部关掉' }).click();
  await ask.getByRole('button', { name: '只关没连着的 1 个' }).click();
  await expect(button(page)).toHaveAccessibleName('端口转发，1 个');
  await panel(page).getByRole('button', { name: '全部关掉' }).click();
  await ask.getByRole('button', { name: '全部关掉' }).click();
  await expect(button(page)).toHaveAccessibleName('端口转发');

  // Its task is a click away, and what was closed is forgotten with the panel.
  await row(shop.port)
    .getByRole('button', { name: /^重新打开/ })
    .click();
  await openNewTask(page);
  await expect(panel(page)).toHaveCount(0);
  await button(page).click();
  await expect(list.getByRole('listitem')).toHaveCount(1);
  await row(shop.port)
    .getByRole('button', { name: /^任务/ })
    .click();
  await expect(panel(page)).toHaveCount(0);
  await expect(page.locator('.main > .head .title')).toHaveText(
    '商品页加上评论',
  );
});

test('with no more room the browser panel leads to the list, also with the sidebar folded', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  const box = await r.network!.addDevice('box');
  const browser = await onBox(page, box);
  const id = await deviceId(page, 'box');
  for (let i = 0; i < 16; i++)
    expect(await openPort(page, id, (await serve()).port)).toBeGreaterThan(0);
  await expect(button(page)).toHaveAccessibleName('端口转发，16 个');
  await page.getByRole('button', { name: '收起左侧栏' }).click();
  const last = await serve();
  await browser.getByLabel('地址').fill(`localhost:${last.port}`);
  await browser.getByLabel('地址').press('Enter');
  await expect(browser.getByRole('alert')).toContainText('最多 16 个');
  await browser.getByRole('button', { name: '查看端口转发' }).click();
  await expect(panel(page)).toContainText('16 个，已经满了');
  await shot(page, 'full');
  // Nothing is connected, so nothing is asked.
  await panel(page).getByRole('button', { name: '全部关掉' }).click();
  await expect(panel(page)).not.toContainText('已经满了');
  await expect(page.getByRole('alertdialog')).toHaveCount(0);
  await browser.getByRole('button', { name: '刷新' }).click();
  await expect(panel(page)).toHaveCount(0);
  await expect(browser.getByRole('alert')).toHaveCount(0);
});

test('what any of the devices opened to others stands in the list and is taken back there', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  const box = await r.network!.addDevice('box');
  const account = '/v1/account/server';
  const invite = await riftdCall(
    box.socket,
    'POST',
    `${account}/admin/invites`,
    {
      display_name: 'Amy',
    },
  );
  await r.network!.addDevice('laptop', {
    invite_link: (invite.data as { link: string }).link,
    login: 'amy',
    password: 'amy password',
  });
  const users = await riftdCall(box.socket, 'GET', `${account}/users`);
  const amy = (users.data as { user_id: string; login: string }[]).find(
    (u) => u.login === 'amy',
  )!.user_id;
  const info = await riftdCall(box.socket, 'GET', '/v1/info');
  const id = (info.data as { device_id: string }).device_id;
  const shareDir = path.join(box.home, 'Rift', 'amy');
  fs.mkdirSync(shareDir, { recursive: true });
  const share = await riftdCall(
    box.socket,
    'PUT',
    `${account}/devices/${id}/shares`,
    { user_id: amy, workdirs: [shareDir] },
  );
  expect(share.status).toBe(200);
  await expect
    .poll(
      async () =>
        (
          await riftdCall(box.socket, 'PUT', '/v1/port-grants', {
            port: 3000,
            user_id: amy,
          })
        ).status,
      { timeout: 20_000 },
    )
    .toBe(200);

  await button(page).click();
  const others = panel(page).getByRole('region', { name: '别人能看到的' });
  await expect(others).toContainText('box的 3000', { timeout: 30_000 });
  await expect(others).toContainText('Amy能打开，还有 24 小时自动收回');
  await expect(button(page)).toHaveAccessibleName(
    '端口转发，1 个网页开放给了别人',
  );
  await shot(page, 'others');
  await others.getByRole('button', { name: '收回 Amy 的 box 3000' }).click();
  await expect(panel(page)).toContainText('没有开放给别人的网页');
  const left = await riftdCall(box.socket, 'GET', '/v1/port-grants');
  expect((left.data as { grants: unknown[] }).grants).toEqual([]);
});

test('the web app has no ports of its own and says how it opens pages', async () => {
  const r = await launchWeb();
  rig = r;
  const { page } = r;
  await loginWeb(page);
  await button(page).click();
  await expect(panel(page)).toContainText('网页版不用端口转发');
  await expect(panel(page)).toContainText('服务端能看到网页内容');
  await expect(panel(page)).toContainText('没有开放给别人的网页');
  await expect(panel(page).getByRole('button')).toHaveCount(0);
  await shot(page, 'web');
});
