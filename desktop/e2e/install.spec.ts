import { expect, test } from '@playwright/test';
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import https from 'node:https';
import type { AddressInfo } from 'node:net';
import os from 'node:os';
import path from 'node:path';
import { launch, openSettings, pageTitle } from './launch';

const repo = path.resolve(__dirname, '..', '..');

let close: (() => Promise<void>) | undefined;
let server: https.Server | undefined;
test.afterEach(async () => {
  await close?.();
  close = undefined;
  await new Promise((r) => (server ? server.close(r) : r(null)));
  server = undefined;
});

// A local stand-in for the official install scripts: Claude Code installs into ~/.local/bin, signed out; agy has none.
async function installScripts(): Promise<string> {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'rift-tls'));
  execFileSync('openssl', [
    'req',
    '-x509',
    '-newkey',
    'rsa:2048',
    '-nodes',
    '-keyout',
    path.join(dir, 'key.pem'),
    '-out',
    path.join(dir, 'cert.pem'),
    '-subj',
    '/CN=localhost',
    '-days',
    '1',
  ]);
  const claude = path.join(repo, 'bin', 'fakes', 'claude');
  const script = [
    'set -e',
    'mkdir -p "$HOME/.local/bin" "$HOME/.fakeclaude"',
    'touch "$HOME/.fakeclaude/logged-out"',
    `cp '${claude}' "$HOME/.local/bin/claude"`,
    'echo 安装完成',
  ].join('\n');
  const srv = https.createServer(
    {
      key: fs.readFileSync(path.join(dir, 'key.pem')),
      cert: fs.readFileSync(path.join(dir, 'cert.pem')),
    },
    (req, res) => {
      if (req.url !== '/claude.sh') {
        res.writeHead(404).end();
        return;
      }
      res.end(script);
    },
  );
  fs.rmSync(dir, { recursive: true, force: true });
  await new Promise<void>((r) => srv.listen(0, '127.0.0.1', r));
  server = srv;
  return `https://127.0.0.1:${(srv.address() as AddressInfo).port}`;
}

test('the provider page installs Claude Code, then signs it in on a login terminal; a failed install says what to run', async () => {
  const from = await installScripts();
  const rig = await launch({
    riftdArgs: ['--install-from', from],
    noAgents: true,
  });
  close = rig.close;
  const { page } = rig;

  // The device's own page says nothing of it (decision 0201).
  await openSettings(page, '设备');
  await expect(page.getByRole('region', { name: 'desk' })).toContainText(
    '空闲',
  );
  await page.getByRole('button', { name: '打开 desk' }).click();
  const detail = page.getByRole('region', { name: '设备详情' });
  await expect(detail).toContainText('在线');
  await expect(detail).not.toContainText(/未安装|未登录/);

  await openSettings(page, '模型供应商');
  const accounts = page.getByRole('region', { name: 'Agent 登录状态' });
  const claudes = accounts.getByRole('region', { name: 'Claude Code 账号' });
  const claude = claudes.getByLabel('desk（本机）', { exact: true });
  await expect(claude).toContainText('未安装');
  await claude.getByRole('button', { name: '安装' }).click();

  // Installed but signed out: the row offers 登录, which opens the agent's own login command.
  await expect(claude).toContainText('未登录', { timeout: 20_000 });
  await claude.getByRole('button', { name: '登录' }).click();
  const term = claudes.getByLabel('终端', { exact: true });
  await expect(term.locator('.xterm-rows')).toContainText(
    'Paste code here if prompted',
    { timeout: 15_000 },
  );
  await expect(term.locator('.xterm-rows')).toContainText(
    'https://fake.invalid/oauth/authorize',
  );
  await term.click();
  await page.keyboard.type('c0de');
  await page.keyboard.press('Enter');
  await expect(claude).toContainText('已登录', { timeout: 20_000 });
  await expect(
    claude.getByRole('button', { name: /^(安装|登录)$/ }),
  ).toHaveCount(0);
  await expect(term).toHaveCount(0);

  // agy has no script on the stand-in server: the failure gives the command to run by hand.
  const agys = accounts.getByRole('region', { name: 'Antigravity 账号' });
  const agy = agys.getByLabel('desk（本机）', { exact: true });
  await agy.getByRole('button', { name: '安装' }).click();
  const failed = agys.getByRole('alert');
  await expect(failed).toContainText('下载不了安装脚本', { timeout: 20_000 });
  await expect(failed).toContainText(`curl -fsSL ${from}/agy.sh | bash`);
  await expect(failed.getByRole('button', { name: '重试' })).toBeVisible();
});

test('Agent settings send a missing agent to its install on this device', async () => {
  const from = await installScripts();
  const rig = await launch({
    riftdArgs: ['--install-from', from],
    noAgents: true,
  });
  close = rig.close;
  const { page } = rig;

  await openSettings(page, 'Agent 配置');
  const head = page
    .getByRole('region', { name: 'Agent 配置' })
    .locator('.as-head');
  await expect(head).toContainText('未安装', { timeout: 20_000 });
  await head.getByRole('button', { name: '去安装' }).click();

  await expect(pageTitle(page)).toHaveText('模型供应商');
  const claude = page
    .getByRole('region', { name: 'Claude Code 账号' })
    .getByLabel('desk（本机）', { exact: true });
  await expect(claude).toContainText('未登录', { timeout: 20_000 });

  await openSettings(page, 'Agent 配置');
  await expect(head).toContainText('未登录', { timeout: 20_000 });
  await head.getByRole('button', { name: '去登录' }).click();
  await expect(page.getByLabel('终端').locator('.xterm-rows')).toContainText(
    'Paste code here if prompted',
    { timeout: 15_000 },
  );
});
