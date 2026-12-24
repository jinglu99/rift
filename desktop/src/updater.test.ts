import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { UpdateStatus } from '../../shared/types';
import { cannotReplace, Updater, type UpdaterDeps } from './updater';

let root: string;
let bundle: string;
let dir: string;
beforeEach(() => {
  root = fs.mkdtempSync(path.join(os.tmpdir(), 'updater-'));
  bundle = path.join(root, 'Applications', 'Rift.app');
  dir = path.join(root, '.rift', 'update');
  app(bundle, '0.1.4');
  fs.mkdirSync(dir, { recursive: true });
  fs.writeFileSync(path.join(dir, 'new.zip'), 'zip');
});
afterEach(() => {
  fs.chmodSync(path.dirname(bundle), 0o700);
  fs.rmSync(root, { recursive: true, force: true });
});

// app makes something that has the parts of an app the updater looks at; what they say is in the files.
function app(at: string, version: string, id = 'wang.jinglu.rift') {
  fs.mkdirSync(path.join(at, 'Contents', 'Resources'), { recursive: true });
  fs.writeFileSync(path.join(at, 'Contents', 'version'), version);
  fs.writeFileSync(path.join(at, 'Contents', 'id'), id);
  fs.writeFileSync(path.join(at, 'Contents', 'Resources', 'riftd'), version);
}
const versionAt = (at: string) =>
  fs.readFileSync(path.join(at, 'Contents', 'version'), 'utf8');

// What changed something, leaving out what only looked.
const done = (calls: string[]) => calls.filter((c) => c !== 'plutil');

type Over = Partial<UpdaterDeps> & {
  status?: UpdateStatus;
  // What the zip unpacks to.
  zip?: (to: string) => void;
  codesign?: () => void;
  riftdVersion?: string;
};
function setup(o: Over = {}) {
  const now: { st: UpdateStatus | null } = {
    st: o.status ?? {
      state: 'ready',
      latest: '0.1.5',
      file: path.join(dir, 'new.zip'),
    },
  };
  const calls: string[] = [];
  const d: UpdaterDeps = {
    fs,
    bundle,
    appId: 'wang.jinglu.rift',
    appVersion: '0.1.4',
    dir,
    riftd: {
      status: async () =>
        now.st
          ? { ok: true, status: 200, data: now.st }
          : { ok: false, status: 0, error: '连不上' },
      check: async () => {
        calls.push('check');
        return { ok: true, status: 202, data: { state: 'checking' } };
      },
    },
    run: async (cmd, args) => {
      const name = path.basename(cmd);
      calls.push(name);
      if (name === 'ditto') {
        const to = args.at(-1)!;
        (o.zip ?? ((t) => app(path.join(t, 'Rift.app'), '0.1.5')))(to);
        return '';
      }
      if (name === 'codesign') {
        o.codesign?.();
        return '';
      }
      if (name === 'plutil') {
        const contents = path.dirname(args.at(-1)!);
        return fs.readFileSync(
          path.join(
            contents,
            args.includes('CFBundleIdentifier') ? 'id' : 'version',
          ),
          'utf8',
        );
      }
      if (name === 'riftd') return `${o.riftdVersion ?? '0.1.5'}\n`;
      throw new Error(`unexpected ${cmd}`);
    },
    installService: async () => void calls.push('service'),
    relaunch: () => void calls.push('relaunch'),
    onChange: vi.fn(),
    ...o,
  };
  return { u: new Updater(d), d, now, calls };
}

describe('getting a new version ready', () => {
  it('says so only once everything about it has been checked', async () => {
    const { u, d, calls } = setup();
    expect(u.status().state).toBe('checking');
    await u.poll();
    expect(u.status()).toEqual({ state: 'ready', latest: '0.1.5' });
    // Until then it is still on its way.
    expect(vi.mocked(d.onChange).mock.calls).toEqual([
      [{ state: 'downloading', latest: '0.1.5' }],
      [{ state: 'ready', latest: '0.1.5' }],
    ]);
    expect(versionAt(bundle)).toBe('0.1.4');
    // Nothing is done twice.
    const before = calls.length;
    await u.poll();
    expect(calls.length).toBe(before);
  });

  it.each([
    ['another app', { zip: (t: string) => app(`${t}/Rift.app`, '0.1.5', 'x') }],
    ['another version', { zip: (t: string) => app(`${t}/Rift.app`, '0.1.6') }],
    ['no app', { zip: (t: string) => fs.mkdirSync(`${t}/stuff`) }],
    [
      'a broken seal',
      {
        codesign: () => {
          throw new Error(`${root}: a sealed resource is missing`);
        },
      },
    ],
    ['a riftd that says otherwise', { riftdVersion: '0.1.4' }],
  ])('refuses %s, once', async (_, over) => {
    const { u, calls } = setup(over);
    await u.poll();
    expect(u.status()).toEqual({
      state: 'failed',
      latest: '0.1.5',
      error: '新版本检查没通过，没有安装',
    });
    const tried = calls.length;
    await u.poll();
    expect(calls.length).toBe(tried);
    expect(await u.install(true)).toEqual({ error: '还没有准备好的新版本' });
    expect(versionAt(bundle)).toBe('0.1.4');
    // Asked again, it is tried again.
    await u.check();
    await u.poll();
    expect(calls.filter((c) => c === 'ditto')).toHaveLength(2);
  });

  it('gets a version that came after it ready instead', async () => {
    let version = '0.1.5';
    const { u, now, d } = setup({
      zip: (t) => app(path.join(t, 'Rift.app'), version),
    });
    const run = d.run;
    d.run = async (cmd, args) =>
      path.basename(cmd) === 'riftd' ? version : run(cmd, args);
    await u.poll();
    version = '0.1.6';
    now.st = { ...now.st!, latest: version };
    await u.poll();
    expect(u.status()).toEqual({ state: 'ready', latest: '0.1.6' });
    await u.install(true);
    expect(versionAt(bundle)).toBe('0.1.6');
  });

  it.each(['checking', 'current', 'downloading', 'failed'] as const)(
    'passes on that riftd is %s',
    async (state) => {
      const { u } = setup({ status: { state, error: 'x' } });
      await u.poll();
      expect(u.status()).toEqual({ state, error: 'x' });
      expect(u.readyToQuit()).toBe(false);
    },
  );

  it('gets a package that was there all along ready when asked to check', async () => {
    const { u, d } = setup();
    d.riftd.check = d.riftd.status;
    expect(await u.check()).toEqual({ state: 'ready', latest: '0.1.5' });
  });

  it('is off where there is no app to replace', async () => {
    const { u, calls } = setup({ bundle: null });
    await u.poll();
    expect(await u.check()).toEqual({ state: 'off' });
    expect(calls).toEqual([]);
  });

  it('keeps what it knew while riftd is away', async () => {
    const { u, now } = setup();
    await u.poll();
    now.st = null;
    await u.poll();
    expect(u.status().state).toBe('ready');
  });
});

describe('an app that cannot be replaced', () => {
  it('is one still where it was downloaded to, or out of reach', () => {
    expect(cannotReplace(bundle, dir)).toBeNull();
    expect(
      cannotReplace(
        '/private/var/folders/x/T/AppTranslocation/1/d/Rift.app',
        dir,
      ),
    ).toMatch(/拖进“应用程序”/);
    if (process.getuid?.() === 0) return;
    fs.chmodSync(path.dirname(bundle), 0o500);
    expect(cannotReplace(bundle, dir)).toMatch(/没有权限/);
  });

  it('sends the user to the download page instead', async () => {
    const { u, calls } = setup({
      bundle: '/private/var/folders/x/T/AppTranslocation/1/d/Rift.app',
    });
    await u.poll();
    expect(u.status()).toMatchObject({
      state: 'failed',
      latest: '0.1.5',
      manual: true,
    });
    expect(calls).toEqual([]);
  });
});

describe('putting it in place', () => {
  it('replaces the app, then the background service, then starts again', async () => {
    const { u, calls } = setup();
    await u.poll();
    calls.length = 0;
    expect(await u.install(false)).toEqual({});
    expect(versionAt(bundle)).toBe('0.1.5');
    expect(versionAt(path.join(dir, 'previous.app'))).toBe('0.1.4');
    expect(done(calls)).toEqual(['service', 'relaunch']);
  });

  it('asks first when riftd has something to do now', async () => {
    const { u, now, calls } = setup();
    await u.poll();
    calls.length = 0;
    now.st = { ...now.st!, busy: { tasks: 2 } };
    expect(await u.install(false)).toEqual({ busy: { tasks: 2 } });
    expect(versionAt(bundle)).toBe('0.1.4');
    expect(u.status().state).toBe('ready');
    expect(await u.install(true)).toEqual({});
    expect(versionAt(bundle)).toBe('0.1.5');
  });

  it('puts the old app back when the new one does not go in', async () => {
    const { u, calls } = setup();
    await u.poll();
    calls.length = 0;
    fs.rmSync(path.join(dir, 'next'), { recursive: true });
    expect(await u.install(true)).toEqual({
      error: '没能换上新版本，Rift 还是原来的版本',
    });
    expect(versionAt(bundle)).toBe('0.1.4');
    expect(done(calls)).toEqual([]);
    expect(u.status().state).toBe('failed');
  });

  it('starts the new app though the service would not go along', async () => {
    const { u, calls } = setup({
      installService: async () => {
        throw new Error('launchctl');
      },
    });
    await u.poll();
    expect(await u.install(true)).toEqual({});
    // The app looks after its service whenever it starts (decision 0029).
    expect(calls.at(-1)).toBe('relaunch');
  });

  it('happens once', async () => {
    const { u, calls } = setup();
    await u.poll();
    await Promise.all([u.install(true), u.install(true)]);
    expect(calls.filter((c) => c === 'relaunch')).toHaveLength(1);
    expect(versionAt(bundle)).toBe('0.1.5');
  });
});

// Another version can turn up at any moment, and is unpacked where the one before waited.
describe('while a newer version is being unpacked', () => {
  // half unpacks 0.1.6 in two parts, stopping in between until told to go on.
  function half() {
    let goOn = () => {};
    const reached = { yes: false };
    const s = setup();
    const run = s.d.run;
    let version = '0.1.5';
    s.d.run = async (cmd, args) => {
      const name = path.basename(cmd);
      if (name === 'ditto' && version === '0.1.6') {
        const at = path.join(args.at(-1)!, 'Rift.app');
        fs.mkdirSync(path.join(at, 'Contents'), { recursive: true });
        reached.yes = true;
        await new Promise<void>((r) => (goOn = r));
        app(at, '0.1.6');
        return '';
      }
      return name === 'riftd' ? version : run(cmd, args);
    };
    const newer = () => {
      version = '0.1.6';
      s.now.st = { ...s.now.st!, latest: version };
    };
    return { ...s, newer, reached, goOn: () => goOn() };
  }

  it.each(['install', 'installOnQuit'] as const)(
    '%s waits for all of it',
    async (how) => {
      const { u, newer, reached, goOn } = half();
      await u.poll();
      newer();
      const polling = u.poll();
      await vi.waitFor(() => expect(reached.yes).toBe(true));
      const installing =
        how === 'install' ? u.install(true) : u.installOnQuit();
      await new Promise((r) => setTimeout(r, 20));
      expect(versionAt(bundle)).toBe('0.1.4');
      goOn();
      await Promise.all([polling, installing]);
      expect(versionAt(bundle)).toBe('0.1.6');
    },
  );

  it.each(['install', 'installOnQuit'] as const)(
    '%s keeps what it is about to put in place',
    async (how) => {
      const { u, d, now, newer, goOn } = half();
      await u.poll();
      // riftd answers late, and the next look at it comes in between.
      let answer = () => {};
      const status = d.riftd.status;
      d.riftd.status = async () => {
        d.riftd.status = status;
        await new Promise<void>((r) => (answer = r));
        return { ok: true, status: 200, data: { ...now.st!, latest: '0.1.5' } };
      };
      const installing =
        how === 'install' ? u.install(false) : u.installOnQuit();
      newer();
      void u.poll();
      await new Promise((r) => setTimeout(r, 20));
      answer();
      await installing;
      expect(versionAt(bundle)).toBe('0.1.5');
      goOn();
    },
  );
});

describe('an app that is not what it was', () => {
  it('is left alone once somebody has put another version there', async () => {
    const { u, calls } = setup();
    await u.poll();
    app(bundle, '0.1.7');
    calls.length = 0;
    await u.installOnQuit();
    expect(versionAt(bundle)).toBe('0.1.7');
    await u.poll();
    expect(await u.install(true)).toEqual({
      error: 'Rift 已经换成了别的版本，退出后重新打开就是它',
    });
    expect(versionAt(bundle)).toBe('0.1.7');
    expect(calls).not.toContain('service');
  });

  it('says where the old one is when it cannot be put back', async () => {
    const { u, d } = setup();
    await u.poll();
    const real = d.fs.renameSync;
    let n = 0;
    d.fs = {
      ...fs,
      renameSync: ((a: string, b: string) => {
        if (++n > 1) throw new Error('EIO');
        real(a, b);
      }) as typeof fs.renameSync,
    };
    const r = await u.install(true);
    expect(r.error).toContain(path.join(dir, 'previous.app'));
    expect(u.status()).toMatchObject({ state: 'failed', error: r.error });
    // Trying again must not take away the only one left.
    d.fs = fs;
    await u.check();
    await u.poll();
    await u.install(true);
    expect(versionAt(path.join(dir, 'previous.app'))).toBe('0.1.4');
  });
});

describe('getting ready again', () => {
  it('says when the disk is full, and tries again some hours later', async () => {
    vi.useFakeTimers({ toFake: ['Date'] });
    try {
      let full = true;
      const { u, calls } = setup({
        zip: (t) => {
          if (full) throw new Error('ditto: No space left on device');
          app(path.join(t, 'Rift.app'), '0.1.5');
        },
      });
      await u.poll();
      expect(u.status().error).toBe('磁盘满了，没能准备新版本');
      await u.poll();
      expect(calls.filter((c) => c === 'ditto')).toHaveLength(1);
      full = false;
      vi.setSystemTime(Date.now() + 6 * 3600_000 + 1);
      await u.poll();
      expect(u.status().state).toBe('ready');
    } finally {
      vi.useRealTimers();
    }
  });

  it('does not wait for ever for a riftd that hangs', async () => {
    const { u, d } = setup();
    await u.poll();
    d.riftd.status = () => new Promise(() => {});
    d.patience = 10;
    await u.installOnQuit();
    expect(versionAt(bundle)).toBe('0.1.4');
    expect(await u.install(false)).toEqual({});
    expect(versionAt(bundle)).toBe('0.1.5');
  });

  it('tries the background service twice before it leaves it to the next start', async () => {
    let n = 0;
    const { u } = setup({
      installService: async () => {
        if (++n === 1) throw new Error('launchctl');
      },
    });
    await u.poll();
    await u.installOnQuit();
    expect(n).toBe(2);
  });
});

describe('when the user quits', () => {
  it('replaces the app without starting it again', async () => {
    const { u, calls } = setup();
    await u.poll();
    expect(u.readyToQuit()).toBe(true);
    calls.length = 0;
    await u.installOnQuit();
    expect(versionAt(bundle)).toBe('0.1.5');
    expect(done(calls)).toEqual(['service']);
  });

  it.each([
    ['something is running', { state: 'ready', busy: { tasks: 1 } }],
    ['nobody can tell', null],
  ])('leaves it for later while %s', async (_, st) => {
    const { u, now } = setup();
    await u.poll();
    now.st = st && { ...now.st!, ...st, state: 'ready' };
    await u.installOnQuit();
    expect(versionAt(bundle)).toBe('0.1.4');
  });
});

describe('afterwards', () => {
  it('removes the old app and what was unpacked, nothing else', async () => {
    app(path.join(dir, 'previous.app'), '0.1.3');
    app(path.join(dir, 'next', 'Rift.app'), '0.1.4');
    await setup().u.cleanup();
    expect(fs.readdirSync(dir)).toEqual(['new.zip']);
    expect(versionAt(bundle)).toBe('0.1.4');
  });
});
