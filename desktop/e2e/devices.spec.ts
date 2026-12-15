import { expect, test } from '@playwright/test';
import fs from 'node:fs';
import path from 'node:path';
import { launch, riftdCall, openNewTask, openSettings } from './launch';

let close: (() => Promise<void>) | undefined;
test.afterEach(async () => {
  await close?.();
  close = undefined;
});

test('settings shows this device and asks to join before adding others', async () => {
  const rig = await launch();
  close = rig.close;
  const { page } = rig;
  await openSettings(page, '设备');

  const devices = page.getByRole('region', { name: '设备', exact: true });
  const me = devices.locator('.dcard').first();
  await expect(me).toContainText('本机');
  await expect(me).toContainText('CPU');
  await expect(me).toContainText('Claude Code');
  await expect(page.getByText('1 台设备，1 台在线')).toBeVisible();

  await page
    .getByRole('region', { name: '添加设备' })
    .getByRole('button', { name: '生成加入命令' })
    .click();
  await expect(
    page.getByRole('region', { name: '添加设备' }).getByRole('alert'),
  ).toContainText('还没有加入 Rift');
  const phone = page.getByRole('region', { name: '添加手机' });
  await phone.getByRole('button', { name: '生成手机二维码' }).click();
  await expect(phone.getByRole('alert')).toContainText('还没有加入 Rift');
});

test('a joined device shows up online, and offline after it stops', async () => {
  const rig = await launch({ network: true });
  close = rig.close;
  const { page } = rig;
  const box = await rig.network!.addDevice(rig.socket, 'box');

  await openSettings(page, '设备');
  const card = page.getByRole('region', { name: 'box' });
  await expect(card).toContainText('空闲', { timeout: 20_000 });
  await expect(card).toContainText('Claude Code');
  await expect(page.getByRole('region', { name: 'desk' })).toContainText(
    '本机',
  );
  await expect(page.getByText('2 台设备，2 台在线')).toBeVisible();
  // The sidebar's device list is back once settings is left.
  await page.getByRole('button', { name: '返回任务' }).click();
  await expect(page.locator('.nodes-mini')).toContainText('box');
  await openSettings(page, '设备');

  const add = page.getByRole('region', { name: '添加设备' });
  await add.getByRole('button', { name: '生成加入命令' }).click();
  await expect(add).toContainText(
    "install.sh | sh -s -- --join 'http://127.0.0.1:",
  );
  await add.getByRole('button', { name: '复制' }).click();
  await expect(add.getByRole('button', { name: '已复制' })).toBeVisible();

  const phone = page.getByRole('region', { name: '添加手机' });
  await phone.getByRole('button', { name: '生成手机二维码' }).click();
  await expect(
    phone.getByRole('img', { name: '手机加入二维码' }),
  ).toBeVisible();
  await expect(phone).toContainText(
    /rift:\/\/join\?code=[\w-]+&server=http%3A%2F%2F127\.0\.0\.1%3A\d+/,
  );
  await expect(phone).not.toContainText('install.sh');
  await phone.getByRole('button', { name: '复制' }).click();
  await expect(phone.getByRole('button', { name: '已复制' })).toBeVisible();

  await box.stop();
  await expect(card).toContainText('离线', { timeout: 20_000 });
  await expect(page.getByText('2 台设备，1 台在线')).toBeVisible();
});

test('a task runs on another device, chosen as the execution device', async () => {
  const rig = await launch({ network: true });
  close = rig.close;
  const { page } = rig;
  const box = await rig.network!.addDevice(rig.socket, 'box');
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
  await expect(page.locator('.head .title:visible')).toHaveText('box');
  const detail = page.getByRole('region', { name: '设备详情' });
  await expect(detail).toContainText('在线');
  await expect(detail).toContainText('Claude Code');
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
  await page.getByLabel('执行设备').selectOption({ label: 'box' });
  await expect(
    page.getByRole('button', { name: '项目', exact: true }),
  ).toHaveAttribute('title', real);
  await page.getByLabel('权限').selectOption({ label: '每次询问' });
  await page.getByLabel('要做的事').fill('[[bash go test ./...]]');
  await page.getByLabel('要做的事').press('Enter');

  const boxList = page
    .getByRole('navigation', { name: '任务' })
    .getByRole('region', { name: 'box' });
  await expect(boxList.getByRole('region', { name: real })).toContainText(
    '等你批准',
  );
  await expect(page.getByText(`box · ${real}`)).toBeVisible();
  await expect(page.locator('.composer .pick.mono')).toHaveText('box');
  await page.keyboard.press('Meta+Enter');
  await expect(boxList.locator('.ic.done')).toHaveCount(1);
  await page.getByText('运行 go test ./...').click();
  await expect(page.getByText('ok: go test ./...')).toBeVisible();

  await page.locator('.head .title:visible').dblclick();
  await page.getByLabel('任务名称').fill('在 box 上跑测试');
  await page.getByLabel('任务名称').press('Enter');
  await expect(boxList.getByText('在 box 上跑测试')).toBeVisible();
  const renamed = await riftdCall(box.socket, 'GET', '/v1/tasks');
  expect((renamed.data as { title: string }[])[0].title).toBe(
    '在 box 上跑测试',
  );

  const onBox = await riftdCall(box.socket, 'GET', '/v1/tasks');
  const onDesk = await riftdCall(rig.socket, 'GET', '/v1/tasks');
  expect((onBox.data as unknown[]).length).toBe(1);
  expect((onDesk.data as unknown[]).length).toBe(0);
});
