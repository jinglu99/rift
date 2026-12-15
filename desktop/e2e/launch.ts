import { type ChildProcess, spawn, spawnSync } from 'node:child_process';
import fs from 'node:fs';
import http from 'node:http';
import net from 'node:net';
import os from 'node:os';
import path from 'node:path';
import { type Browser, chromium, type Page } from '@playwright/test';
import { type FakeRiftd, startFakeRiftd } from './fake-riftd';

const repo = path.resolve(__dirname, '..', '..');

// Extracts "<server url>#<code>" from a join command.
export function joinArg(cmd: string): string {
  return /--join '([^']+)'/.exec(cmd)?.[1] ?? '';
}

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
      s.close(() => resolve(port));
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
  return new Promise((resolve, reject) => {
    const req = http.request(
      { socketPath: socket, path: urlPath, method },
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
    req.end(body === undefined ? undefined : JSON.stringify(body));
  });
}

const bin = (name: string) => path.join(repo, 'bin', 'e2e', name);

type Device = { socket: string; home: string; stop: () => Promise<void> };

// Starts the e2e riftd with its own HOME and fake agents; extra goes after `up --socket`.
async function startDevice(
  dir: string,
  extra: string[],
  procs: ChildProcess[],
): Promise<Device> {
  const socket = path.join(dir, 'riftd.sock');
  fs.rmSync(socket, { force: true });
  const p = spawn(bin('riftd'), ['up', '--socket', socket, ...extra], {
    env: {
      PATH: [
        path.join(repo, 'bin', 'fakes'),
        path.join(repo, 'test', 'fake-agents'),
        '/usr/bin',
        '/bin',
      ].join(':'),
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
  };
}

// A rift-server with a fake Tailscale API and a fake tailnet shared by every device in the test.
export type Network = {
  tailnet: string;
  join: string;
  // Starts another device that joins with a command made by the device at socket.
  addDevice: (fromSocket: string, name: string) => Promise<Device>;
};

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
    ['init', '--admin', 'jinglu', '--data-dir', data, '--public-url', base],
    { encoding: 'utf8' },
  );
  const join = joinArg(init.stdout);
  if (init.status !== 0 || !join)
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
    tailnet,
    join,
    addDevice: async (fromSocket, name) => {
      const r = await riftdCall(fromSocket, 'POST', '/v1/devices/join-command');
      const cmd = (r.data as { command?: string } | null)?.command ?? '';
      if (r.status !== 200) throw new Error(`join-command: ${r.status}`);
      const home = path.join(dir, name);
      fs.mkdirSync(home);
      return startDevice(
        home,
        ['--fake-tailnet', tailnet, '--name', name, '--join', joinArg(cmd)],
        procs,
      );
    },
  };
}

// Starts riftd (unless withRiftd is false) on a scratch socket with fake agents and one allowed
// working directory, then the packaged app. With network, this device first joins a fresh rift-server.
// With fake, a stand-in riftd (fake-riftd.ts) answers on the socket instead.
export async function launch({
  withRiftd = true,
  network = false,
  fake = false,
} = {}): Promise<
  Rig & { network?: Network; socket: string; fake?: FakeRiftd }
> {
  // Short dir: macOS caps unix socket paths at 104 bytes.
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'rift'));
  const socket = path.join(dir, 'riftd.sock');
  const workdir = path.join(dir, 'proj');
  fs.mkdirSync(workdir);
  const procs: ChildProcess[] = [];
  let riftd: Device | null = null;
  const net = network ? await startNetwork(dir, procs) : undefined;
  let extra = net
    ? ['--fake-tailnet', net.tailnet, '--name', 'desk', '--join', net.join]
    : [];

  const startRiftd = async () => {
    riftd = await startDevice(dir, extra, procs);
    // Joining happens once; restarts come back with the saved identity.
    if (net) extra = ['--fake-tailnet', net.tailnet, '--name', 'desk'];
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

  const browser: Browser = await retry(() =>
    chromium.connectOverCDP(`http://127.0.0.1:${port}`),
  );
  const page = await retry(async () => {
    const p = browser.contexts()[0]?.pages()[0];
    if (!p) throw new Error('no window yet');
    return p;
  });
  // A device that has not joined moves to settings once riftd answers; wait so tests start from where it settles.
  if ((withRiftd && !net) || fake)
    await page
      .getByRole('navigation', { name: '设置分类' })
      .waitFor({ timeout: 30_000 });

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

// openNewTask opens a blank task from anywhere, settings included (a device that has not joined starts there).
export async function openNewTask(page: Page) {
  const back = page.getByRole('button', { name: '返回任务' });
  if (await back.isVisible()) await back.click();
  await page.getByRole('button', { name: /^新建任务/ }).click();
}

// openSettings opens one settings category from anywhere.
export async function openSettings(page: Page, category: string) {
  const nav = page.getByRole('navigation', { name: '设置分类' });
  if (!(await nav.isVisible()))
    await page.getByRole('button', { name: '设置', exact: true }).click();
  await nav.getByRole('button', { name: category, exact: true }).click();
}

// reloadToTasks reloads the window; a device that has not joined comes back in settings, so it returns to tasks.
export async function reloadToTasks(page: Page) {
  await page.reload();
  await page.getByRole('button', { name: '返回任务' }).click();
}
