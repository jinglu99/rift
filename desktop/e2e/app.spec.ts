import { expect, test } from '@playwright/test';
import { launch, type Rig } from './launch';

let rig: Rig | undefined;
test.afterEach(async () => {
  await rig?.close();
  rig = undefined;
});

async function newTask(rig: Rig, prompt: string) {
  const { page } = rig;
  await page.getByRole('button', { name: '新建任务' }).click();
  await expect(page.getByLabel('工作目录')).toHaveValue(rig.workdir);
  await page.getByLabel('要做的事').fill(prompt);
  await page.getByLabel('要做的事').press('Enter');
}

test('opens on a new task with this device and Claude Code', async () => {
  rig = await launch();
  const { page } = rig;
  await expect(page.getByText('要做什么？')).toBeVisible();
  await expect(page.getByLabel('引擎')).toHaveValue('claude-code');
  await expect(page.getByText('还没有任务')).toBeVisible();
});

test('new task waits for approval, ⌘↵ approves, and it finishes', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[bash go test ./...]]');

  const dock = page.getByRole('region', { name: '权限确认' });
  await expect(dock.getByText('想执行命令')).toBeVisible();
  await expect(dock.getByText('go test ./...', { exact: true })).toBeVisible();
  await expect(page.getByRole('region', { name: '等你处理' })).toContainText(
    '[[bash go test ./...]]',
  );

  await page.keyboard.press('Meta+Enter');
  await expect(dock).toHaveCount(0);
  await expect(page.getByRole('region', { name: '今天完成' })).toContainText(
    '[[bash go test ./...]]',
  );
  await page.getByText('运行 go test ./...').click();
  await expect(page.getByText('ok: go test ./...')).toBeVisible();
});

test('deny with a reason, then always allow a command prefix', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '[[bash rm -rf build]]');
  const dock = page.getByRole('region', { name: '权限确认' });
  await expect(dock).toBeVisible();
  await page.getByLabel('消息').fill('别删 build');
  await dock.getByRole('button', { name: '拒绝并说明…' }).click();
  await expect(dock).toHaveCount(0);
  await expect(page.getByText('你拒绝了')).toBeVisible();

  await page.getByLabel('消息').fill('[[bash go test ./a]]');
  await page.getByLabel('消息').press('Enter');
  await dock.getByRole('button', { name: '本任务内总是允许 go test' }).click();
  await expect(page.getByText('运行 go test ./a')).toBeVisible();
  await page.getByLabel('消息').fill('[[bash go test ./b]]');
  await page.getByLabel('消息').press('Enter');
  await expect(page.getByText('运行 go test ./b')).toBeVisible();
  await expect(page.getByRole('region', { name: '今天完成' })).toBeVisible();
  await expect(dock).toHaveCount(0);
});

test('reconnects after riftd restarts and catches up', async () => {
  rig = await launch();
  const { page } = rig;
  await newTask(rig, '你好');
  await expect(page.getByText('收到：你好')).toBeVisible();

  await rig.stopRiftd();
  await expect(page.getByText('本机后台服务 riftd 没有响应')).toBeVisible();
  await rig.startRiftd();
  await expect(page.getByText('本机后台服务 riftd 没有响应')).toHaveCount(0, {
    timeout: 15_000,
  });

  await page.getByLabel('消息').fill('[[recall]]');
  await page.getByLabel('消息').press('Enter');
  await expect(page.getByText('上一条：你好')).toBeVisible();
  await expect(page.getByText('收到：你好')).toHaveCount(1);
});

test('says how to start riftd when it is not running', async () => {
  rig = await launch({ withRiftd: false });
  await expect(rig.page.getByText('连不上本机后台服务 riftd')).toBeVisible();
  await expect(rig.page.getByText('riftd up', { exact: true })).toBeVisible();
});

test('the renderer runs under a content security policy', async () => {
  rig = await launch();
  const csp = await rig.page
    .locator('meta[http-equiv="Content-Security-Policy"]')
    .getAttribute('content');
  expect(csp).toContain("script-src 'self'");
  expect(csp).not.toContain('unsafe-eval');
});
