import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { afterEach, describe, expect, it } from 'vitest';
import {
  type Deps,
  ensureService,
  fallbackPath,
  launchdBinary,
  loginPathCommand,
  parseLoginPath,
  plan,
  serviceFile,
  systemdBinary,
  systemDeps,
} from './service';
import { variantNamed } from '../../shared/variant';

const release = variantNamed('');
import type { Reply } from './riftd';
import type { Info } from '../../shared/types';

const bundled = '/Applications/Rift.app/Contents/Resources/riftd';

function info(version: string): Info {
  return {
    device_id: '',
    name: 'mbp',
    owner: '',
    platform: 'darwin/arm64',
    riftd_version: version,
    service: { installed: false, managed_by: 'manual' },
    protocol: 1,
    agents: null,
    workdirs: null,
    load: { cpu: 0, mem_used: 0, mem_total: 0, disk: 0, running_tasks: 0 },
  };
}

describe('plan', () => {
  const base = {
    override: false,
    bundled,
    registered: bundled,
    running: info('0.2.0'),
    appVersion: '0.2.0',
  };
  it.each([
    ['nothing to do when all match', {}, { action: 'connect' }],
    [
      'skips everything with RIFTD_SOCKET',
      { override: true, registered: null, running: null },
      { action: 'connect' },
    ],
    [
      'only connects without a bundled riftd (npm start)',
      { bundled: null, registered: null },
      { action: 'connect' },
    ],
    [
      'installs when no service is registered',
      { registered: null },
      { action: 'install', reason: 'missing' },
    ],
    [
      'installs when the service runs another riftd',
      { registered: '/Users/me/Downloads/Rift.app/Contents/Resources/riftd' },
      { action: 'install', reason: 'moved' },
    ],
    [
      'installs when the registered service does not answer',
      { running: null },
      { action: 'install', reason: 'stopped' },
    ],
    [
      'reinstalls when the running riftd is another version',
      { running: info('0.1.1') },
      { action: 'install', reason: 'outdated' },
    ],
  ])('%s', (_name, patch, want) => {
    expect(plan({ ...base, ...patch })).toEqual(want);
  });
});

describe('service file parsing', () => {
  it('reads the binary from a launchd plist', () => {
    const plist = `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>dev.rift.riftd</string>
	<key>ProgramArguments</key>
	<array>
		<string>/Applications/R&amp;D/Rift.app/Contents/Resources/riftd</string>
		<string>up</string>
	</array>
</dict>
</plist>`;
    expect(launchdBinary(plist)).toBe(
      '/Applications/R&D/Rift.app/Contents/Resources/riftd',
    );
    expect(launchdBinary('<plist></plist>')).toBeNull();
    expect(
      launchdBinary(
        '<key>ProgramArguments</key><array><string>/opt/&#82;ift/riftd</string>',
      ),
    ).toBe('/opt/Rift/riftd');
  });

  it.each([
    ['ExecStart=/opt/rift/riftd up', '/opt/rift/riftd'],
    ['ExecStart="/opt/my rift/riftd" up', '/opt/my rift/riftd'],
    ['ExecStart="/opt/a \\"b\\"/riftd" up', '/opt/a "b"/riftd'],
    ['ExecStart=/opt/100%%/$$x/riftd up', '/opt/100%/$x/riftd'],
  ])('reads the binary from %s', (line, want) => {
    expect(systemdBinary(`[Service]\n${line}\nRestart=on-failure\n`)).toBe(
      want,
    );
  });

  it('returns null for a unit without ExecStart', () => {
    expect(systemdBinary('[Service]\n')).toBeNull();
  });

  it('knows where each system keeps the service', () => {
    expect(serviceFile('darwin', '/Users/me', release)?.path).toBe(
      '/Users/me/Library/LaunchAgents/dev.rift.riftd.plist',
    );
    expect(serviceFile('linux', '/home/me', release)?.path).toBe(
      '/home/me/.config/systemd/user/riftd.service',
    );
    expect(serviceFile('win32', 'C:\\Users\\me', release)).toBeNull();
  });

  it("never looks at the release edition's service from the test edition", () => {
    const v = variantNamed('test');
    expect(serviceFile('darwin', '/Users/me', v)?.path).toBe(
      '/Users/me/Library/LaunchAgents/dev.rift.riftd.test.plist',
    );
    expect(serviceFile('linux', '/home/me', v)?.path).toBe(
      '/home/me/.config/systemd/user/riftd-test.service',
    );
  });
});

describe('login PATH', () => {
  it('ignores what rc files print around the PATH', () => {
    const [shell, args] = loginPathCommand('/bin/zsh');
    expect(shell).toBe('/bin/zsh');
    expect(args[0]).toBe('-ilc');
    expect(
      parseLoginPath(
        'welcome!\n__RIFT_PATH__/opt/homebrew/bin:/usr/bin__RIFT_PATH__',
      ),
    ).toBe('/opt/homebrew/bin:/usr/bin');
    expect(parseLoginPath('no markers')).toBeNull();
    expect(parseLoginPath('__RIFT_PATH____RIFT_PATH__')).toBeNull();
  });

  it('falls back to the usual CLI locations', () => {
    expect(fallbackPath('/usr/bin:/bin', '/Users/me')).toBe(
      '/usr/bin:/bin:/Users/me/.local/bin:/opt/homebrew/bin:/usr/local/bin',
    );
  });
});

type Call = { args: string[]; path: string };

function deps(o: {
  override?: boolean;
  bundled?: string | null;
  registered?: string | null;
  // Successive /v1/info replies; the last one repeats.
  infos: (Info | null)[];
  install?: () => Promise<void>;
}): { d: Deps; calls: Call[] } {
  const calls: Call[] = [];
  let i = 0;
  let clock = 0;
  const d: Deps = {
    override: o.override ?? false,
    bundled: o.bundled === undefined ? bundled : o.bundled,
    appVersion: '0.2.0',
    registered: async () =>
      o.registered === undefined ? bundled : o.registered,
    info: async (): Promise<Reply<Info>> => {
      const v = o.infos[Math.min(i++, o.infos.length - 1)];
      return v
        ? { ok: true, status: 200, data: v }
        : { ok: false, status: 0, error: '连不上' };
    },
    loginPath: async () => '/login/bin',
    runRiftd: async (args, path) => {
      calls.push({ args, path });
      await o.install?.();
    },
    sleep: async (ms) => {
      clock += ms;
    },
    now: () => clock,
    timeoutMs: 2_000,
  };
  return { d, calls };
}

describe('ensureService', () => {
  it('connects without installing when everything matches', async () => {
    const { d, calls } = deps({ infos: [info('0.2.0')] });
    await expect(ensureService(d)).resolves.toEqual({
      state: 'ready',
      managed: true,
    });
    expect(calls).toEqual([]);
  });

  it('skips the service entirely with RIFTD_SOCKET', async () => {
    const { d, calls } = deps({
      override: true,
      registered: null,
      infos: [null],
    });
    await expect(ensureService(d)).resolves.toEqual({
      state: 'ready',
      managed: false,
    });
    expect(calls).toEqual([]);
  });

  it.each([
    ['not registered', { registered: null, infos: [null, info('0.2.0')] }],
    [
      'registered from another path',
      { registered: '/old/riftd', infos: [info('0.2.0')] },
    ],
    [
      'running an old version',
      { infos: [info('0.1.1'), info('0.1.1'), info('0.2.0')] },
    ],
  ])(
    'installs with the login PATH when %s, then waits for the new riftd',
    async (_n, o) => {
      const { d, calls } = deps(o);
      await expect(ensureService(d)).resolves.toEqual({
        state: 'ready',
        managed: true,
      });
      expect(calls).toEqual([
        { args: ['service', 'install'], path: '/login/bin' },
      ]);
    },
  );

  it('fails when the socket never comes up', async () => {
    const { d } = deps({ registered: null, infos: [null] });
    await expect(ensureService(d)).resolves.toEqual({
      state: 'failed',
      message: '等了 2 秒还是连不上后台服务',
      install: { reason: 'missing', version: '0.2.0', since: 0, waited: 2_000 },
    });
  });

  it('fails when the old version keeps answering', async () => {
    const { d } = deps({ infos: [info('0.1.1')] });
    await expect(ensureService(d)).resolves.toEqual({
      state: 'failed',
      message: '后台服务还是旧版本 0.1.1，应为 0.2.0',
      install: {
        reason: 'outdated',
        version: '0.2.0',
        since: 0,
        waited: 2_000,
      },
    });
  });

  it('fails with the output of a failed service install', async () => {
    const { d } = deps({
      registered: null,
      infos: [null],
      install: async () => {
        throw new Error('launchctl bootstrap: Input/output error');
      },
    });
    await expect(ensureService(d)).resolves.toEqual({
      state: 'failed',
      message: '没能注册后台服务：launchctl bootstrap: Input/output error',
      install: { reason: 'missing', version: '0.2.0', since: 0, waited: 0 },
    });
  });

  it('says why it installs before installing, and nothing when it only connects', async () => {
    const seen: unknown[] = [];
    const upgrade = deps({ infos: [info('0.1.1'), info('0.2.0')] });
    upgrade.d.onProgress = (s) =>
      seen.push({ s, installed: upgrade.calls.length });
    await ensureService(upgrade.d);
    expect(seen).toEqual([
      {
        s: {
          state: 'starting',
          install: { reason: 'outdated', version: '0.2.0', since: 0 },
        },
        installed: 0,
      },
    ]);

    seen.length = 0;
    const same = deps({ infos: [info('0.2.0')] });
    same.d.onProgress = (s) => seen.push(s);
    await ensureService(same.d);
    expect(seen).toEqual([]);
  });
});

describe('systemDeps', () => {
  const realHome = process.env.HOME;
  afterEach(() => {
    if (realHome === undefined) delete process.env.HOME;
    else process.env.HOME = realHome;
  });

  it("reads this account's service file for the binary it registered", async () => {
    const home = fs.mkdtempSync(path.join(os.tmpdir(), 'rift-service-home-'));
    process.env.HOME = home;
    try {
      const file = serviceFile(process.platform, home, release);
      const missing = systemDeps({
        bundled: path.join(home, 'nowhere', 'riftd'),
        appVersion: '1.2.3',
        info: async () => ({ ok: true, status: 200, data: info('1.2.3') }),
      });
      expect(missing.bundled).toBeNull();
      expect(missing.override).toBe(Boolean(process.env.RIFTD_SOCKET));
      if (!file) {
        expect(await missing.registered()).toBeNull();
        return;
      }
      // Nothing registered yet, a service file whose program is gone, and one that is still there.
      expect(await missing.registered()).toBeNull();
      const write = (program: string) => {
        fs.mkdirSync(path.dirname(file.path), { recursive: true });
        fs.writeFileSync(
          file.path,
          process.platform === 'darwin'
            ? `<key>ProgramArguments</key><array><string>${program}</string></array>`
            : `[Service]\nExecStart=${program} up\n`,
        );
      };
      write(path.join(home, 'gone', 'riftd'));
      expect(await missing.registered()).toBe(path.join(home, 'gone', 'riftd'));

      const bin = path.join(home, 'app', 'riftd');
      fs.mkdirSync(path.dirname(bin), { recursive: true });
      fs.writeFileSync(bin, '#!/bin/sh\n');
      write(bin);
      const present = systemDeps({
        bundled: bin,
        appVersion: '1.2.3',
        info: async () => ({ ok: true, status: 200, data: info('1.2.3') }),
      });
      // Links are resolved on both sides, so a moved or replaced app is told apart from the registered one.
      expect(present.bundled).toBe(fs.realpathSync(bin));
      expect(await present.registered()).toBe(fs.realpathSync(bin));
    } finally {
      fs.rmSync(home, { recursive: true, force: true });
    }
  });
});
