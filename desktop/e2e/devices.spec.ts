import { expect, test } from '@playwright/test';
import fs from 'node:fs';
import path from 'node:path';
import {
  launch,
  riftdCall,
  openNewTask,
  openSettings,
  pageTitle,
  pick,
  taskGroup,
} from './launch';

let close: (() => Promise<void>) | undefined;
test.afterEach(async () => {
  await close?.();
  close = undefined;
});

test('settings shows how this device is doing', async () => {
  const rig = await launch();
  close = rig.close;
  const { page } = rig;
  await openSettings(page, '设备');

  const devices = page.getByRole('region', { name: '设备运行状态' });
  const me = devices.locator('.drow').first();
  await expect(me).toContainText('本机');
  await expect(me).toContainText('CPU');
  await expect(me).toContainText('空闲');
  await expect(devices.locator('.dsum')).toHaveText('1台在线');
  await expect(page.getByText('添加手机')).toHaveCount(0);
});

test('a logged-in device shows up online, and offline after it stops', async () => {
  const rig = await launch();
  close = rig.close;
  const { page } = rig;
  const box = await rig.network!.addDevice('box');

  await openSettings(page, '设备');
  const card = page.getByRole('region', { name: 'box' });
  await expect(card).toContainText('空闲', { timeout: 20_000 });
  await expect(page.getByRole('region', { name: 'desk' })).toContainText(
    '本机',
  );
  const counts = page.locator('.dsum');
  await expect(counts).toHaveText('2台在线');
  // The sidebar offers to show only one of them.
  await page.getByRole('button', { name: '关闭设置' }).click();
  await expect(
    page.getByRole('group', { name: '只看一台设备' }).getByRole('button'),
  ).toHaveText(['全部', '本机', 'box']);
  await openSettings(page, '设备');

  await box.stop();
  await expect(card).toContainText('离线', { timeout: 20_000 });
  await expect(counts).toHaveText('1台在线1台离线');
});

test('devices that do not fit in the sidebar are in a menu at the end of the row', async () => {
  const rig = await launch();
  close = rig.close;
  const { page } = rig;
  await rig.network!.addDevice('build-server-1');
  await rig.network!.addDevice('build-server-2');
  const row = page.getByRole('group', { name: '只看一台设备' });
  const more = row.getByRole('button', { name: /^其他 \d 台设备$/ });
  await expect(more).toBeVisible({ timeout: 20_000 });
  const last = row.getByRole('button', { name: 'build-server-2' });
  await expect(last).toBeHidden();

  await more.click();
  await page
    .getByRole('menu', { name: '其他设备' })
    .getByRole('menuitem', { name: 'build-server-2' })
    .click();
  // The picked one takes the place of another.
  await expect(last).toHaveAttribute('aria-pressed', 'true');
  await expect(
    row.getByRole('button', { name: 'build-server-1' }),
  ).toBeHidden();
  await expect(more).toBeVisible();

  await row.getByRole('button', { name: '全部' }).click();
  await expect(last).toBeHidden();
});

test("another device's page renames it, runs a provider there directly, and the topology shows how it is reached", async () => {
  const rig = await launch();
  close = rig.close;
  const { page } = rig;
  const box = await rig.network!.addDevice('box');
  const made = await riftdCall(rig.socket, 'POST', '/v1/providers', {
    kind: 'api_anthropic',
    name: '公司网关',
    base_url: 'http://127.0.0.1:9/anthropic',
    models: [{ id: 'claude-sonnet-fake' }],
    api_key: 'sk-e2e-devices',
    sharing: 'relay',
    revision: 0,
  });
  expect(made.status).toBe(200);
  const provider = (made.data as { provider: { id: string } }).provider.id;
  // Set device by device from here on, box goes on through desk.
  const custom = await riftdCall(
    rig.socket,
    'PUT',
    `/v1/providers/${provider}`,
    {
      kind: 'api_anthropic',
      name: '公司网关',
      base_url: 'http://127.0.0.1:9/anthropic',
      models: [{ id: 'claude-sonnet-fake' }],
      sharing: 'custom',
      revision: 1,
    },
  );
  expect(custom.status).toBe(200);

  await openSettings(page, '设备');
  await page.getByRole('button', { name: '打开 box' }).click();
  await expect(pageTitle(page)).toHaveText('box');

  // Box goes through desk until told to call the address itself, which is when the key is sent there.
  const detail = page.getByRole('region', { name: '设备详情' });
  const route = detail.getByLabel('公司网关 的连接方式').locator('.pv-dm');
  await expect(route).toHaveText('经 desk 转发', { timeout: 20_000 });
  await detail.getByLabel('公司网关 怎么使用').selectOption('direct');
  await expect(route).toHaveText(/^本机直连/);
  const states = await riftdCall(box.socket, 'GET', '/v1/providers');
  const mine = (
    states.data as {
      providers: { provider: { id: string }; self: { mode: string } }[];
    }
  ).providers.find((v) => v.provider.id === provider);
  expect(mine?.self.mode).toBe('direct');

  // A name that is too long is refused in place; a good one renames the device everywhere.
  await detail.getByRole('button', { name: '改名' }).click();
  const name = detail.getByLabel('设备名');
  await name.fill('x'.repeat(41));
  await name.press('Enter');
  await expect(detail).toContainText('设备名要 1–40 个字符');
  await name.fill('gpu-box');
  await name.press('Enter');
  await expect(pageTitle(page)).toHaveText('gpu-box');
  await page.getByRole('button', { name: '返回设备' }).click();
  await expect(page.getByRole('region', { name: 'gpu-box' })).toBeVisible({
    timeout: 20_000,
  });

  // The topology draws desk in the middle and gpu-box on the right under the way desk reaches it.
  await page
    .getByRole('radiogroup', { name: '显示方式' })
    .getByRole('radio', { name: '拓扑' })
    .click();
  const topo = page.getByRole('region', { name: '设备连接拓扑' });
  await expect(topo).toContainText('desk');
  await expect(topo).toContainText('本机');
  await expect(topo).toContainText('gpu-box');
  await expect(topo).toContainText(
    /(点对点|Tailscale 中转|服务端中转) · \d+ ms/,
  );

  // Each online node says where it is. The address is a control of its own beside the node: with the mouse or the
  // keyboard it copies and leaves the device closed, while the node still opens it.
  type Reported = {
    local: boolean;
    info: { name: string; addresses?: { ip: string }[] | null };
  };
  const reported = async (pick: (d: Reported) => boolean) => {
    const list = (await riftdCall(rig.socket, 'GET', '/v1/devices'))
      .data as Reported[];
    return (list.find(pick)?.info.addresses ?? []).map((a) => a.ip);
  };
  const boxAddresses = await reported((d) => d.info.name === 'gpu-box');
  const myAddresses = await reported((d) => d.local);
  const myName = 'desk'; // the name launch gives the local device
  expect(boxAddresses.length).toBeGreaterThan(0);
  expect(myAddresses.length).toBeGreaterThan(0);
  const startsWith = (ip: string) => new RegExp(`^${ip.replace(/\./g, '\\.')}`);
  // Both devices run on this machine and so report the same address: each address control names its device.
  const gpuAddress = topo.getByRole('button', {
    name: `复制 gpu-box 的地址 ${boxAddresses[0]}`,
  });
  await expect(gpuAddress).toHaveText(boxAddresses[0], { timeout: 20_000 });
  await expect(
    topo.getByRole('button', {
      name: `复制 ${myName} 的地址 ${myAddresses[0]}`,
    }),
  ).toHaveText(myAddresses[0]);
  await gpuAddress.click();
  await expect(gpuAddress).toHaveText('已复制');
  // Once the moment of feedback has passed, the keyboard does the same.
  await expect(gpuAddress).toHaveText(boxAddresses[0]);
  await gpuAddress.focus();
  await page.keyboard.press('Enter');
  await expect(gpuAddress).toHaveText('已复制');
  await expect(topo).toBeVisible();

  // Its page lists every address it reported, each one there to click for a copy.
  await topo.getByRole('button', { name: '打开 gpu-box' }).click();
  await expect(pageTitle(page)).toHaveText('gpu-box');
  const chips = detail.locator('.ip-row .ip');
  await expect(detail.locator('.ip-row')).toContainText('IP 地址');
  await expect(chips).toHaveText(boxAddresses.map(startsWith));
  await chips.first().click();
  await expect(chips.first()).toHaveClass(/\bdone\b/);

  // Offline devices sit on the left and can be folded away.
  await page.getByRole('button', { name: '返回设备' }).click();
  await box.stop();
  await page
    .getByRole('radiogroup', { name: '显示方式' })
    .getByRole('radio', { name: '拓扑' })
    .click();
  await expect(topo).toContainText('离线', { timeout: 20_000 });
  await topo.getByRole('button', { name: '收起离线设备' }).click();
  await expect(topo).not.toContainText('gpu-box');
  await expect(
    topo.getByRole('button', { name: '显示离线设备（1 台）' }),
  ).toBeVisible();
});

test('a task runs on another device, chosen as the execution device, and its terminal opens there', async () => {
  const rig = await launch();
  close = rig.close;
  const { page } = rig;
  const box = await rig.network!.addDevice('box');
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

  // A device opens its own page, and its projects lead to the project page.
  await page.getByRole('button', { name: '打开 box' }).click();
  await expect(pageTitle(page)).toHaveText('box');
  const detail = page.getByRole('region', { name: '设备详情' });
  await expect(detail).toContainText('在线');
  await detail.getByRole('button', { name: /^proj/ }).click();
  await expect(page.locator('.head .title:visible')).toHaveText('proj');
  await expect(page.locator('.head .head-sub')).toHaveText('box');
  await expect(page.getByRole('button', { name: '在访达中显示' })).toHaveCount(
    0,
  );
  await page.getByRole('button', { name: '返回项目' }).click();
  await expect(page.getByRole('group', { name: 'box 的项目' })).toContainText(
    'proj',
  );

  await openNewTask(page);
  await pick(page, '执行设备', 'box');
  await expect(
    page.getByRole('button', { name: '项目', exact: true }),
  ).toHaveAttribute('title', real);
  await pick(page, '权限模式', '每次询问');
  await page.getByLabel('要做的事').fill('[[bash go test ./...]]');
  await page.getByLabel('要做的事').press('Enter');

  const needsMe = taskGroup(page, '等你处理');
  await expect(needsMe).toContainText('想执行命令');
  await expect(needsMe.locator('.devtag')).toHaveText('box');
  // The title bar names the device and the project there, and a click tells the whole path.
  const place = page.locator('main .head .route');
  await expect(place).toContainText('box');
  await place
    .getByRole('button', { name: '在哪里做：box，proj，项目主文件夹' })
    .click();
  const where = page.getByRole('dialog', { name: '在哪里做' });
  await expect(where).toContainText('另一台设备');
  await expect(where).toContainText(real);
  await expect(where.getByRole('button', { name: '在访达中打开' })).toHaveCount(
    0,
  );
  await page.keyboard.press('Escape');
  await expect(where).toHaveCount(0);
  await expect(page.locator('.composer .pick.mono')).toHaveText('box');
  await page.keyboard.press('Meta+Enter');
  // Both devices have a project called proj, which makes them one group.
  const group = taskGroup(page, 'proj');
  await expect(group.locator('.ic.done')).toHaveCount(1);
  await page.getByText('运行 go test ./...').click();
  await expect(page.getByText('ok: go test ./...')).toBeVisible();

  await page.locator('.head .title:visible').dblclick();
  await page.getByLabel('任务名称').fill('在 box 上跑测试');
  await page.getByLabel('任务名称').press('Enter');
  await expect(group.getByText('在 box 上跑测试')).toBeVisible();
  const renamed = await riftdCall(box.socket, 'GET', '/v1/tasks');
  expect((renamed.data as { title: string }[])[0].title).toBe(
    '在 box 上跑测试',
  );

  // The terminal opens on the execution device, in its project directory.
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
  await expect(term.locator('.xterm-rows')).toContainText(real);

  const onBox = await riftdCall(box.socket, 'GET', '/v1/tasks');
  const onDesk = await riftdCall(rig.socket, 'GET', '/v1/tasks');
  expect((onBox.data as unknown[]).length).toBe(1);
  expect((onDesk.data as unknown[]).length).toBe(0);
});
