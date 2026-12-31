import fs from 'node:fs';
import path from 'node:path';
import { expect, test } from '@playwright/test';
import { fakePassword, fakeServer } from './fake-riftd';
import {
  launch,
  openNewTask,
  openSettings,
  pageTitle,
  type Rig,
  pick,
  riftdCall,
} from './launch';

let rig: Rig | undefined;
test.afterEach(async () => {
  await rig?.close();
  rig = undefined;
});

test('the login page reports mistakes, asks before switching accounts, and logs out', async () => {
  const r = await launch({ fake: true });
  rig = r;
  const { page } = r;
  const form = page.getByRole('form', { name: '登录' });
  await expect(form).toBeVisible();
  await expect(page.getByRole('navigation', { name: '任务' })).toHaveCount(0);

  await form.getByRole('button', { name: '登录' }).click();
  await expect(form.getByRole('alert')).toHaveText('请填写服务端地址');
  await form.getByLabel('服务端地址').fill('http://rift.example.com');
  await form.getByLabel('登录名').fill('jinglu');
  await form.getByLabel('密码').fill('wrong');
  await form.getByRole('button', { name: '登录' }).click();
  await expect(form.getByRole('alert')).toHaveText(
    '服务端地址要以 https:// 开头（局域网地址可以用 http://）',
  );
  expect(r.fake!.logins).toEqual([]);

  await form.getByLabel('服务端地址').fill(fakeServer);
  await form.getByRole('button', { name: '登录' }).click();
  await expect(form.getByRole('alert')).toHaveText('登录名或密码不对');
  await expect(form.getByLabel('密码')).toHaveValue('');

  await form.getByLabel('密码').fill(fakePassword);
  await form.getByRole('button', { name: '登录' }).click();
  await expect(page.getByText('要做什么？')).toBeVisible();

  await page.getByRole('button', { name: '设置', exact: true }).click();
  // Settings opens at 通用; the account is one category down.
  await expect(pageTitle(page)).toHaveText('通用');
  await expect(
    page.getByRole('region', { name: '本机后台服务' }),
  ).toContainText('riftd 0.0.0-fake');
  await openSettings(page, '账号');
  const acct = page.getByRole('region', { name: '账号' });
  await expect(acct).toContainText('jinglu');
  await expect(acct).toContainText(fakeServer);
  await acct.getByRole('button', { name: '退出登录' }).click();
  await acct
    .getByRole('alertdialog', { name: '退出登录' })
    .getByRole('button', { name: '退出登录' })
    .click();
  await expect(form).toBeVisible();

  await form.getByLabel('服务端地址').fill(fakeServer);
  await form.getByLabel('登录名').fill('amy');
  await form.getByLabel('密码').fill(fakePassword);
  await form.getByRole('button', { name: '登录' }).click();
  const ask = form.getByRole('alertdialog', { name: '清空并登录' });
  await expect(ask).toContainText(
    '这台设备上次登录的是 jinglu，换账号会清空本机的任务记录和记忆，包括没登录时建的',
  );
  await ask.getByRole('button', { name: '清空并登录' }).click();
  await expect(page.getByText('要做什么？')).toBeVisible();
  expect(r.fake!.logins.at(-1)).toEqual({
    server_url: fakeServer,
    login: 'amy',
    password: fakePassword,
    confirm_switch: true,
  });
});

test('an invite link logs in through the invite form; a reset password must be changed first', async () => {
  const r = await launch({ fake: true });
  rig = r;
  const { page } = r;
  await page.getByRole('button', { name: '我有邀请链接' }).click();
  const form = page.getByRole('form', { name: '用邀请链接注册' });
  await form.getByLabel('邀请链接').fill(`${fakeServer}#CODE`);
  await form.getByLabel('设置登录名').fill('reset');
  await form.getByLabel('设置密码').fill(fakePassword);
  await form.getByRole('button', { name: '注册并登录' }).click();
  await expect(form.getByRole('alert')).toContainText('邀请链接格式不对');
  await form.getByLabel('邀请链接').fill(`${fakeServer}/invite/CODE`);
  await form.getByRole('button', { name: '注册并登录' }).click();
  expect(r.fake!.logins.at(-1)).toEqual({
    invite_link: `${fakeServer}/invite/CODE`,
    login: 'reset',
    password: fakePassword,
  });

  const pw = page.getByRole('form', { name: '修改密码' });
  await expect(page.getByText('管理员重置了你的密码')).toBeVisible();
  await pw.getByLabel('现在的密码', { exact: true }).fill('nope');
  await pw.getByLabel('新密码', { exact: true }).fill('short');
  await pw.getByLabel('再输一次新密码').fill('short');
  await pw.getByRole('button', { name: '保存新密码' }).click();
  await expect(pw.getByRole('alert')).toHaveText('新密码至少 8 位');
  await pw.getByLabel('现在的密码', { exact: true }).fill('nope');
  await pw.getByLabel('新密码', { exact: true }).fill('a new password');
  await pw.getByLabel('再输一次新密码').fill('a new password');
  await pw.getByRole('button', { name: '保存新密码' }).click();
  await expect(pw.getByRole('alert')).toHaveText('现在的密码不对');
  await pw.getByLabel('现在的密码', { exact: true }).fill(fakePassword);
  await pw.getByLabel('新密码', { exact: true }).fill('a new password');
  await pw.getByLabel('再输一次新密码').fill('a new password');
  await pw.getByRole('button', { name: '保存新密码' }).click();
  await expect(page.getByText('要做什么？')).toBeVisible();
});

test('says how long devices keep working while the server is unreachable', async () => {
  const r = await launch({ fake: true });
  rig = r;
  const { page } = r;
  const form = page.getByRole('form', { name: '登录' });
  await form.getByLabel('服务端地址').fill(fakeServer);
  await form.getByLabel('登录名').fill('jinglu');
  await form.getByLabel('密码').fill(fakePassword);
  await form.getByRole('button', { name: '登录' }).click();
  await openSettings(page, '设备');
  await expect(page.locator('.srv-banner')).toHaveCount(0);

  r.fake!.account.server_online = false;
  const banner = page
    .getByRole('status')
    .filter({ hasText: '服务端暂时连不上' });
  // The fake's token expires in an hour, so near midnight the banner shows the next day's date too.
  await expect(banner).toContainText(
    /已登录的设备还能用到 (\d+月\d+日 )?\d\d:\d\d；现在不能登录新设备、改分享或移除设备/,
    { timeout: 10_000 },
  );
  await expect(page.locator('.srv-banner.warn')).toBeVisible();

  // A failed server call shows riftd's message where the action was taken.
  const more = page.getByRole('region', { name: '我的其他设备' });
  await more.getByRole('button', { name: '添加服务器' }).click();
  await expect(more.getByRole('alert')).toHaveText('服务端暂时连不上');
});

test('my devices: add a server, share a device with a user, remove it; admins invite and manage users', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  const net = r.network!;
  await net.addDevice('box');
  const title = pageTitle(page);

  await openSettings(page, '设备');
  await expect(page.getByRole('region', { name: 'desk' })).toContainText(
    '本机',
  );
  const boxCard = page.getByRole('region', { name: 'box' });
  await expect(boxCard).toContainText('空闲', { timeout: 20_000 });

  const more = page.getByRole('region', { name: '我的其他设备' });
  await more.getByRole('button', { name: '添加服务器' }).click();
  const cmd = more.getByLabel('安装命令');
  await expect(cmd).toContainText(
    "install.sh | sh -s -- --login 'http://127.0.0.1:",
  );
  await expect(more).toContainText('10 分钟内有效，只能用一次');
  await cmd.getByRole('button', { name: '复制' }).click();
  await expect(cmd.getByRole('button', { name: '已复制' })).toBeVisible();

  // This device can be shared but not removed from here.
  await page.getByRole('region', { name: 'desk' }).click();
  await expect(title).toHaveText('desk');
  await expect(page.getByLabel('分享 desk', { exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: '移除设备' })).toHaveCount(0);

  await openSettings(page, '用户');
  const users = page.getByRole('region', { name: '用户' });
  await users.getByLabel('对方的显示名').fill('Amy');
  await users.getByRole('button', { name: '邀请' }).click();
  const link = users.getByLabel('邀请链接');
  await expect(link).toContainText(`${net.url}/invite/`);
  await expect(users).toContainText('7 天内有效');
  const invite = (await link.locator('span').textContent())!.trim();

  // Amy accepts the invite on her own laptop; 用户 shows her once reopened.
  const laptop = await net.addDevice('laptop', {
    invite_link: invite,
    login: 'amy',
    password: 'amy password',
  });
  await openSettings(page, '账号');
  await openSettings(page, '用户');
  const amyRow = users.getByLabel('amy', { exact: true });
  await expect(amyRow).toContainText('Amy');

  await openSettings(page, '设备');
  await boxCard.click();
  await expect(title).toHaveText('box');
  const share = page.getByLabel('分享 box', { exact: true });
  await expect(share).toContainText('还没有分享给任何人');
  await share.getByLabel('分享给').selectOption({ label: 'Amy' });
  await expect(share.getByLabel('可以访问的目录')).toHaveValue('~/Rift/amy');
  await share.getByRole('button', { name: '分享', exact: true }).click();
  const amyShare = share.getByLabel('Amy', { exact: true });
  await expect(amyShare).toContainText('~/Rift/amy');
  await amyShare.getByRole('button', { name: '改目录' }).click();
  await amyShare
    .getByLabel('可以访问的目录')
    .fill('~/Rift/amy\n~/data\n~/Rift/amy');
  await amyShare.getByRole('button', { name: '保存' }).click();
  await expect(amyShare).toContainText('~/Rift/amy、~/data');

  // Amy may open just the page opened to her, until that is taken back.
  const pages = page.getByRole('region', { name: '终端和网页' });
  const opening = pages.getByRole('form', { name: '开放网页' });
  await opening.getByLabel('端口').fill('70000');
  await opening.getByRole('button', { name: '开放', exact: true }).click();
  await expect(pages.getByRole('alert')).toContainText('1 到 65535');
  await opening.getByLabel('端口').fill('3000');
  await opening.getByRole('button', { name: '开放', exact: true }).click();
  await expect(pages).toContainText('localhost:3000 开放给 Amy');
  const amyGrants = async () => {
    const devices = await riftdCall(laptop.socket, 'GET', '/v1/devices');
    const id = (
      devices.data as { info: { device_id: string; name: string } }[]
    ).find((d) => d.info.name === 'box')?.info.device_id;
    const got = await riftdCall(
      laptop.socket,
      'GET',
      `/v1/devices/${id}/v1/port-grants`,
    );
    return (got.data as { grants?: { port: number }[] }).grants?.map(
      (g) => g.port,
    );
  };
  await expect.poll(amyGrants, { timeout: 20_000 }).toEqual([3000]);
  await pages.getByRole('button', { name: '收回 Amy 的 3000' }).click();
  await expect(pages).not.toContainText('开放给 Amy');
  await expect.poll(amyGrants).toEqual([]);

  await amyShare.getByRole('button', { name: '撤销' }).click();
  await expect(share).toContainText('还没有分享给任何人');

  await openSettings(page, '用户');
  await amyRow.getByRole('button', { name: '重置密码' }).click();
  await expect(users).toContainText('amy 的临时密码，只显示这一次');
  await expect(users.getByLabel('临时密码').locator('span')).not.toBeEmpty();
  await amyRow.getByRole('button', { name: '停用' }).click();
  await expect(amyRow).toContainText('已停用');
  await amyRow.getByRole('button', { name: '恢复' }).click();
  await expect(amyRow).not.toContainText('已停用');
  await expect(
    users.getByLabel('jinglu', { exact: true }).getByRole('button'),
  ).toHaveCount(0);

  await openSettings(page, '设备');
  await boxCard.click();
  await page.getByRole('button', { name: '移除设备' }).click();
  await page
    .getByRole('alertdialog', { name: '移除设备' })
    .getByRole('button', { name: '移除设备' })
    .click();
  await expect(title).toHaveText('设备');
  await expect(boxCard).toHaveCount(0, { timeout: 20_000 });
});

test('settings is reached with ⌘, and left with Esc, and remembers where it was', async () => {
  rig = await launch();
  const { page } = rig;
  const title = pageTitle(page);
  await expect(page.getByRole('button', { name: /^新建\s*⌘N/ })).toBeVisible();
  await page.keyboard.press('Meta+,');
  await expect(title).toHaveText('通用');
  await expect(page.getByRole('button', { name: /^新建\s*⌘N/ })).toHaveCount(0);

  await page.keyboard.press('Escape');
  await expect(page.getByRole('button', { name: /^新建\s*⌘N/ })).toBeVisible();
  await page.keyboard.press('Meta+,');
  await expect(title).toHaveText('通用');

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
  await expect(page.getByRole('button', { name: /^新建\s*⌘N/ })).toBeVisible();
  await page.getByRole('button', { name: '设置', exact: true }).click();
  await expect(title).toHaveText('proj');
  await page.getByRole('button', { name: '返回项目' }).click();
  await expect(title).toHaveText('项目');
});

test('search finds settings, projects and devices', async () => {
  rig = await launch();
  const { page } = rig;
  const title = pageTitle(page);
  await expect(page.getByRole('button', { name: /^新建\s*⌘N/ })).toBeVisible();
  await page.keyboard.press('Meta+,');
  await expect(title).toHaveText('通用');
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

test('how long a task stays under 最近 is chosen in 通用 and kept', async () => {
  rig = await launch();
  const { page } = rig;
  const choice = (name: string) =>
    page
      .getByRole('radiogroup', { name: '“最近”保留多久' })
      .getByRole('radio', { name });
  await openSettings(page, '通用');
  await expect(choice('2 小时')).toBeChecked();
  await choice('1 天').click();
  await expect(choice('1 天')).toBeChecked();
  await page.reload();
  await openSettings(page, '通用');
  await expect(choice('1 天')).toBeChecked();
});

test('管理项目… in new task opens 项目 and keeps the draft', async () => {
  rig = await launch();
  const { page } = rig;
  await openNewTask(page);
  await page.getByLabel('要做的事').fill('没写完的草稿');
  await page.getByRole('button', { name: '项目', exact: true }).click();
  await page.getByRole('option', { name: '管理项目…' }).click();
  await expect(pageTitle(page)).toHaveText('项目');
  await expect(
    page.getByRole('group', { name: /的项目$/ }).first(),
  ).toContainText('proj');
  await page.getByRole('button', { name: '关闭设置' }).click();
  await expect(page.getByLabel('要做的事')).toHaveValue('没写完的草稿');
});

test('a waiting task shows on the way back, and a narrow window folds the navigation into icons', async () => {
  rig = await launch();
  const { page, workdir } = rig;
  await openNewTask(page);
  await expect(
    page.getByRole('button', { name: '项目', exact: true }),
  ).toHaveAttribute('title', workdir);
  await pick(page, '权限模式', '每次询问');
  await page.getByLabel('要做的事').fill('[[bash go test ./...]]');
  await page.getByLabel('要做的事').press('Enter');
  await expect(page.getByRole('region', { name: '权限确认' })).toBeVisible();

  await page.keyboard.press('Meta+,');
  const back = page.getByRole('button', { name: '关闭设置' });
  await expect(back).toContainText('1 个等你处理');
  await page.screenshot({ path: test.info().outputPath('settings-wide.png') });

  await page.setViewportSize({ width: 760, height: 560 });
  await expect(back.locator('.snav-dot')).toBeVisible();
  await expect(back.getByText('关闭设置')).toBeHidden();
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
  await expect(pageTitle(page)).toHaveText('关于');
  await expect(search).toBeHidden();
});

test('单独的文件夹 shows where new worktrees go, follows a change and goes back to the default', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  await openSettings(page, '通用');
  const sec = page.getByRole('region', { name: '单独的文件夹', exact: true });
  await expect(sec).toContainText('/Rift/worktrees');
  await expect(sec).toContainText('默认');

  const moved = path.join(path.dirname(r.workdir), 'my trees');
  fs.mkdirSync(moved);
  const set = await riftdCall(r.socket, 'PUT', '/v1/worktree-root', {
    path: moved,
  });
  expect(set.status).toBe(200);
  await openSettings(page, '项目');
  await openSettings(page, '通用');
  await expect(sec).toContainText(moved);
  await sec.getByRole('button', { name: '恢复默认' }).click();
  await expect(sec).toContainText('/Rift/worktrees');
  await expect(sec.getByRole('button', { name: '恢复默认' })).toHaveCount(0);
});

test('对话文件夹 shows where new chats go, follows a change, goes back to the default and waits for riftd', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  await openSettings(page, '通用');
  const sec = page.getByRole('region', { name: '对话文件夹' });
  await expect(sec).toContainText('/Rift/chats');
  await expect(sec).toContainText('默认');
  await expect(sec.getByRole('button', { name: '恢复默认' })).toHaveCount(0);

  const moved = path.join(path.dirname(r.workdir), 'my chats');
  fs.mkdirSync(moved);
  const set = await riftdCall(r.socket, 'PUT', '/v1/chat-root', {
    path: moved,
  });
  expect(set.status).toBe(200);
  await openSettings(page, '项目');
  await openSettings(page, '通用');
  await expect(sec).toContainText(moved);
  await sec.getByRole('button', { name: '恢复默认' }).click();
  await expect(sec).toContainText('/Rift/chats');
  await expect(sec.getByRole('button', { name: '恢复默认' })).toHaveCount(0);

  // Opened while riftd is down, the path shows once it is back.
  await openSettings(page, '项目');
  await r.stopRiftd();
  await openSettings(page, '通用');
  await r.startRiftd();
  await expect(sec).toContainText('/Rift/chats', { timeout: 30_000 });
  await expect(sec.getByRole('alert')).toHaveCount(0);
});

test('a device says what is new, how it updates, and asks before an update cuts something off', async () => {
  const r = await launch({ fake: true });
  rig = r;
  const { page } = r;
  const fake = r.fake!;
  fake.info.service = { installed: true, managed_by: 'script' };
  fake.info.riftd_version = '0.1.4';
  fake.update = {
    state: 'waiting',
    latest: '0.1.5',
    busy: { tasks: 1 },
  };
  const form = page.getByRole('form', { name: '登录' });
  await form.getByLabel('服务端地址').fill(fakeServer);
  await form.getByLabel('登录名').fill('jinglu');
  await form.getByLabel('密码').fill(fakePassword);
  await form.getByRole('button', { name: '登录' }).click();
  // Offered only by a device that can.
  const awake = page.getByRole('switch', { name: '插着电源时保持唤醒' });
  await openSettings(page, '通用');
  const own = page.getByRole('region', { name: '本机后台服务' });
  await expect(own).toBeVisible();
  await expect(awake).toHaveCount(0);
  await openSettings(page, '设备');
  await page.getByRole('button', { name: '打开 desk' }).click();

  const block = page
    .getByRole('region', { name: '设备详情' })
    .getByRole('region', { name: '后台服务' });
  await expect(block).toContainText('0.1.5 已准备好，等手上的事做完');
  const way = block.getByLabel('更新方式');
  await expect(way).toHaveValue('auto');
  await way.selectOption('手动更新');
  await expect.poll(() => fake.settings.auto_update).toBe(false);

  await expect(awake).toHaveCount(0);
  fake.settings.keep_awake = false;
  await page.getByRole('button', { name: '返回设备' }).click();
  await page.getByRole('button', { name: '打开 desk' }).click();
  await expect(awake).not.toBeChecked();
  await awake.click();
  await expect(awake).toBeChecked();
  expect(fake.settings.keep_awake).toBe(true);
  // This computer's own is in 通用 too.
  await openSettings(page, '通用');
  await expect(own.getByRole('switch')).toBeChecked();
  await own.getByRole('switch').click();
  await expect(own.getByRole('switch')).not.toBeChecked();
  expect(fake.settings.keep_awake).toBe(false);
  await openSettings(page, '设备');
  await page.getByRole('button', { name: '打开 desk' }).click();

  // Asked with what the device is doing now, not when the page last looked.
  fake.update = { ...fake.update, busy: { tasks: 2, terminals: 1 } };
  await block.getByRole('button', { name: '立即更新' }).click();
  const ask = page.getByRole('alertdialog');
  await expect(ask).toContainText('2 个任务没做完，1 个终端开着');
  await ask.getByRole('button', { name: '取消' }).click();
  expect(fake.updates).toEqual([]);
  await block.getByRole('button', { name: '立即更新' }).click();
  await ask.getByRole('button', { name: '仍然更新' }).click();
  await expect(block).toContainText('正在更新到 0.1.5');
  expect(fake.updates).toEqual(['POST /v1/update/install']);
  await expect(block.getByRole('button')).toHaveCount(0);
});

test('says what the device has, and keeps what the user adds', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  await openSettings(page, '设备');
  await page.getByRole('button', { name: '打开 desk' }).click();
  const tools = page.getByRole('region', { name: '有什么工具' });
  await expect(tools).toContainText(/macOS|Linux/);
  await tools.getByLabel('工具的名字').fill('公司内网');
  await tools.getByLabel('工具的说明').fill('只有这台在公司');
  await tools.getByRole('button', { name: '加上' }).click();
  await expect(tools).toContainText('只有这台在公司');
  await tools.getByLabel('工具的名字').fill('公司内网');
  await tools.getByRole('button', { name: '加上' }).click();
  await expect(tools.getByRole('alert')).toContainText('已经有“公司内网”');
  await tools.getByRole('button', { name: '去掉“公司内网”' }).click();
  await expect(tools).not.toContainText('只有这台在公司');
});
