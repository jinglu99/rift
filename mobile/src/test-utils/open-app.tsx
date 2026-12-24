import { taskKey } from '@shared/state';
import type { Device, LocalAccount } from '@shared/types';
import { act, fireEvent, screen } from 'expo-router/testing-library';
import { type ComponentProps, type ReactNode, useState } from 'react';

import { RiftContext } from '@/rift/context';
import { keep } from '@/rift/kept';
import type { Notifier, Updater } from '@/rift/node';
import { SessionContext } from '@/rift/session';
import { fakeClient, loggedIn } from '@/test-utils/fake-client';
import { dev } from '@/test-utils/fixtures';
import { openPages } from '@/test-utils/pages';

type Fake = ReturnType<typeof fakeClient>;

// Who uses the phone: undefined while the app is still starting, '' for nobody.
type User = string | undefined;

const session = (
  user: User,
  online: boolean,
  more?: Partial<LocalAccount>,
  notifier?: Notifier,
  updater?: Updater,
): ComponentProps<typeof SessionContext>['value'] => ({
  status:
    user === undefined ? 'starting' : user === '' ? 'needs-login' : 'ready',
  account: user
    ? {
        ...loggedIn,
        ...more,
        account: { ...loggedIn.account!, ...more?.account, user_id: user },
        server_online: online,
      }
    : null,
  login: async () => {},
  logout: async () => {},
  client: null,
  notifier: notifier ?? null,
  updater: updater ?? null,
  retry: () => {},
  refresh: async () => {},
});

// wait lets time pass. A tap only counts once what it lands on has been on screen for half a second.
export const wait = (ms = 500) => act(async () => jest.advanceTimersByTime(ms));

// later is an answer that comes when the test says so.
export function later<T>() {
  let done!: (v: T) => void;
  let fail!: (e: unknown) => void;
  const answer = new Promise<T>((a, b) => {
    done = a;
    fail = b;
  });
  return {
    answer,
    done: (v: T) => act(async () => done(v)),
    fail: (e: unknown) => act(async () => fail(e)),
  };
}

// openApp starts the app's own pages for somebody who is logged in; the test plays the devices.
export async function openApp(p?: {
  // Everything the account has at first; the test may answer otherwise later.
  devices?: Device[];
  // Before the app asks for anything.
  prep?: (f: Fake) => void;
  user?: User;
  serverOnline?: boolean;
  // What else is said of the account.
  account?: Partial<LocalAccount>;
  notifier?: Notifier;
  updater?: Updater;
  url?: string;
  size?: readonly [number, number];
  // The project that is open on the first page: by its key, or that of a task of its.
  group?: { key: string; task: string };
}) {
  if (p?.group) keep('home.group', p.group);
  const devices = jest
    .fn<Promise<Device[]>, []>()
    .mockResolvedValue(p?.devices ?? [dev('nA', 'mbp', true)]);
  const f = fakeClient(devices);
  p?.prep?.(f);
  let setUser: (user: User) => void = () => {};
  let setServer: (online: boolean) => void = () => {};
  const Around = ({ children }: { children: ReactNode }) => {
    const [user, change] = useState(p && 'user' in p ? p.user : 'u1');
    const [online, changeServer] = useState(p?.serverOnline ?? true);
    setUser = change;
    setServer = changeServer;
    return (
      <SessionContext.Provider
        value={session(user, online, p?.account, p?.notifier, p?.updater)}
      >
        <RiftContext.Provider value={user ? f.client : null}>
          {children}
        </RiftContext.Provider>
      </SessionContext.Provider>
    );
  };
  await openPages(Around, p);
  return {
    ...f,
    devices,
    // '' logs out.
    login: (user: string) => act(async () => setUser(user)),
    server: (online: boolean) => act(async () => setServer(online)),
    // The app asks for the devices every 5 seconds.
    setDevices: async (list: Device[]) => {
      devices.mockResolvedValue(list);
      await act(async () => jest.advanceTimersByTime(5_000));
    },
  };
}

// openInW starts it inside the project the tasks of fixtures.ts are in.
export const openInW = (p?: Parameters<typeof openApp>[0]) =>
  openApp({ group: { key: 'name:w', task: taskKey('nA', 't1') }, ...p });

// overview leads from a project back to all of them, and enter to the tasks of another.
export async function overview() {
  const back = screen.queryByLabelText('返回全部项目');
  if (back) await fireEvent.press(back);
}
export async function enter(name: string) {
  await overview();
  await fireEvent.press(
    screen
      .getAllByTestId('group')
      .find((g) => g.props.accessibilityLabel.split('，')[0] === name)!,
  );
}

const pageTitles = ['任务', '已归档'];

// listed is the task list from the top: its heads as "# name", the titles of the tasks under them, and the projects that
// lead to theirs as "> name".
export function listed(): string[] {
  return screen
    .getAllByRole(/^(header|button|link)$/)
    .flatMap(({ props: p }) => {
      if (p.accessibilityRole === 'header')
        return pageTitles.includes(p.children) ? [] : [`# ${p.children}`];
      if (p.testID === 'group') return [`> ${p.accessibilityLabel}`];
      if (p.accessibilityState?.expanded !== undefined)
        return [`# ${p.accessibilityLabel}`];
      // Only a task's title says what a long press does.
      return p.accessibilityHint ? [String(p.children)] : [];
    });
}
