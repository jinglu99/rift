import { expect, test } from '@playwright/test';
import { goodLink } from './fake-riftd';
import { launch, openNewTask, openSettings, type Rig } from './launch';

let rig: Rig | undefined;
test.afterEach(async () => {
  await rig?.close();
  rig = undefined;
});

test('joins a server by pasting the install command into settings', async () => {
  const r = await launch({ fake: true });
  rig = r;
  const { page } = r;
  // A device that has not joined opens in 账号, where it can join.
  await expect(page.locator('.head .title:visible')).toHaveText('账号');
  const server = page.getByRole('region', { name: '服务端' });
  const input = server.getByLabel('邀请链接');
  await expect(input).toBeVisible();

  await openSettings(page, '设备');
  await expect(
    page.getByRole('region', { name: '设备', exact: true }),
  ).toContainText('desk');
  await openSettings(page, '通用');
  const svc = page.getByRole('region', { name: '本机后台服务' });
  await expect(svc).toContainText('后台服务运行中');
  await expect(svc).toContainText('riftd 0.0.0-fake');

  await openSettings(page, '账号');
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

  // Joined devices open on a new task, and settings starts at 通用 after a restart.
  await page.reload();
  await expect(page.getByText('要做什么？')).toBeVisible();
  await page.getByRole('button', { name: '设置', exact: true }).click();
  await expect(page.locator('.head .title:visible')).toHaveText('通用');
  await openSettings(page, '账号');
  await expect(page.getByRole('region', { name: '服务端' })).toContainText(
    'https://rift.example.com · 已连接',
  );
});

test('settings is reached with ⌘, and left with Esc, and remembers where it was', async () => {
  rig = await launch();
  const { page } = rig;
  const title = page.locator('.head .title:visible');
  await expect(title).toHaveText('账号');
  await expect(page.getByRole('button', { name: /^新建任务/ })).toHaveCount(0);

  await page.keyboard.press('Escape');
  await expect(page.getByRole('button', { name: /^新建任务/ })).toBeVisible();
  await page.keyboard.press('Meta+,');
  await expect(title).toHaveText('账号');

  await openSettings(page, '关于');
  const about = page.getByRole('region', { name: '关于' });
  await expect(about).toContainText(/桌面端\s*\d+\.\d+\.\d+/);
  await expect(about).toContainText('riftd');

  await openSettings(page, '项目');
  await page
    .getByRole('region', { name: '项目', exact: true })
    .getByRole('button', { name: /^proj/ })
    .click();
  await expect(title).toHaveText('proj');
  // Esc while typing stays in settings.
  await page.getByLabel('名称').click();
  await page.keyboard.press('Escape');
  await expect(title).toHaveText('proj');
  await page.getByLabel('名称').blur();
  await page.keyboard.press('Escape');
  await expect(page.getByRole('button', { name: /^新建任务/ })).toBeVisible();
  await page.getByRole('button', { name: '设置', exact: true }).click();
  await expect(title).toHaveText('proj');
  await page.getByRole('button', { name: '返回项目' }).click();
  await expect(title).toHaveText('项目');
});

test('search finds settings, projects and devices', async () => {
  rig = await launch();
  const { page } = rig;
  const title = page.locator('.head .title:visible');
  await expect(title).toHaveText('账号');
  const search = page.getByRole('textbox', { name: '搜索设置' });
  const results = page.getByRole('list', { name: '搜索结果' });

  await search.fill('开机');
  await expect(results.getByRole('listitem')).toHaveText(['开机自动启动通用']);
  await search.press('Enter');
  await expect(title).toHaveText('通用');
  await expect(search).toHaveValue('');
  await expect(
    page.getByRole('navigation', { name: '设置分类' }),
  ).toBeVisible();

  await search.fill('通知');
  await expect(results.getByRole('listitem')).toHaveText(['系统通知通用']);
  await results.getByRole('listitem').click();
  await expect(
    page
      .getByRole('region', { name: '通用' })
      .getByRole('checkbox', { name: '系统通知' }),
  ).toBeVisible();

  await search.fill('proj');
  await results.getByRole('listitem').filter({ hasText: '项目 ·' }).click();
  await expect(title).toHaveText('proj');

  await search.fill('没有这一项');
  await expect(results).toContainText('没有找到相关设置');
  await search.press('Escape');
  await expect(search).toHaveValue('');
  await expect(title).toHaveText('proj');
});

test('管理项目… in new task opens 项目 and keeps the draft', async () => {
  rig = await launch();
  const { page } = rig;
  await openNewTask(page);
  await page.getByLabel('要做的事').fill('没写完的草稿');
  await page.getByRole('button', { name: '项目', exact: true }).click();
  await page.getByRole('option', { name: '管理项目…' }).click();
  await expect(page.locator('.head .title:visible')).toHaveText('项目');
  await expect(
    page.getByRole('group', { name: /的项目$/ }).first(),
  ).toContainText('proj');
  await page.getByRole('button', { name: '返回任务' }).click();
  await expect(page.getByLabel('要做的事')).toHaveValue('没写完的草稿');
});

test('a waiting task shows on the way back, and a narrow window folds the navigation into icons', async () => {
  rig = await launch();
  const { page } = rig;
  await openNewTask(page);
  await page.getByLabel('权限').selectOption({ label: '每次询问' });
  await page.getByLabel('要做的事').fill('[[bash go test ./...]]');
  await page.getByLabel('要做的事').press('Enter');
  await expect(page.getByText('想执行命令')).toBeVisible();

  await page.keyboard.press('Meta+,');
  const back = page.getByRole('button', { name: '返回任务' });
  await expect(back).toContainText('1 个等你处理');
  await page.screenshot({ path: test.info().outputPath('settings-wide.png') });

  await page.setViewportSize({ width: 760, height: 560 });
  await expect(back.locator('.snav-dot')).toBeVisible();
  await expect(back.getByText('返回任务')).toBeHidden();
  const search = page.getByRole('textbox', { name: '搜索设置' });
  await expect(search).toBeHidden();
  await page.screenshot({
    path: test.info().outputPath('settings-narrow.png'),
  });
  await page.getByRole('button', { name: '搜索设置' }).click();
  await expect(search).toBeFocused();
  await search.fill('版本');
  await page.screenshot({
    path: test.info().outputPath('settings-narrow-search.png'),
  });
  await search.press('Enter');
  await expect(page.locator('.head .title:visible')).toHaveText('关于');
  await expect(search).toBeHidden();
});
