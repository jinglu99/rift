import { type ChildProcess, spawn, spawnSync } from 'node:child_process';
import fs from 'node:fs';
import http from 'node:http';
import { createRequire } from 'node:module';
import net from 'node:net';
import os from 'node:os';
import path from 'node:path';
import {
  type Browser,
  chromium,
  expect,
  type Page,
  test,
} from '@playwright/test';
import { type FakeRiftd, startFakeRiftd } from './fake-riftd';

const repo = path.resolve(__dirname, '..', '..');

const out = path.join(
  repo,
  'desktop',
  'out',
  `Rift-${process.platform}-${process.arch}`,
);

// The riftd packaged inside the app (decision 0029).
export function bundledRiftd(): string {
  return process.platform === 'darwin'
    ? path.join(out, 'Rift.app', 'Contents', 'Resources', 'riftd')
    : path.join(out, 'resources', 'riftd');
}

export const repoVersion = () =>
  fs.readFileSync(path.join(repo, 'VERSION'), 'utf8').trim();

function appExecutable(): string {
  const exe =
    {
      darwin: path.join(out, 'Rift.app', 'Contents', 'MacOS', 'Rift'),
      win32: path.join(out, 'Rift.exe'),
    }[process.platform as string] ?? path.join(out, 'Rift');
  if (!fs.existsSync(exe)) throw new Error(`${exe} missing; run make e2e`);
  return exe;
}

function freePort(): Promise<number> {
  return new Promise((resolve, reject) => {
    const s = net.createServer().listen(0, '127.0.0.1', () => {
      const { port } = s.address() as net.AddressInfo;
      // Electron takes no debug port as high as 65535 and listens on another.
      s.close(() => resolve(port === 65_535 ? freePort() : port));
    });
    s.on('error', reject);
  });
}

async function retry<T>(fn: () => Promise<T>, ms = 15_000): Promise<T> {
  const deadline = Date.now() + ms;
  for (;;) {
    try {
      return await fn();
    } catch (e) {
      if (Date.now() > deadline) throw e;
      await new Promise((r) => setTimeout(r, 100));
    }
  }
}

export type Rig = {
  page: Page;
  workdir: string;
  stopRiftd: () => Promise<void>;
  startRiftd: () => Promise<void>;
  close: () => Promise<void>;
  // System notifications the app asked for, from its RIFT_NOTIFY_LOG.
  notes: () => { key: string; title: string; body: string }[];
};

export function riftdCall(
  socket: string,
  method: string,
  urlPath: string,
  body?: unknown,
): Promise<{ status: number; data: unknown }> {
  // Node sends a DELETE body without chunking, so its length must be given or riftd reads no body.
  const data = body === undefined ? undefined : JSON.stringify(body);
  const headers =
    data === undefined
      ? {}
      : {
          'Content-Type': 'application/json',
          'Content-Length': Buffer.byteLength(data),
        };
  return new Promise((resolve, reject) => {
    const req = http.request(
      { socketPath: socket, path: urlPath, method, headers },
      (res) => {
        let text = '';
        res.setEncoding('utf8');
        res.on('data', (c) => (text += c));
        res.on('end', () => {
          let data: unknown = null;
          try {
            data = JSON.parse(text);
          } catch {
            // Non-JSON bodies are only checked by status.
          }
          resolve({ status: res.statusCode ?? 0, data });
        });
      },
    );
    req.on('error', reject);
    req.end(data);
  });
}

const bin = (name: string) => path.join(repo, 'bin', 'e2e', name);

// startFakeAnthropic runs test/fake-anthropic on loopback with one accepted key and returns its URL.
export async function startFakeAnthropic(
  key: string,
  ...flags: string[]
): Promise<{ url: string; stop: () => Promise<void> }> {
  const p = spawn(bin('fake-anthropic'), ['--key', key, ...flags], {
    stdio: ['ignore', 'pipe', 'inherit'],
  });
  const url = await new Promise<string>((resolve, reject) => {
    p.stdout!.once('data', (b: Buffer) => resolve(b.toString().trim()));
    p.once('exit', () => reject(new Error('fake-anthropic exited')));
  });
  return {
    url,
    stop: () =>
      new Promise((r) => {
        if (p.exitCode !== null || p.signalCode !== null) return r();
        p.once('exit', () => r());
        p.kill();
      }),
  };
}

// Failures that only show up now and then on CI leave evidence in the log: the page's crashes and errors,
// and after a failed test every riftd goroutine's stack (SIGQUIT).
function watchPage(page: Page) {
  const at = () => new Date().toISOString();
  page.on('crash', () => console.log(`[e2e] ${at()} renderer crashed`));
  page.on('pageerror', (e) =>
    console.log(`[e2e] ${at()} page error: ${e.stack ?? e}`),
  );
}

async function dumpIfFailed(procs: ChildProcess[]) {
  let failed = false;
  try {
    const info = test.info();
    failed = info.status !== info.expectedStatus;
  } catch {
    return;
  }
  if (!failed) return;
  const riftds = procs.filter(
    (p) =>
      p.spawnargs[0] === bin('riftd') &&
      p.exitCode === null &&
      p.signalCode === null,
  );
  await Promise.all(
    riftds.map(
      (p) =>
        new Promise((r) => {
          p.once('exit', r);
          p.kill('SIGQUIT');
        }),
    ),
  );
}

type Device = {
  socket: string;
  home: string;
  stop: () => Promise<void>;
  // Keeps every answer back until resume, as a busy device does.
  pause: () => void;
  resume: () => void;
};

// Starts the e2e riftd with its own HOME and fake agents (none when noAgents); extra goes after `up --socket`.
async function startDevice(
  dir: string,
  extra: string[],
  procs: ChildProcess[],
  noAgents = false,
): Promise<Device> {
  const socket = path.join(dir, 'riftd.sock');
  fs.rmSync(socket, { force: true });
  const fakes = [
    path.join(repo, 'bin', 'fakes'),
    path.join(repo, 'test', 'fake-agents'),
  ];
  const p = spawn(bin('riftd'), ['up', '--socket', socket, ...extra], {
    env: {
      PATH: [...(noAgents ? [] : fakes), '/usr/bin', '/bin'].join(':'),
      HOME: dir,
      USER: 'tester',
    },
    stdio: 'inherit',
  });
  procs.push(p);
  await retry(async () => {
    if ((await riftdCall(socket, 'GET', '/v1/workdirs')).status !== 200)
      throw new Error('riftd not ready');
  });
  return {
    socket,
    home: dir,
    stop: () =>
      new Promise((r) => {
        if (p.exitCode !== null || p.signalCode !== null) return r();
        p.once('exit', () => r());
        p.kill('SIGKILL');
      }),
    pause: () => void p.kill('SIGSTOP'),
    resume: () => void p.kill('SIGCONT'),
  };
}

export const admin = { login: 'jinglu', password: 'correct horse' };
const fastHash = { RIFT_TEST_PASSWORD_ITERATIONS: '1000' };
// Shares and removals reach other devices within a second instead of a minute.
const trustRefresh = '--trust-refresh=500ms';
// What was read goes from the board after seconds instead of ten minutes.
const readWait = '--read-wait=3s';

// A rift-server with a fake Tailscale API and a fake tailnet shared by every device in the test.
export type Network = {
  url: string;
  tailnet: string;
  // Starts another device and logs it in, as the admin unless body says otherwise; first runs before that.
  addDevice: (
    name: string,
    body?: Record<string, string>,
    first?: (d: Device) => Promise<void>,
  ) => Promise<AddedDevice>;
};

export type AddedDevice = Device & {
  // Kills its riftd unless that is gone already, and starts it again with what it had.
  restart: () => Promise<void>;
};

async function loginDevice(
  socket: string,
  body: Record<string, string>,
): Promise<void> {
  const r = await riftdCall(socket, 'POST', '/v1/login', body);
  if (r.status !== 200)
    throw new Error(`login: ${r.status} ${JSON.stringify(r.data)}`);
}

const asAdmin = (url: string) => ({ server_url: url, ...admin });

// setAgentPrefs saves one agent's model settings for the account the device at socket is logged in as.
export async function setAgentPrefs(
  socket: string,
  agent: 'claude-code' | 'agy',
  over: Record<string, unknown> = {},
): Promise<void> {
  const r = await riftdCall(
    socket,
    'PUT',
    `/v1/account/server/agent-prefs/${agent}`,
    {
      default_provider_id: '',
      default_model: '',
      default_effort: '',
      hidden_models: [],
      revision: 0,
      ...over,
    },
  );
  if (r.status !== 200)
    throw new Error(`agent prefs: ${r.status} ${JSON.stringify(r.data)}`);
}

async function startNetwork(
  dir: string,
  procs: ChildProcess[],
): Promise<Network> {
  const tsapi = spawn(bin('fake-tsapi'), [], {
    stdio: ['ignore', 'pipe', 'inherit'],
  });
  procs.push(tsapi);
  const tsURL = await new Promise<string>((resolve, reject) => {
    tsapi.stdout!.once('data', (b: Buffer) => resolve(b.toString().trim()));
    tsapi.once('exit', () => reject(new Error('fake-tsapi exited')));
  });
  const port = await freePort();
  const base = `http://127.0.0.1:${port}`;
  const data = path.join(dir, 'server');
  const init = spawnSync(
    bin('rift-server'),
    ['init', '--admin', admin.login, '--data-dir', data, '--public-url', base],
    {
      encoding: 'utf8',
      input: `${admin.password}\n${admin.password}\n`,
      env: { ...process.env, ...fastHash },
    },
  );
  if (init.status !== 0)
    throw new Error(`rift-server init: ${init.stdout}${init.stderr}`);
  procs.push(
    spawn(
      bin('rift-server'),
      [
        'serve',
        '--addr',
        `127.0.0.1:${port}`,
        '--data-dir',
        data,
        '--public-url',
        base,
      ],
      {
        env: {
          ...process.env,
          ...fastHash,
          TS_OAUTH_CLIENT_ID: 'fake-client',
          TS_OAUTH_CLIENT_SECRET: 'fake-secret',
          TS_API_URL: tsURL,
        },
        stdio: 'inherit',
      },
    ),
  );
  await retry(async () => {
    const r = await fetch(`${base}/healthz`);
    if (!r.ok) throw new Error('rift-server not ready');
  });
  const tailnet = path.join(dir, 'tn');
  return {
    url: base,
    tailnet,
    addDevice: async (name, body, first) => {
      const home = path.join(dir, name);
      fs.mkdirSync(home);
      const start = () =>
        startDevice(
          home,
          ['--fake-tailnet', tailnet, '--name', name, trustRefresh, readWait],
          procs,
        );
      const d: AddedDevice = {
        ...(await start()),
        restart: async () => {
          await d.stop();
          Object.assign(d, await start());
        },
      };
      await first?.(d);
      await loginDevice(d.socket, body ?? asAdmin(base));
      return d;
    },
  };
}

// Starts a rift-server and riftd (unless withRiftd is false) on a scratch socket with fake agents and
// one allowed working directory, then the packaged app. riftd is logged in as the admin on its first
// start unless loggedIn is false. With fake, a stand-in riftd (fake-riftd.ts) answers on the socket instead.
// riftdArgs go to this device's riftd; noAgents leaves the fake agents off its PATH; setup prepares the
// working directory before the app mounts, so pages that read it once see the state they start with.
export async function launch({
  withRiftd = true,
  loggedIn = true,
  fake = false,
  riftdArgs = [] as string[],
  noAgents = false,
  setup,
}: {
  withRiftd?: boolean;
  loggedIn?: boolean;
  fake?: boolean;
  riftdArgs?: string[];
  noAgents?: boolean;
  setup?: (workdir: string) => void;
} = {}): Promise<
  Rig & { network?: Network; socket: string; fake?: FakeRiftd }
> {
  // Short dir: macOS caps unix socket paths at 104 bytes.
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'rift'));
  const socket = path.join(dir, 'riftd.sock');
  const workdir = path.join(dir, 'proj');
  fs.mkdirSync(workdir);
  setup?.(workdir);
  const procs: ChildProcess[] = [];
  let riftd: Device | null = null;
  const net = fake ? undefined : await startNetwork(dir, procs);
  let first = true;

  const startRiftd = async () => {
    riftd = await startDevice(
      dir,
      [
        '--fake-tailnet',
        net!.tailnet,
        '--name',
        'desk',
        trustRefresh,
        readWait,
        ...riftdArgs,
      ],
      procs,
      noAgents,
    );
    // Logging in happens once; restarts come back with the saved account.
    if (first && loggedIn) {
      await loginDevice(socket, asAdmin(net!.url));
    }
    first = false;
  };
  const stopRiftd = async () => {
    const d = riftd;
    riftd = null;
    await d?.stop();
  };

  const fakeRiftd = fake ? await startFakeRiftd(socket) : undefined;
  if (withRiftd && !fake) {
    await startRiftd();
    const { status } = await riftdCall(socket, 'POST', '/v1/workdirs', {
      path: fs.realpathSync(workdir),
    });
    if (status !== 200) throw new Error(`allowlist workdir: ${status}`);
  }

  const notes = path.join(dir, 'notes.log');
  const port = await freePort();
  const app = spawn(
    appExecutable(),
    [
      `--remote-debugging-port=${port}`,
      `--user-data-dir=${path.join(dir, 'electron')}`,
    ],
    {
      env: { ...process.env, RIFTD_SOCKET: socket, RIFT_NOTIFY_LOG: notes },
      stdio: 'ignore',
    },
  );
  procs.push(app);

  // A connection made while the window is still being created can stall; try again instead of waiting it out.
  let browser: Browser;
  try {
    browser = await retry(
      () =>
        chromium.connectOverCDP(`http://127.0.0.1:${port}`, { timeout: 5_000 }),
      30_000,
    );
  } catch (e) {
    // Whether the app is still up tells a window that never answered from an app that died on start.
    const state =
      app.exitCode === null && app.signalCode === null
        ? 'still running'
        : `exited (${app.exitCode ?? app.signalCode})`;
    throw new Error(
      `the app's debug port did not answer; the app ${state}: ${e instanceof Error ? e.message : String(e)}`,
    );
  }
  const page = await retry(async () => {
    const p = browser.contexts()[0]?.pages()[0];
    if (!p) throw new Error('no window yet');
    return p;
  });
  watchPage(page);
  // CI Macs have a 1024-wide screen that shrinks the window; pin the app's default size so layouts match.
  await page.setViewportSize({ width: 1280, height: 800 });
  // The fake riftd starts logged out; wait for the login page so tests start from where it settles.
  if (fake)
    await page.getByRole('form', { name: '登录' }).waitFor({ timeout: 30_000 });

  return {
    page,
    socket,
    network: net,
    fake: fakeRiftd,
    workdir: fs.realpathSync(workdir),
    stopRiftd,
    startRiftd,
    notes: () =>
      fs.existsSync(notes)
        ? fs
            .readFileSync(notes, 'utf8')
            .split('\n')
            .filter(Boolean)
            .map((l) => JSON.parse(l))
        : [],
    close: async () => {
      await dumpIfFailed(procs);
      await browser.close().catch(() => {});
      await fakeRiftd?.close();
      await Promise.all(
        procs.map(
          (p) =>
            new Promise((r) => {
              if (p.exitCode !== null || p.signalCode !== null) return r(null);
              p.once('exit', r);
              p.kill();
            }),
        ),
      );
      fs.rmSync(dir, {
        recursive: true,
        force: true,
        maxRetries: 5,
        retryDelay: 100,
      });
    },
  };
}

// openNewTask opens a blank task from anywhere, settings included.
export async function openNewTask(page: Page) {
  const back = page.getByRole('button', { name: '关闭设置' });
  if (await back.isVisible()) await back.click();
  await page.getByRole('button', { name: /^新建\s*⌘N/ }).click();
}

// pressAtCommit presses ⌘key as soon as selector first appears: in the same task as the commit that put it
// there, before the effects React keeps for after the next paint, and with nothing focused, as on a page that
// has just been swapped for another.
export function pressAtCommit(page: Page, selector: string, key: string) {
  return page.evaluate(
    ({ selector, key }) => {
      new MutationObserver((_, watch) => {
        if (!document.querySelector(selector)) return;
        watch.disconnect();
        (document.activeElement as HTMLElement | null)?.blur();
        document.body.dispatchEvent(
          new KeyboardEvent('keydown', {
            key,
            metaKey: true,
            bubbles: true,
            cancelable: true,
          }),
        );
      }).observe(document.documentElement, { childList: true, subtree: true });
    },
    { selector, key },
  );
}

// pick opens a composer menu, such as 执行设备 or 权限模式, and picks one choice in it.
export async function pick(page: Page, menu: string, choice: string) {
  await page.getByRole('button', { name: menu, exact: true }).click();
  await page
    .getByRole('menu', { name: menu })
    .getByRole('menuitemradio', { name: choice })
    .click();
}

// pickModel chooses an agent and a model in the composer's "Agent 和模型" menu. group names the quota, such as
// "box 上登录的账号" or a provider, and is opened when folded; without model the group's first model is taken.
export async function pickModel(
  page: Page,
  agent: 'Claude Code' | 'Antigravity',
  model?: string,
  group?: string,
) {
  await page.getByRole('button', { name: 'Agent 和模型', exact: true }).click();
  const menu = page.getByRole('menu', { name: 'Agent 和模型' });
  await menu
    .getByRole('group', { name: 'Agent', exact: true })
    .getByRole('menuitemradio', { name: agent })
    .click();
  const scope = group
    ? menu.getByRole('group', { name: group, exact: true })
    : menu.locator('.am-models');
  if (group) {
    const head = scope.locator('.am-gh');
    if ((await head.getAttribute('aria-expanded')) === 'false')
      await head.click();
  }
  const item = model
    ? scope.getByRole('menuitemradio', { name: model })
    : scope.locator('.am-model').first();
  await item.click();
  await expect(menu).toHaveCount(0);
}

// expectPicked checks which choice a composer menu has, then closes it again.
export async function expectPicked(page: Page, menu: string, choice: string) {
  await page.getByRole('button', { name: menu, exact: true }).click();
  // A menu can hold several groups, such as the Agent and the model, each with its own pick.
  await expect(
    page
      .getByRole('menu', { name: menu })
      .getByRole('menuitemradio', { name: choice, checked: true }),
  ).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(page.getByRole('menu', { name: menu })).toHaveCount(0);
}

// pageTitle is the title of what is open: a top-level settings page or a device draws it in the page, everything else in the header.
export const pageTitle = (page: Page) =>
  page.locator('.head .title:visible, .phead h1, .dhead h1 .n');

// groups are the parts of the sidebar without 最近, whose tasks are in their groups as well.
export const groups = (page: Page) =>
  page
    .getByRole('navigation', { name: '任务' })
    .locator('section:not([aria-label="最近"])');

// taskGroup is a part of the sidebar by its name: 等你处理, 最近, 对话, a project or a device.
export const taskGroup = (page: Page, name: string) =>
  page
    .getByRole('navigation', { name: '任务' })
    .getByRole('region', { name, exact: true });

// turnTo shows one of the two pages of the sidebar, which are there once there is a boss.
export const turnTo = (page: Page, name: '任务' | '总管') =>
  page
    .getByRole('tablist', { name: '任务和总管' })
    .getByRole('tab', { name: new RegExp(`^${name}`) })
    .click();

// openProjectMenu opens the menu of a project's group, whose buttons only show under the mouse.
export async function openProjectMenu(page: Page, name: string) {
  const group = taskGroup(page, name);
  await group.locator('.sec').hover();
  await group.getByRole('button', { name: `${name} 的更多操作` }).click();
  return page.getByRole('menu', { name: `${name} 的操作` });
}

// arrange picks how the sidebar groups or sorts the tasks.
export async function arrange(page: Page, choice: string) {
  await page.getByRole('button', { name: /^分组和排序/ }).click();
  await page
    .getByRole('menu', { name: '分组和排序' })
    .getByRole('menuitemradio', { name: choice })
    .click();
}

// openSettings opens one settings category from anywhere.
export async function openSettings(page: Page, category: string) {
  const nav = page.getByRole('navigation', { name: '设置分类' });
  if (!(await nav.isVisible()))
    await page.getByRole('button', { name: '设置', exact: true }).click();
  await nav.getByRole('button', { name: category, exact: true }).click();
}

// reloadToTasks reloads the window and waits for the task list to come back.
export async function reloadToTasks(page: Page) {
  await page.reload();
  await page
    .getByRole('button', { name: /^新建\s*⌘N/ })
    .waitFor({ timeout: 30_000 });
}

export type WebRig = {
  page: Page;
  url: string;
  // The device the browser works on, with one allowed working directory.
  box: AddedDevice;
  workdir: string;
  close: () => Promise<void>;
};

// Starts a rift-server serving the web app, a logged-in device "box" (unless withDevice is false),
// and a plain browser window on the server's page, logged out.
export async function launchWeb({ withDevice = true } = {}): Promise<WebRig> {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'rift'));
  const procs: ChildProcess[] = [];
  const net = await startNetwork(dir, procs);
  let box: AddedDevice | undefined;
  let workdir = '';
  if (withDevice) {
    box = await net.addDevice('box');
    fs.mkdirSync(path.join(box.home, 'proj'));
    workdir = fs.realpathSync(path.join(box.home, 'proj'));
    const { status } = await riftdCall(box.socket, 'POST', '/v1/workdirs', {
      path: workdir,
    });
    if (status !== 200) throw new Error(`allowlist workdir: ${status}`);
  }

  const port = await freePort();
  // The electron package exports its binary's path; spawning it directly leaves no wrapper process behind.
  const electron = createRequire(__filename)('electron') as string;
  const shell = spawn(
    electron,
    [
      path.join(__dirname, 'webshell.cjs'),
      `--remote-debugging-port=${port}`,
      `--user-data-dir=${path.join(dir, 'browser')}`,
      ...(process.platform === 'linux' ? ['--no-sandbox'] : []),
    ],
    { env: { ...process.env, RIFT_WEB_URL: net.url }, stdio: 'ignore' },
  );
  procs.push(shell);
  // A connection made while the window is still being created can stall; try again instead of waiting it out.
  const browser: Browser = await retry(
    () =>
      chromium.connectOverCDP(`http://127.0.0.1:${port}`, { timeout: 5_000 }),
    30_000,
  );
  const page = await retry(async () => {
    const p = browser.contexts()[0]?.pages()[0];
    if (!p) throw new Error('no window yet');
    return p;
  });
  watchPage(page);
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.getByRole('form', { name: '登录' }).waitFor({ timeout: 30_000 });

  return {
    page,
    url: net.url,
    box: box!,
    workdir,
    close: async () => {
      await dumpIfFailed(procs);
      await browser.close().catch(() => {});
      await Promise.all(
        procs.map(
          (p) =>
            new Promise((r) => {
              if (p.exitCode !== null || p.signalCode !== null) return r(null);
              p.once('exit', r);
              p.kill();
            }),
        ),
      );
      fs.rmSync(dir, {
        recursive: true,
        force: true,
        maxRetries: 5,
        retryDelay: 100,
      });
    },
  };
}

// loginWeb signs the web app in as the admin.
export async function loginWeb(page: Page) {
  const form = page.getByRole('form', { name: '登录' });
  await form.getByLabel('登录名').fill(admin.login);
  await form.getByLabel('密码').fill(admin.password);
  await form.getByRole('button', { name: '登录' }).click();
  await page
    .getByRole('button', { name: /^新建\s*⌘N/ })
    .waitFor({ timeout: 30_000 });
}
