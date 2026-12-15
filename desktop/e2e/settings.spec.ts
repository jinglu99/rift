import { expect, test } from '@playwright/test';
import { goodLink } from './fake-riftd';
import { launch, type Rig } from './launch';

let rig: Rig | undefined;
test.afterEach(async () => {
  await rig?.close();
  rig = undefined;
});

test('joins a server by pasting the install command into settings', async () => {
  const r = await launch({ fake: true });
  rig = r;
  const { page } = r;
  const server = page.getByRole('region', { name: '服务端' });
  const input = server.getByLabel('邀请链接');
  await expect(input).toBeVisible();
  await expect(
    page.getByRole('region', { name: '设备', exact: true }),
  ).toContainText('desk');
  const svc = page.getByRole('region', { name: '本机后台服务' });
  await expect(svc).toContainText('后台服务运行中');
  await expect(svc).toContainText('riftd 0.0.0-fake');

  await input.fill('ABCD-1234');
  await server.getByRole('button', { name: '加入' }).click();
  await expect(server.getByRole('alert')).toContainText('没有找到邀请链接');
  expect(r.fake!.joins).toEqual([]);

  await input.fill('https://rift.example.com#WRONG');
  await server.getByRole('button', { name: '加入' }).click();
  await expect(server.getByRole('alert')).toContainText('加入码无效');

  await input.fill(
    `curl -fsSL https://example.com/install.sh | sh -s -- --join '${goodLink}'`,
  );
  await server.getByRole('button', { name: '加入' }).click();
  await expect(server).toContainText('https://rift.example.com · 已连接');
  await expect(server.getByLabel('邀请链接')).toHaveCount(0);
  expect(r.fake!.joins).toEqual(['https://rift.example.com#WRONG', goodLink]);

  // Joined devices open on a new task.
  await page.reload();
  await expect(page.getByText('要做什么？')).toBeVisible();
  await page.getByRole('button', { name: '设置', exact: true }).click();
  await expect(page.getByRole('region', { name: '服务端' })).toContainText(
    'https://rift.example.com · 已连接',
  );
});
