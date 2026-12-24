import { expect, type Page, test } from '@playwright/test';
import fs from 'node:fs';
import path from 'node:path';
import {
  groups,
  launch,
  openNewTask,
  openSettings,
  type Rig,
  riftdCall,
} from './launch';

let rig: (Rig & { socket: string }) | undefined;
test.afterEach(async () => {
  await rig?.close();
  rig = undefined;
});

// riftd's HOME is the folder holding the test project.
function installForClaude(home: string) {
  const skill = path.join(home, '.claude', 'skills', 'feishu');
  fs.mkdirSync(skill, { recursive: true });
  fs.writeFileSync(
    path.join(skill, 'SKILL.md'),
    '---\nname: feishu\ndescription: 飞书文档和日历\n---\n',
  );
  fs.writeFileSync(
    path.join(home, '.claude.json'),
    JSON.stringify({
      mcpServers: {
        context7: {
          command: 'npx',
          args: ['-y', '@upstash/context7-mcp'],
          env: { CONTEXT7_API_KEY: 'ctx7-e2e-secret' },
        },
      },
    }),
  );
}

const hostSwitch = '也加载这台设备上 Claude Code 自己装的技能和 MCP';

// The library sits at the bottom of 设置 → Agent 配置, one agent at a time; this device is the one shown.
async function openLibrary(page: Page) {
  await openSettings(page, 'Agent 配置');
  const detail = page.getByRole('region', { name: 'Agent 配置' });
  // The heading row also holds its buttons, so the section is found by its switch.
  await expect(detail.getByRole('switch', { name: hostSwitch })).toBeVisible();
  return detail;
}

async function openThisDevice(page: Page) {
  await openSettings(page, '设备');
  await page.getByRole('button', { name: '打开 desk' }).click();
  return page.getByRole('region', { name: '设备详情' });
}

test('scan, import, switch off and on, remove, and the host switch sticks', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  installForClaude(path.dirname(r.workdir));

  let detail = await openLibrary(page);
  await expect(
    detail.getByText('还没有导入技能或 MCP', { exact: false }),
  ).toBeVisible();

  await detail.getByRole('button', { name: '扫描本机' }).click();
  const dialog = page.getByRole('dialog', {
    name: '导入 Agent 装的技能和 MCP',
  });
  await expect(dialog.getByRole('checkbox', { name: 'feishu' })).toBeVisible();
  await expect(
    dialog.getByRole('checkbox', { name: 'context7' }),
  ).toBeVisible();
  await expect(dialog.getByText('已选 0 项 · 共扫描到 2 项')).toBeVisible();
  // The secret's value never reaches the screen, only that the server has one.
  await expect(dialog).not.toContainText('ctx7-e2e-secret');
  await dialog.getByRole('checkbox', { name: 'feishu' }).check();
  await dialog.getByRole('checkbox', { name: 'context7' }).check();
  await dialog.getByRole('button', { name: '导入 2 项' }).click();
  await expect(dialog).toHaveCount(0);

  const feishu = detail.locator('.ext-row', { hasText: 'feishu' });
  const context7 = detail.locator('.ext-row', { hasText: 'context7' });
  await expect(feishu).toBeVisible();
  await expect(context7).toBeVisible();
  await expect(detail).not.toContainText('ctx7-e2e-secret');

  // A scan after importing marks what is already in the library.
  await detail.getByRole('button', { name: '扫描本机' }).click();
  await expect(dialog.getByRole('checkbox', { name: 'feishu' })).toBeDisabled();
  await expect(dialog.getByText('已导入').first()).toBeVisible();
  await dialog.getByRole('button', { name: '取消' }).click();

  // An import is on for both agents; the switch turns it off for the agent shown only.
  const enabled = detail.getByRole('switch', { name: '启用 feishu' });
  await expect(enabled).toBeChecked();
  await expect(feishu).toContainText('Antigravity 也启用');
  // The switch follows riftd's answer, not the click, so click and wait for it.
  await enabled.click();
  await expect(enabled).not.toBeChecked();
  await expect(feishu).toHaveClass(/off/);
  await expect(feishu).toContainText('Antigravity 启用');
  await detail
    .getByRole('navigation', { name: 'Agent' })
    .getByRole('button', { name: /Antigravity/ })
    .click();
  await expect(
    detail.getByRole('switch', { name: '启用 feishu' }),
  ).toBeChecked();
  await expect(feishu).not.toContainText('Claude Code');
  await detail
    .getByRole('navigation', { name: 'Agent' })
    .getByRole('button', { name: /Claude Code/ })
    .click();
  await expect(feishu).toHaveClass(/off/);
  await enabled.click();
  await expect(enabled).toBeChecked();

  await context7.getByRole('button', { name: '移除' }).click();
  await expect(context7).toHaveCount(0);
  await expect(feishu).toBeVisible();
  // Removing takes it out of Rift only; the file Claude Code reads stays.
  expect(
    fs.existsSync(path.join(path.dirname(r.workdir), '.claude.json')),
  ).toBe(true);

  const host = detail.getByRole('switch', { name: hostSwitch });
  await expect(host).not.toBeChecked();
  await host.click();
  await expect(host).toBeChecked();
  await expect
    .poll(
      async () =>
        (
          (await riftdCall(r.socket, 'GET', '/v1/device-settings')).data as {
            host_extensions_agents?: Record<string, boolean>;
          }
        ).host_extensions_agents,
    )
    .toEqual({ 'claude-code': true, agy: false });

  await page.getByRole('button', { name: '返回任务' }).click();
  detail = await openLibrary(page);
  await expect(detail.getByRole('switch', { name: hostSwitch })).toBeChecked();
  await expect(detail.locator('.ext-row', { hasText: 'feishu' })).toBeVisible();
  await expect(detail.locator('.ext-row', { hasText: 'context7' })).toHaveCount(
    0,
  );
});

test('a task asks before reading outside the projects, remembers the folder, and the device page removes it', async () => {
  const r = await launch();
  rig = r;
  const { page } = r;
  const doc = path.join(path.dirname(r.workdir), '.hotspot_doc');
  fs.mkdirSync(doc, { recursive: true });
  fs.writeFileSync(path.join(doc, 'a.md'), '资讯识别');

  await openNewTask(page);
  await expect(
    page.getByRole('button', { name: '项目', exact: true }),
  ).toHaveAttribute('title', r.workdir);
  await page.getByLabel('要做的事').fill(`[[read ${doc}/a.md]]`);
  await page.getByLabel('要做的事').press('Enter');
  const dock = page.getByRole('region', { name: '权限确认' });
  await expect(dock.getByText('想读取项目以外的文件')).toBeVisible();
  await dock.getByRole('button', { name: '以后都允许读 .hotspot_doc' }).click();
  await expect(groups(page).locator('.ic.done')).toHaveCount(1);
  await expect
    .poll(async () =>
      (
        (await riftdCall(r.socket, 'GET', '/v1/read-dirs')).data as {
          dirs: string[];
        }
      ).dirs.map((d) => path.basename(d)),
    )
    .toEqual(['.hotspot_doc']);

  const detail = await openThisDevice(page);
  const dirs = detail.getByRole('group', { name: '只读目录' });
  await expect(dirs).toContainText('.hotspot_doc');
  await dirs.getByRole('button', { name: /^移除 / }).click();
  await expect(dirs).toContainText('还没有');
  expect(
    (
      (await riftdCall(r.socket, 'GET', '/v1/read-dirs')).data as {
        dirs: string[];
      }
    ).dirs,
  ).toEqual([]);
});
