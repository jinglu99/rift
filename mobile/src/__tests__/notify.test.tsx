import { act, fireEvent, screen } from 'expo-router/testing-library';

import { local } from '@/rift/local';
import { mutedProjects } from '@/rift/marks';
import type { Notifier } from '@/rift/node';
import { fakeAppState } from '@/test-utils/app-state';
import { dev, task } from '@/test-utils/fixtures';
import { openApp } from '@/test-utils/open-app';

let app: ReturnType<typeof fakeAppState> | undefined;
beforeEach(() => void jest.useFakeTimers());
afterEach(() => {
  app?.restore();
  app = undefined;
  jest.useRealTimers();
});

function fake(allowed = { notify: true, free: true }) {
  const does: string[] = [];
  const n = {
    background: true,
    watch: jest.fn(async (background: boolean) => {
      does.push(background ? 'watch, also in the background' : 'watch');
    }),
    unwatch: jest.fn(async () => {
      does.push('unwatch');
    }),
    set: jest.fn(),
    dismiss: jest.fn(),
    mayNotify: jest.fn(async () => allowed.notify),
    askToNotify: jest.fn(async () => {}),
    mayRunFreely: jest.fn(() => allowed.free),
    askToRunFreely: jest.fn(),
    openSettings: jest.fn(),
  } satisfies Notifier;
  return { ...n, does, allowed };
}
const last = (n: ReturnType<typeof fake>) => n.set.mock.lastCall![0];
const sw = (name: string) => screen.getByRole('switch', { name });

describe('telling of tasks', () => {
  it('goes on while the app is put away only when asked to', async () => {
    const n = fake();
    app = fakeAppState();
    await openApp({ notifier: n, url: '/settings/general' });
    expect(n.does).toEqual(['watch']);
    await app!.set('background');
    expect(n.does).toEqual(['watch', 'unwatch']);
    await app!.set('active');
    await fireEvent.press(sw('后台保持连接'));
    expect(n.does.at(-1)).toBe('watch, also in the background');
    const so = n.does.length;
    await app!.set('background');
    expect(n.does).toHaveLength(so);
    await app!.set('active');
    await fireEvent.press(sw('任务通知'));
    expect(n.does.at(-1)).toBe('unwatch');
    expect(last(n).enabled).toBe(false);
  });

  it('starts again on return what the system ended meanwhile', async () => {
    local.setItem('rift.notify.background', 'true');
    const n = fake();
    app = fakeAppState();
    await openApp({ notifier: n });
    n.does.length = 0;
    await app!.set('background');
    expect(n.does).toEqual([]);
    await app!.set('active');
    expect(n.does).toEqual(['watch, also in the background']);
  });

  it('stays off on return when the user turned it off', async () => {
    local.setItem('rift.notify.background', 'true');
    local.setItem('rift.notify.enabled', 'false');
    const n = fake();
    app = fakeAppState();
    await openApp({ notifier: n });
    await app!.set('background');
    await app!.set('active');
    expect(n.watch).not.toHaveBeenCalled();
  });

  it('ends when the user logs out', async () => {
    local.setItem('rift.notify.background', 'true');
    const n = fake();
    const f = await openApp({ notifier: n });
    await f.login('');
    expect(n.does.at(-1)).toBe('unwatch');
  });

  it('leaves out the task on screen and silenced projects', async () => {
    const n = fake();
    app = fakeAppState();
    const f = await openApp({ notifier: n, url: '/task/nA/t1' });
    await act(async () =>
      f.emit('nA', { kind: 'task', task: task('t1', 'idle') }),
    );
    expect(last(n)).toEqual({
      enabled: true,
      muted: [],
      projects: { 'dir:nA:/w': 'dir:nA:/w' },
      viewing: 'nA/t1',
    });
    // Its notification has nothing more to tell.
    expect(n.dismiss).toHaveBeenCalledWith('nA/t1');
    await app!.set('background');
    expect(last(n).viewing).toBe('');
    await app!.set('active');
    await act(async () => mutedProjects.set(['dir:nA:/w'], true));
    expect(last(n).muted).toEqual(['dir:nA:/w']);
    await fireEvent.press(screen.getByLabelText('返回'));
    expect(last(n).viewing).toBe('');
  });

  it('keeps quiet of what was silenced on any device', async () => {
    const n = fake();
    const web = 'repo:github.com/me/web#';
    const said = (muted: boolean) => [{ project: web, muted, rev: 1 }];
    const nA = dev('nA', 'mbp', true);
    nA.info.shares_projects = true;
    nA.mine = true;
    const f = await openApp({
      notifier: n,
      devices: [{ ...nA, kind: 'computer' }],
      prep: (f) => {
        f.client.projects.mockResolvedValue([
          {
            path: '/w',
            name: 'web',
            default_name: false,
            init_script: '',
            repo: 'github.com/me/web',
            group: { mode: 'auto' },
          },
        ]);
        f.reply('GET', '/v1/project-marks', []);
        f.reply('GET', '/v1/project-marks?from=nA', said(true));
        f.reply('PUT', '/v1/project-marks', said(false));
      },
    });
    await act(async () => {
      f.emit('nA', { kind: 'task', task: task('t1', 'idle') });
      f.emit('nA', { kind: 'synced', task_ids: ['t1'] });
    });
    expect(last(n).muted).toEqual(['dir:nA:/w']);
    expect(last(n).projects).toEqual({ 'dir:nA:/w': web });
    const reads = f.client.projects.mock.calls.length;
    // Its user turned it on again on a computer.
    f.reply('GET', '/v1/project-marks?from=nA', said(false));
    await act(async () => f.emit('nA', { kind: 'projects' }));
    expect(last(n).muted).toEqual([]);
    // Its name may have changed as well.
    expect(f.client.projects.mock.calls.length).toBe(reads + 1);
  });

  it('asks for leave once, when there is a task to tell of', async () => {
    const n = fake({ notify: false, free: true });
    const f = await openApp({ notifier: n });
    expect(n.askToNotify).not.toHaveBeenCalled();
    await act(async () =>
      f.emit('nA', { kind: 'task', task: task('t1', 'running') }),
    );
    expect(n.askToNotify).toHaveBeenCalledTimes(1);
    await act(async () =>
      f.emit('nA', { kind: 'task', task: task('t2', 'running') }),
    );
    expect(n.askToNotify).toHaveBeenCalledTimes(1);
  });
});

describe('the settings', () => {
  it('say what the phone does not allow, until it does', async () => {
    const n = fake({ notify: false, free: false });
    local.setItem('rift.notify.background', 'true');
    app = fakeAppState();
    await openApp({ notifier: n, url: '/settings/general' });
    await fireEvent.press(
      screen.getByRole('button', { name: '系统没有允许 Rift 发通知' }),
    );
    expect(n.openSettings).toHaveBeenCalledTimes(1);
    await fireEvent.press(
      screen.getByRole('button', { name: '允许在后台不受限制地运行' }),
    );
    expect(n.askToRunFreely).toHaveBeenCalledTimes(1);
    await app!.set('background');
    n.allowed.notify = true;
    n.allowed.free = true;
    await app!.set('active');
    expect(screen.queryByText(/没有允许/)).toBeNull();
    expect(screen.queryByText('允许在后台不受限制地运行')).toBeNull();
  });

  it('offer no background where the system allows none', async () => {
    local.setItem('rift.notify.background', 'true');
    const n = { ...fake(), background: false };
    app = fakeAppState();
    await openApp({ notifier: n, url: '/settings/general' });
    expect(screen.queryByText('后台保持连接')).toBeNull();
    expect(n.does).toEqual(['watch']);
    await app.set('background');
    expect(n.does).toEqual(['watch', 'unwatch']);
  });

  it('are not there where the app cannot notify', async () => {
    await openApp({ url: '/settings/general' });
    expect(screen.queryByText('任务通知')).toBeNull();
  });
});
