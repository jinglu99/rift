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

test('picked devices share a project, and mixing what both had is asked first', async () => {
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
  expect((await save(rig.socket, 'desk 记的')).status).toBe(200);
  expect((await save(box.socket, 'box 记的')).status).toBe(200);

  await openSettings(page, '记忆');
  await section(page).getByRole('button', { name: /^proj/ }).click();
  const picks = page.getByRole('group', { name: '保存到哪些设备' });
  await expect(picks.getByRole('checkbox', { name: /desk/ })).toBeChecked();
  const tick = picks.getByText('box', { exact: false }).first();
  await expect(tick).toBeVisible({ timeout: 20_000 });
  await tick.click();
  const ask = page.getByRole('alertdialog');
  await expect(ask).toContainText('和 box 上的记忆合并？', { timeout: 20_000 });
  await expect(ask).toContainText('这里有 1 条，box 有 1 条');
  await ask.getByRole('button', { name: '取消' }).click();
  await expect(picks.getByRole('checkbox', { name: /box/ })).not.toBeChecked();
  await expect(page.getByRole('listitem')).toHaveCount(1);

  await tick.click();
  await ask.getByRole('button', { name: '合并' }).click();
  await expect(page.getByRole('listitem')).toHaveCount(2, { timeout: 20_000 });
  await expect(picks).toContainText('已同步', { timeout: 20_000 });
  const there = async () => {
    const { data } = await riftdCall(
      box.socket,
      'GET',
      `/v1/memories?scope=${encodeURIComponent(scope)}`,
    );
    return (data as { title: string }[]).map((m) => m.title).sort();
  };
  await expect.poll(there).toEqual(['box 记的', 'desk 记的']);

  // This device goes, once box has everything.
  await picks.getByText('desk', { exact: false }).first().click();
  await expect(ask).toContainText('不在这台设备上保存 proj 的记忆？');
  await ask.getByRole('button', { name: '移除' }).click();
  await expect(page.getByRole('listitem')).toHaveCount(0, { timeout: 20_000 });
  expect(await there()).toHaveLength(2);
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
