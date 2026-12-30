import { execFileSync } from 'node:child_process';
import * as fs from 'node:fs';
import * as path from 'node:path';
import { expect, type Page, test } from '@playwright/test';
import {
  launch,
  launchWeb,
  loginWeb,
  openNewTask,
  openSettings,
  riftdCall,
  type Rig,
} from './launch';

let close: (() => Promise<void>) | undefined;
test.afterEach(async () => {
  await close?.();
  close = undefined;
});

const scope = 'repo:example.com/acme/app#';
const section = (page: Page, name = '记忆') =>
  page.getByRole('region', { name, exact: true });

// Makes the project a checkout of a repository other devices could have too.
const asRepo = (workdir: string) => {
  execFileSync('git', ['init', '-q'], { cwd: workdir });
  execFileSync(
    'git',
    ['remote', 'add', 'origin', 'https://example.com/acme/app.git'],
    { cwd: workdir },
  );
};

async function say(rig: Rig, prompt: string) {
  const { page } = rig;
  await openNewTask(page);
  await expect(
    page.getByRole('button', { name: '项目', exact: true }),
  ).toHaveAttribute('title', rig.workdir);
  await page.getByLabel('要做的事').fill(prompt);
  await page.getByLabel('要做的事').press('Enter');
}

const line = (page: Page) => page.getByRole('note', { name: '记忆' });

test('the agent remembers without asking, and the user can take it back', async () => {
  const rig = await launch();
  close = rig.close;
  const { page } = rig;
  await say(
    rig,
    '[[rift save_memory {"scope":"project","title":"发布流程","summary":"先跑 CI","body":"细节"}]]',
  );
  await expect(line(page)).toContainText('记住了');
  await expect(line(page)).toContainText('发布流程');
  await expect(page.getByRole('region', { name: '权限确认' })).toHaveCount(0);

  await openSettings(page, '记忆');
  await section(page).getByRole('button', { name: /^proj/ }).click();
  await expect(
    page.getByRole('listitem').filter({ hasText: '发布流程' }),
  ).toContainText('先跑 CI');

  await page.keyboard.press('Escape');
  await line(page).getByRole('button', { name: '撤销' }).click();
  await expect(line(page)).toContainText('已撤销');
  await expect(line(page).getByRole('button')).toHaveCount(0);
  // The conversation itself keeps that it was taken back.
  await page.reload();
  await page.getByText('[[rift save_memory').first().click();
  await expect(line(page)).toContainText('已撤销');
});

test('the user writes, changes, deletes and brings back memories', async () => {
  const rig = await launch();
  close = rig.close;
  const { page } = rig;
  await openSettings(page, '记忆');
  await expect(section(page).getByText('还没有记忆')).toBeVisible();
  await section(page).getByRole('button', { name: '自己写一条' }).click();
  const form = page.getByRole('form', { name: '添加记忆' });
  await form.getByRole('button', { name: '保存' }).click();
  await expect(form.getByRole('alert')).toHaveText('请填写标题');
  await form.getByLabel('标题').fill('喜欢简短');
  await form.getByLabel('正文').fill('密码：' + 'Qw3rty-2026');
  await form.getByRole('button', { name: '保存' }).click();
  const warn = page.getByRole('alertdialog');
  await expect(warn).toContainText('里面有像密码的内容');
  await warn.getByRole('button', { name: '取消' }).click();
  await form.getByLabel('正文').fill('先说结论');
  await form.getByRole('button', { name: '保存' }).click();

  const row = page.getByRole('listitem').filter({ hasText: '喜欢简短' });
  await row.click();
  const edit = page.getByRole('form', { name: '编辑记忆' });
  await expect(edit.getByLabel('正文')).toHaveValue('先说结论');
  await edit.getByLabel('正文').fill('结论放最前面');
  await edit.getByRole('button', { name: '保存' }).click();
  await row.click();
  const old = section(page, '旧版本');
  await old.getByRole('button', { name: '查看' }).click();
  await expect(old).toContainText('先说结论');
  await old.getByRole('button', { name: '恢复' }).click();
  await row.click();
  await expect(edit.getByLabel('正文')).toHaveValue('先说结论');

  await edit.getByRole('button', { name: '删除' }).click();
  await page
    .getByRole('alertdialog')
    .getByRole('button', { name: '删除' })
    .click();
  await expect(row).toHaveCount(0);
  await page
    .getByText('最近删除的 1 条')
    .getByRole('button', { name: '查看' })
    .click();
  await page.getByRole('button', { name: '恢复 喜欢简短' }).click();
  await expect(row).toBeVisible();

  await openSettings(page, '账号');
  await openSettings(page, '记忆');
  const toggle = section(page).getByRole('switch', {
    name: '让 Agent 使用记忆',
  });
  await toggle.click();
  await page
    .getByRole('alertdialog')
    .getByRole('button', { name: '关掉' })
    .click();
  await expect(toggle).not.toBeChecked();
});

test('a project’s memories are where the project is, and the user can keep a device out', async () => {
  const rig = await launch({ setup: asRepo });
  close = rig.close;
  const { page } = rig;
  const box = await rig.network!.addDevice('box');
  const save = (socket: string, title: string) =>
    riftdCall(socket, 'POST', '/v1/memories', {
      scope,
      title,
      summary: '',
      body: '',
    });
  const there = async () => {
    const { data } = await riftdCall(
      box.socket,
      'GET',
      `/v1/memories?scope=${encodeURIComponent(scope)}`,
    );
    return (data as { title: string }[]).map((m) => m.title).sort();
  };
  expect((await save(rig.socket, '发布流程')).status).toBe(200);
  expect((await save(rig.socket, 'desk 记的')).status).toBe(200);
  expect((await save(box.socket, '发布流程')).status).toBe(200);

  await openSettings(page, '记忆');
  await expect(section(page)).not.toContainText('新项目默认共享到');
  const row = section(page).getByRole('button', { name: /^proj/ });
  await expect(row).toContainText('其他设备上没有这个项目', {
    timeout: 20_000,
  });
  await row.click();
  const places = page.getByRole('group', { name: '在哪几台上' });
  const onBox = places.getByRole('group', { name: 'box', exact: true });
  await expect(onBox).toContainText('没有这个项目，不传', { timeout: 20_000 });
  expect(await there()).toEqual(['发布流程']);

  // With the project there, both are to have what either noted; nothing goes before the user has seen where to.
  const copy = path.join(box.home, 'app-copy');
  fs.mkdirSync(copy);
  asRepo(copy);
  const added = await riftdCall(box.socket, 'POST', '/v1/workdirs', {
    path: copy,
  });
  expect(added.status).toBe(200);
  await expect(onBox).toContainText('开始共用后会放', { timeout: 20_000 });
  await page.getByRole('button', { name: '记忆', exact: true }).last().click();
  const waits = section(page).getByRole('note').filter({ hasText: '还没开始' });
  await waits.getByRole('button', { name: '看看放到哪' }).click();
  const plan = page.getByRole('region', { name: '记忆会放到哪' });
  const planned = plan.getByRole('region', { name: 'proj' });
  await expect(planned.getByRole('group', { name: /（本机）$/ })).toContainText(
    '现在 2 条',
  );
  const boxPlanned = planned.getByRole('group', { name: 'box', exact: true });
  await expect(boxPlanned).toContainText('会放');
  await expect(boxPlanned).toContainText('现在 1 条');
  // Left out and taken back again, before anything went there.
  await boxPlanned.getByRole('button', { name: 'box：不放这台' }).click();
  await page.keyboard.press('Escape');
  await openSettings(page, '记忆');
  await row.click();
  await expect(onBox).toContainText('你移除过', { timeout: 20_000 });
  await onBox.getByRole('button', { name: 'box：放到这台' }).click();
  await expect(onBox).toContainText('开始共用后会放', { timeout: 20_000 });
  expect(await there()).toEqual(['发布流程']);
  await page.getByRole('button', { name: '记忆', exact: true }).last().click();
  await waits.getByRole('button', { name: '看看放到哪' }).click();
  await plan.getByRole('button', { name: '开始共用' }).click();
  await expect(page.getByText('已经开始共用')).toBeVisible();
  await page.getByRole('button', { name: '看看记忆' }).click();
  await expect(waits).toHaveCount(0);
  await row.click();
  await expect(onBox).toContainText('已同步', { timeout: 20_000 });
  await expect.poll(there).toEqual(['desk 记的', '发布流程', '发布流程']);
  await expect(page.getByRole('listitem')).toHaveCount(3);
  await page.getByRole('button', { name: '只看这 2 条' }).click();
  await expect(page.getByRole('listitem')).toHaveCount(2);
  await page.getByRole('button', { name: '看全部' }).click();

  // Kept out, it hands over and stays out.
  await onBox.getByRole('button', { name: 'box：不放这台' }).click();
  const ask = page.getByRole('alertdialog');
  await expect(ask).toContainText('不在 box 上放 proj 的记忆？');
  await ask.getByRole('button', { name: '不放', exact: true }).click();
  await expect(onBox).toContainText('你移除过，不传', { timeout: 20_000 });
  await expect.poll(there, { timeout: 20_000 }).toEqual([]);
  expect((await save(rig.socket, '后来记的')).status).toBe(200);
  await expect(page.getByRole('listitem')).toHaveCount(4, { timeout: 20_000 });
  expect(await there()).toEqual([]);

  await onBox.getByRole('button', { name: 'box：放到这台' }).click();
  await expect(onBox).toContainText('已同步', { timeout: 20_000 });
  await expect.poll(there).toHaveLength(4);

  // This device goes, once box has everything.
  await places.getByRole('button', { name: /（本机）：不放这台$/ }).click();
  await expect(ask).toContainText('先把最新内容交给 box');
  await ask.getByRole('button', { name: '不放', exact: true }).click();
  await expect(page.getByRole('listitem')).toHaveCount(0, { timeout: 20_000 });
  expect(await there()).toHaveLength(4);
});

test('a project that goes to a boss with more devices waits for the user', async () => {
  const rig = await launch({ setup: asRepo });
  close = rig.close;
  const { page } = rig;
  const box = await rig.network!.addDevice('box');
  const copy = path.join(box.home, 'app-copy');
  fs.mkdirSync(copy);
  asRepo(copy);
  await riftdCall(box.socket, 'POST', '/v1/workdirs', { path: copy });
  await riftdCall(rig.socket, 'POST', '/v1/memory-plan', {});
  const info = await riftdCall(rig.socket, 'GET', '/v1/info');
  const self = (info.data as { device_id: string }).device_id;
  const work = (change: unknown) =>
    riftdCall(rig.socket, 'PUT', '/v1/categories/work', change);
  expect((await work({ devices: [self] })).status).toBe(200);
  expect((await work({ projects: [rig.workdir] })).status).toBe(200);
  await riftdCall(rig.socket, 'POST', '/v1/memories', {
    scope,
    title: '只给这台',
    summary: '',
    body: '',
  });

  await openSettings(page, '记忆');
  await section(page).getByRole('button', { name: /^proj/ }).click();
  const places = page.getByRole('group', { name: '在哪几台上' });
  const onBox = places.getByRole('group', { name: 'box', exact: true });
  await expect(onBox).toContainText('不能用这台，不传', { timeout: 20_000 });
  expect((await work({ projects: [] })).status).toBe(200);
  await expect(onBox).toContainText('等你同意', { timeout: 20_000 });
  const count = async () => {
    const { data } = await riftdCall(
      box.socket,
      'GET',
      `/v1/memories?scope=${encodeURIComponent(scope)}`,
    );
    return (data as unknown[]).length;
  };
  expect(await count()).toBe(0);
  await page.getByRole('button', { name: '送到 box' }).click();
  await expect(onBox).toContainText('已同步', { timeout: 20_000 });
  await expect.poll(count).toBe(1);
});

test('what Claude Code remembered before is imported once the user says so', async () => {
  const rig = await launch({
    setup: (workdir) => {
      const project = fs.realpathSync(workdir).replace(/[^a-zA-Z0-9]/g, '-');
      const dir = path.join(
        path.dirname(workdir),
        '.claude/projects',
        project,
        'memory',
      );
      fs.mkdirSync(dir, { recursive: true });
      fs.writeFileSync(
        path.join(dir, 'a.md'),
        '---\nname: 以前记的\ndescription: 一句话\n---\n\n正文',
      );
      fs.writeFileSync(
        path.join(dir, 'b.md'),
        `---\nname: 测试库\n---\n\n密码：${'Qw3rty-2026'}`,
      );
    },
  });
  close = rig.close;
  const { page } = rig;
  await say(rig, '你好');
  await page.getByRole('button', { name: '选择导入或跳过' }).click();
  const old = page.getByRole('region', { name: '以前的记忆' });
  await expect(old.getByRole('checkbox', { name: /以前记的/ })).toBeChecked();
  await expect(old.getByRole('checkbox', { name: /测试库/ })).toBeDisabled();
  await expect(old).toContainText('像密码');
  await old.getByRole('button', { name: '导入选中的 1 条' }).click();
  await expect(old).toContainText('都处理好了');
  await old.getByRole('button', { name: '看看记忆' }).click();
  await section(page).getByRole('button', { name: /^proj/ }).click();
  await expect(
    page.getByRole('listitem').filter({ hasText: '以前记的' }),
  ).toBeVisible();
});

test('the web app looks after the memories of a device, not where they go', async () => {
  const rig = await launchWeb();
  close = rig.close;
  const { page } = rig;
  const { status } = await riftdCall(rig.box.socket, 'POST', '/v1/memories', {
    scope: 'user',
    title: '喜欢简短',
    summary: '',
    body: '',
  });
  expect(status).toBe(200);
  await loginWeb(page);
  await openSettings(page, '记忆');
  await expect(section(page).getByLabel('看哪台设备上的记忆')).toContainText(
    'box',
    { timeout: 20_000 },
  );
  await section(page)
    .getByRole('button', { name: /^我的偏好/ })
    .click();
  await expect(page.getByRole('group', { name: '保存到哪些设备' })).toHaveCount(
    0,
  );
  await page.getByRole('listitem').filter({ hasText: '喜欢简短' }).click();
  const edit = page.getByRole('form', { name: '编辑记忆' });
  await edit.getByLabel('摘要').fill('从网页改的');
  await edit.getByRole('button', { name: '保存' }).click();
  await expect(page.getByRole('listitem')).toContainText('从网页改的');
});
