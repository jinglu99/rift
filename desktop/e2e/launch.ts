import { type ChildProcess, spawn } from 'node:child_process';
import fs from 'node:fs';
import net from 'node:net';
import os from 'node:os';
import path from 'node:path';
import { type Browser, chromium, type Page } from '@playwright/test';

const repo = path.resolve(__dirname, '..', '..');

function appExecutable(): string {
  const out = path.join(
    repo,
    'desktop',
    'out',
    `Rift-${process.platform}-${process.arch}`,
  );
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

export type Rig = { page: Page; close: () => Promise<void> };

// Starts riftd (unless withRiftd is false) on a scratch socket with fake agents, then the packaged app.
export async function launch({ withRiftd = true } = {}): Promise<Rig> {
  // Short dir: macOS caps unix socket paths at 104 bytes.
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'rift'));
  const socket = path.join(dir, 'riftd.sock');
  const procs: ChildProcess[] = [];

  if (withRiftd) {
    const riftd = spawn(
      path.join(repo, 'bin', 'riftd'),
      ['up', '--socket', socket],
      {
        env: {
          PATH: `${path.join(repo, 'test', 'fake-agents')}:/usr/bin:/bin`,
          HOME: dir,
          USER: 'tester',
        },
        stdio: 'inherit',
      },
    );
    procs.push(riftd);
    await retry(async () => {
      if (!fs.existsSync(socket)) throw new Error('riftd socket not ready');
    });
  }

  const port = await freePort();
  const app = spawn(
    appExecutable(),
    [
      `--remote-debugging-port=${port}`,
      `--user-data-dir=${path.join(dir, 'electron')}`,
    ],
    { env: { ...process.env, RIFTD_SOCKET: socket }, stdio: 'ignore' },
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

  return {
    page,
    close: async () => {
      await browser.close().catch(() => {});
      for (const p of procs) p.kill();
      fs.rmSync(dir, { recursive: true, force: true });
    },
  };
}
