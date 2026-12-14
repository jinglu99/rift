import { expect, test } from '@playwright/test';
import { launch } from './launch';

let close: (() => Promise<void>) | undefined;
test.afterEach(async () => {
  await close?.();
  close = undefined;
});

test('device page shows this device and asks to join before adding others', async () => {
  const rig = await launch();
  close = rig.close;
  const { page } = rig;
  await page.getByRole('button', { name: '设备', exact: true }).click();

  const me = page.locator('.dcard').first();
  await expect(me).toContainText('本机');
  await expect(me).toContainText('CPU');
  await expect(me).toContainText('Claude Code');
  await expect(page.getByText('1 台设备，1 台在线')).toBeVisible();

  await page.getByRole('button', { name: '生成加入命令' }).click();
  await expect(page.getByRole('alert')).toContainText('还没有加入 Rift');
});

test('a joined device shows up online, and offline after it stops', async () => {
  const rig = await launch({ network: true });
  close = rig.close;
  const { page } = rig;
  const box = await rig.network!.addDevice(rig.socket, 'box');

  await page.getByRole('button', { name: '设备', exact: true }).click();
  const card = page.getByRole('region', { name: 'box' });
  await expect(card).toContainText('空闲', { timeout: 20_000 });
  await expect(card).toContainText('Claude Code');
  await expect(page.getByRole('region', { name: 'desk' })).toContainText(
    '本机',
  );
  await expect(page.getByText('2 台设备，2 台在线')).toBeVisible();
  await expect(page.locator('.nodes-mini')).toContainText('box');

  await page.getByRole('button', { name: '添加设备' }).click();
  const add = page.getByRole('region', { name: '添加设备' });
  await expect(add).toContainText('riftd up --join http://127.0.0.1:');
  await add.getByRole('button', { name: '复制' }).click();
  await expect(add.getByRole('button', { name: '已复制' })).toBeVisible();

  await box.stop();
  await expect(card).toContainText('离线', { timeout: 20_000 });
  await expect(page.getByText('2 台设备，1 台在线')).toBeVisible();
});
