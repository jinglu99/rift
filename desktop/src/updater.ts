import fs from 'node:fs';
import path from 'node:path';
import type { UpdateBusy, UpdateStatus } from '../../shared/types';
import type { Reply } from './riftd';

// AppUpdate is where this app stands with the newest release. manual: it cannot replace itself where it is, so the user
// has to get the new one.
export type AppUpdate = UpdateStatus & { manual?: boolean };

export type UpdaterDeps = {
  // Not Electron's own, which takes the .asar in an app for a folder and then cannot delete it.
  fs: typeof fs;
  // The .app this runs from; null where there is none to replace.
  bundle: string | null;
  appId: string;
  appVersion: string;
  // Where riftd downloads to, and where the new and the old app wait.
  dir: string;
  riftd: {
    status(): Promise<Reply<UpdateStatus>>;
    check(): Promise<Reply<UpdateStatus>>;
  };
  // Runs a program and gives what it printed; rejects when it fails.
  run: (cmd: string, args: string[]) => Promise<string>;
  // Registers the riftd at the app's place as the background service, which starts it afresh.
  installService: () => Promise<void>;
  // Opens the app that is now at this one's place, and ends this one.
  relaunch: () => void;
  onChange: (s: AppUpdate) => void;
  // How long riftd may take to say how it is, in ms; without it five seconds.
  patience?: number;
};

const BAD = '新版本检查没通过，没有安装';
const FULL = '磁盘满了，没能准备新版本';
const REPLACED = 'Rift 已经换成了别的版本，退出后重新打开就是它';
const gone = (previous: string) =>
  `没能换上新版本。原来的 Rift 在 ${previous}，请把它拖回“应用程序”文件夹`;
// What was turned down is looked at again after as long as riftd takes between two looks for a newer version.
const AGAIN = 6 * 3600_000;
const NOT_READY = '还没有准备好的新版本';
const NOT_IN = '没能换上新版本，Rift 还是原来的版本';

// cannotReplace says why the app at bundle cannot be swapped for one that waits in dir, or null when it can.
export function cannotReplace(bundle: string, dir: string): string | null {
  // macOS runs an app opened where it was downloaded to from a hidden read-only place.
  if (bundle.includes('/AppTranslocation/'))
    return '先把 Rift 拖进“应用程序”文件夹再打开，之后就能自动更新';
  try {
    if (fs.statSync(bundle).uid !== process.getuid?.())
      return 'Rift 是这台电脑上的另一个用户装的，要由他来更新';
    fs.accessSync(path.dirname(bundle), fs.constants.W_OK);
    // Moving it in one step only works within a disk.
    if (fs.statSync(path.dirname(bundle)).dev !== fs.statSync(dir).dev)
      return 'Rift 和它的数据不在同一个磁盘上，要手动更新';
  } catch {
    return '没有权限修改 Rift 所在的文件夹，要手动更新';
  }
  return null;
}

// Updater replaces this Mac app with the version riftd has downloaded and verified (decision 0172).
export class Updater {
  private told: AppUpdate;
  // The version that waits in next/, checked and complete.
  private prepared = '';
  // The version that was looked at and turned down.
  private refused: { status: AppUpdate; at: number } | null = null;
  private installing: Promise<{ busy?: UpdateBusy; error?: string }> | null =
    null;
  private polling: Promise<void> | null = null;
  private last: Promise<unknown> = Promise.resolve();

  constructor(private d: UpdaterDeps) {
    this.told = { state: d.bundle ? 'checking' : 'off' };
  }

  status(): AppUpdate {
    return this.told;
  }

  private tell(s: AppUpdate) {
    if (JSON.stringify(s) === JSON.stringify(this.told)) return;
    this.told = s;
    this.d.onChange(s);
  }

  private refuse(status: AppUpdate) {
    this.refused = { status, at: Date.now() };
    this.tell(status);
  }

  private at(...p: string[]) {
    return path.join(this.d.dir, ...p);
  }

  // alone runs one thing at a time: getting a version ready clears the place that putting one in takes it from.
  private alone<T>(f: () => Promise<T>): Promise<T> {
    const mine = this.last.then(f);
    this.last = mine.catch(() => {});
    return mine;
  }

  private async ask(): Promise<Reply<UpdateStatus>> {
    let timer: ReturnType<typeof setTimeout> | undefined;
    const late = new Promise<Reply<UpdateStatus>>((r) => {
      timer = setTimeout(
        () => r({ ok: false, status: 0, error: '后台服务没有响应' }),
        this.d.patience ?? 5_000,
      );
    });
    try {
      return await Promise.race([this.d.riftd.status(), late]);
    } finally {
      clearTimeout(timer);
    }
  }

  // poll reads how riftd is doing, and gets a version it has downloaded ready to be put in place.
  poll(): Promise<void> {
    this.polling ??= this.alone(() => this.look()).finally(
      () => (this.polling = null),
    );
    return this.polling;
  }

  private async look() {
    if (!this.d.bundle) return;
    const r = await this.ask();
    // Away for a moment, as when it restarts; what was known still holds.
    if (!r.ok) return;
    const { state, latest = '', size, error, file } = r.data;
    if (state !== 'ready' || !file)
      return this.tell({
        state,
        ...(latest && { latest }),
        ...(size && { size }),
        ...(error && { error }),
      });
    if (this.prepared === latest) return this.tell({ state: 'ready', latest });
    if (
      this.refused?.status.latest === latest &&
      Date.now() - this.refused.at < AGAIN
    )
      return this.tell(this.refused.status);
    const why = cannotReplace(this.d.bundle, this.d.dir);
    if (why)
      return this.refuse({
        state: 'failed',
        latest,
        error: why,
        manual: true,
      });
    // To the user this is still part of getting it.
    this.tell({ state: 'downloading', latest });
    try {
      await this.prepare(file, latest);
      this.prepared = latest;
      this.tell({ state: 'ready', latest });
    } catch (e) {
      console.error('update', e);
      this.d.fs.rmSync(this.at('next'), { recursive: true, force: true });
      const full = /ENOSPC|No space left/.test(String(e));
      this.refuse({ state: 'failed', latest, error: full ? FULL : BAD });
    }
  }

  private async info(app: string, key: string): Promise<string> {
    const plist = path.join(app, 'Contents', 'Info.plist');
    const out = await this.d.run('/usr/bin/plutil', [
      '-extract',
      key,
      'raw',
      plist,
    ]);
    return out.trim();
  }

  private async prepare(zip: string, version: string) {
    const { run } = this.d;
    const next = this.at('next');
    this.prepared = '';
    this.d.fs.rmSync(next, { recursive: true, force: true });
    this.d.fs.mkdirSync(next, { recursive: true, mode: 0o700 });
    await run('/usr/bin/ditto', ['-x', '-k', zip, next]);
    const app = this.unpacked();
    if (!app) throw new Error('no app in the package');
    await run('/usr/bin/codesign', ['--verify', '--deep', '--strict', app]);
    const id = await this.info(app, 'CFBundleIdentifier');
    const v = await this.info(app, 'CFBundleShortVersionString');
    if (id !== this.d.appId || v !== version)
      throw new Error(`the package has ${id} ${v}`);
    // Only riftd is tried out: the app itself would take over the background service at once (decision 0029).
    const riftd = path.join(app, 'Contents', 'Resources', 'riftd');
    const says = (await run(riftd, ['version'])).trim();
    if (says !== version) throw new Error(`its riftd says ${says}`);
  }

  private unpacked(): string | null {
    try {
      const app = this.d.fs
        .readdirSync(this.at('next'))
        .find((f) => f.endsWith('.app'));
      return app ? this.at('next', app) : null;
    } catch {
      return null;
    }
  }

  // check has riftd look now, and gives a version that was turned down another chance.
  async check(): Promise<AppUpdate> {
    if (!this.d.bundle) return this.told;
    this.refused = null;
    const r = await this.d.riftd.check();
    // Downloaded already, it still has to be got ready here.
    if (r.ok && r.data.state === 'ready') await this.poll();
    else if (r.ok) this.tell({ state: r.data.state });
    else this.tell({ state: 'failed', error: r.error });
    return this.told;
  }

  // install puts the new version in place and opens it. Without force it first says what that would cut off, if anything.
  install(force: boolean): Promise<{ busy?: UpdateBusy; error?: string }> {
    this.installing ??= this.alone(() => this.replace(force)).finally(
      () => (this.installing = null),
    );
    return this.installing;
  }

  private async replace(force: boolean) {
    if (!this.prepared) return { error: NOT_READY };
    if (!force) {
      const r = await this.ask();
      if (r.ok && r.data.busy) return { busy: r.data.busy };
    }
    const latest = this.prepared;
    this.tell({ state: 'installing', latest });
    const previous = this.at('previous.app');
    const lost =
      !this.d.fs.existsSync(this.d.bundle!) && this.d.fs.existsSync(previous);
    const error = lost
      ? gone(previous)
      : (await this.stillMine())
        ? this.swap()
        : REPLACED;
    if (error) {
      this.refuse({ state: 'failed', latest, error });
      return { error };
    }
    await this.service();
    this.d.relaunch();
    return {};
  }

  readyToQuit(): boolean {
    return !!this.prepared && !this.installing;
  }

  // installOnQuit does it on the way out, but never at the cost of something that runs.
  installOnQuit(): Promise<void> {
    return this.alone(async () => {
      if (!this.prepared) return;
      const r = await this.ask();
      if (!r.ok || r.data.busy || !(await this.stillMine())) return;
      if (!this.swap()) await this.service();
    });
  }

  // stillMine is whether the app in place is the one that runs, and not a version somebody has put there since.
  private async stillMine(): Promise<boolean> {
    try {
      const v = await this.info(this.d.bundle!, 'CFBundleShortVersionString');
      return v === this.d.appVersion;
    } catch (e) {
      console.error('update', e);
      return false;
    }
  }

  // swap returns why it did not work, or '' when the new version is in place.
  private swap(): string {
    const { fs } = this.d;
    const app = this.unpacked();
    const bundle = this.d.bundle!;
    const previous = this.at('previous.app');
    this.prepared = '';
    if (!app) return NOT_IN;
    try {
      // Only once there is another one in place, which stillMine has just seen.
      fs.rmSync(previous, { recursive: true, force: true });
      fs.renameSync(bundle, previous);
    } catch (e) {
      console.error('update', e);
      return NOT_IN;
    }
    try {
      fs.renameSync(app, bundle);
      return '';
    } catch (e) {
      console.error('update', e);
    }
    try {
      fs.renameSync(previous, bundle);
      return NOT_IN;
    } catch (e) {
      console.error('update', e);
      return gone(previous);
    }
  }

  private async service() {
    for (let i = 0; i < 2; i++)
      try {
        return await this.d.installService();
      } catch (e) {
        // The app sees to its service on every start as well (decision 0029), but that may be a while after quitting.
        console.error('update', e);
      }
  }

  // cleanup removes what an update left, once the version it put in place is up.
  cleanup(): Promise<void> {
    return this.alone(async () => {
      if (!this.d.bundle) return;
      this.prepared = '';
      for (const f of ['previous.app', 'next'])
        await this.d.fs.promises
          .rm(this.at(f), { recursive: true, force: true })
          .catch((e) => console.error('update', e));
    });
  }
}
