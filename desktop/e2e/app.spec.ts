import { expect, test } from '@playwright/test';
import { launch, type Rig } from './launch';

let rig: Rig | undefined;
test.afterEach(async () => {
  await rig?.close();
  rig = undefined;
});

test('shows this device and its agents from riftd', async () => {
  rig = await launch();
  const { page } = rig;
  await expect(page.getByRole('heading', { name: '本机' })).toBeVisible();
  await expect(page.getByText('Claude Code')).toBeVisible();
  await expect(page.getByText('9.9.9-fake')).toBeVisible();
  await expect(page.getByText('Antigravity')).toBeVisible();
  await expect(page.getByText('9.9.8-fake')).toBeVisible();
  await expect(page.getByText('已安装')).toHaveCount(2);
});

test('says riftd is unreachable when it is not running', async () => {
  rig = await launch({ withRiftd: false });
  await expect(rig.page.getByText('连不上本机后台服务 riftd')).toBeVisible();
});
