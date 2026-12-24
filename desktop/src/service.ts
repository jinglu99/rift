import { execFile } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import type { Reply } from './riftd';
import type { Info } from '../../shared/types';
import type { Variant } from '../../shared/variant';
import { variant } from './variant';

// What the renderer is told about this device's background service (decision 0029).
export type InstallReason = 'missing' | 'moved' | 'stopped' | 'outdated';

// An install in progress: why, which riftd version it puts in, and when it started (ms since epoch).
export type Install = { reason: InstallReason; version: string; since: number };

export type ServiceState =
  // Without install, the app is still checking whether it has to install at all.
  | { state: 'starting'; install?: Install }
  // managed: registered as a login service from this app's own riftd; false in development.
  | { state: 'ready'; managed: boolean }
  | {
      state: 'failed';
      message: string;
      install?: Install & { waited: number };
    };

export type Plan =
  | { action: 'connect' }
  | { action: 'install'; reason: InstallReason };

// plan decides whether this app has to (re)register its bundled riftd before connecting.
export function plan(input: {
  override: boolean;
  bundled: string | null;
  registered: string | null;
  running: Info | null;
  appVersion: string;
}): Plan {
  if (input.override || !input.bundled) return { action: 'connect' };
  if (!input.registered) return { action: 'install', reason: 'missing' };
  if (input.registered !== input.bundled)
    return { action: 'install', reason: 'moved' };
  // A registered service that does not answer may have been unloaded; installing loads it again.
  if (!input.running) return { action: 'install', reason: 'stopped' };
  if (input.running.riftd_version !== input.appVersion)
    return { action: 'install', reason: 'outdated' };
  return { action: 'connect' };
}

function unescapeXML(s: string): string {
  return s
    .replace(/&lt;/g, '<')
    .replace(/&gt;/g, '>')
    .replace(/&quot;/g, '"')
    .replace(/&apos;/g, "'")
    .replace(/&#(\d+);/g, (_m, n: string) => String.fromCodePoint(Number(n)))
    .replace(/&amp;/g, '&');
}

// launchdBinary reads the program path from a plist written by `riftd service install`.
export function launchdBinary(plist: string): string | null {
  const m =
    /<key>ProgramArguments<\/key>\s*<array>\s*<string>([^<]*)<\/string>/.exec(
      plist,
    );
  return m ? unescapeXML(m[1]) : null;
}

// systemdBinary reads the program path from ExecStart, undoing internal/service's systemdQuote.
export function systemdBinary(unit: string): string | null {
  const line = /^ExecStart=(.*)$/m.exec(unit)?.[1];
  if (!line) return null;
  let word: string;
  if (line.startsWith('"')) {
    const m = /^"((?:[^"\\]|\\.)*)"/.exec(line);
    if (!m) return null;
    word = m[1].replace(/\\(.)/g, '$1');
  } else {
    word = line.split(/\s/)[0];
  }
  return word.replace(/\$\$/g, '$').replace(/%%/g, '%');
}

// serviceFile is where `riftd service install` registers the service, or null if unsupported here.
export function serviceFile(
  platform: string,
  home: string,
  v: Variant,
): { path: string; parse: (text: string) => string | null } | null {
  switch (platform) {
    case 'darwin':
      return {
        path: `${home}/Library/LaunchAgents/${v.label}.plist`,
        parse: launchdBinary,
      };
    case 'linux':
      return {
        path: `${home}/.config/systemd/user/${v.unit}`,
        parse: systemdBinary,
      };
  }
  return null;
}

const marker = '__RIFT_PATH__';

// The command that prints the login shell's PATH between markers, so rc-file chatter is ignored.
export function loginPathCommand(shell: string): [string, string[]] {
  return [shell, ['-ilc', `printf '${marker}%s${marker}' "$PATH"`]];
}

export function parseLoginPath(out: string): string | null {
  const m = new RegExp(`${marker}(.*?)${marker}`, 's').exec(out);
  return m && m[1].trim() ? m[1].trim() : null;
}

// Apps opened from the Dock get a minimal PATH; keep the usual install locations of Agent CLIs reachable.
export function fallbackPath(
  current: string | undefined,
  home: string,
): string {
  const dirs = (current ?? '').split(':').filter(Boolean);
  for (const d of [
    `${home}/.local/bin`,
    '/opt/homebrew/bin',
    '/usr/local/bin',
    '/usr/bin',
    '/bin',
  ])
    if (!dirs.includes(d)) dirs.push(d);
  return dirs.join(':');
}

export type Deps = {
  override: boolean;
  bundled: string | null;
  appVersion: string;
  // Path of the binary the registered service runs, or null when none is registered.
  registered: () => Promise<string | null>;
  info: () => Promise<Reply<Info>>;
  loginPath: () => Promise<string>;
  // Runs the bundled riftd with args and only PATH/HOME in its environment; rejects with its output.
  runRiftd: (args: string[], path: string) => Promise<void>;
  sleep: (ms: number) => Promise<void>;
  now: () => number;
  timeoutMs?: number;
  // Told when an install starts, so the startup page can say why it is waiting.
  onProgress?: (s: ServiceState) => void;
};

// ensureService registers or upgrades the bundled riftd as needed, then waits until it answers.
export async function ensureService(d: Deps): Promise<ServiceState> {
  const first = await d.info();
  const p = plan({
    override: d.override,
    bundled: d.bundled,
    registered: d.override || !d.bundled ? null : await d.registered(),
    running: first.ok ? first.data : null,
    appVersion: d.appVersion,
  });
  if (p.action === 'connect') {
    if (d.override || !d.bundled) return { state: 'ready', managed: false };
    return { state: 'ready', managed: true };
  }
  const install: Install = {
    reason: p.reason,
    version: d.appVersion,
    since: d.now(),
  };
  d.onProgress?.({ state: 'starting', install });
  const failed = (message: string): ServiceState => ({
    state: 'failed',
    message,
    install: { ...install, waited: d.now() - install.since },
  });
  try {
    await d.runRiftd(['service', 'install'], await d.loginPath());
  } catch (e) {
    return failed(
      `没能注册后台服务：${e instanceof Error ? e.message : String(e)}`,
    );
  }
  const timeout = d.timeoutMs ?? 20_000;
  const deadline = d.now() + timeout;
  for (;;) {
    const r = await d.info();
    // Right after an upgrade the old riftd may still answer for a moment.
    if (r.ok && r.data.riftd_version === d.appVersion)
      return { state: 'ready', managed: true };
    if (d.now() >= deadline)
      return failed(
        r.ok
          ? `后台服务还是旧版本 ${r.data.riftd_version}，应为 ${d.appVersion}`
          : `等了 ${Math.round(timeout / 1000)} 秒还是连不上后台服务`,
      );
    await d.sleep(250);
  }
}

// systemDeps wires ensureService to this computer; bundled is the app's own riftd, if packaged.
export function systemDeps(o: {
  bundled: string | null;
  appVersion: string;
  info: () => Promise<Reply<Info>>;
}): Deps {
  const home = os.homedir();
  const file = serviceFile(process.platform, home, variant);
  let bundled: string | null = null;
  if (file && o.bundled && fs.existsSync(o.bundled))
    bundled = fs.realpathSync(o.bundled);
  return {
    override: Boolean(process.env.RIFTD_SOCKET),
    bundled,
    appVersion: o.appVersion,
    info: o.info,
    registered: async () => {
      if (!file) return null;
      try {
        const bin = file.parse(await fs.promises.readFile(file.path, 'utf8'));
        return bin && fs.existsSync(bin) ? fs.realpathSync(bin) : bin;
      } catch {
        return null;
      }
    },
    loginPath: () =>
      new Promise((resolve) => {
        const [shell, args] = loginPathCommand(
          process.env.SHELL || os.userInfo().shell || '/bin/sh',
        );
        execFile(shell, args, { timeout: 5_000 }, (_err, stdout) =>
          resolve(
            parseLoginPath(String(stdout)) ??
              fallbackPath(process.env.PATH, home),
          ),
        );
      }),
    runRiftd: (args, path) =>
      new Promise((resolve, reject) => {
        if (!bundled) return reject(new Error('安装包里没有 riftd'));
        // Only PATH reaches the service file; nothing else from this process is passed on.
        execFile(
          bundled,
          args,
          { env: { PATH: path, HOME: home }, timeout: 60_000 },
          (err, stdout, stderr) => {
            if (!err) return resolve();
            const out = `${stderr}${stdout}`.trim();
            reject(new Error(out || err.message));
          },
        );
      }),
    sleep: (ms) => new Promise((r) => setTimeout(r, ms)),
    now: () => Date.now(),
  };
}
