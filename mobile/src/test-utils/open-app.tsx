import type { Device } from '@shared/types';
import { Stack } from 'expo-router';
import { act, renderRouter, screen } from 'expo-router/testing-library';
import { type ComponentProps, useState } from 'react';

import ArchivedScreen from '@/app/archived';
import HomeScreen from '@/app/index';
import NewTaskScreen from '@/app/new';
import TaskScreen from '@/app/task/[device]/[id]';
import { RiftContext } from '@/rift/context';
import { SessionContext } from '@/rift/session';
import { TasksProvider } from '@/rift/tasks';
import { fakeClient, loggedIn } from '@/test-utils/fake-client';
import { dev } from '@/test-utils/fixtures';

type Fake = ReturnType<typeof fakeClient>;

// Who uses the phone: undefined while the app is still starting, '' for nobody.
type User = string | undefined;

const session = (
  user: User,
  online: boolean,
): ComponentProps<typeof SessionContext>['value'] => ({
  status:
    user === undefined ? 'starting' : user === '' ? 'needs-login' : 'ready',
  account: user
    ? {
        ...loggedIn,
        account: { ...loggedIn.account!, user_id: user },
        server_online: online,
      }
    : null,
  login: async () => {},
  logout: async () => {},
  client: null,
  retry: () => {},
});

// openApp starts the app's own pages for somebody who is logged in; the test plays the devices.
export async function openApp(p?: {
  // Everything the account has at first; the test may answer otherwise later.
  devices?: Device[];
  // Before the app asks for anything.
  prep?: (f: Fake) => void;
  user?: User;
  serverOnline?: boolean;
  url?: string;
}) {
  const devices = jest
    .fn<Promise<Device[]>, []>()
    .mockResolvedValue(p?.devices ?? [dev('nA', 'mbp', true)]);
  const f = fakeClient(devices);
  p?.prep?.(f);
  let setUser: (user: User) => void = () => {};
  let setServer: (online: boolean) => void = () => {};
  const Layout = () => {
    const [user, change] = useState(p && 'user' in p ? p.user : 'u1');
    const [online, changeServer] = useState(p?.serverOnline ?? true);
    setUser = change;
    setServer = changeServer;
    return (
      <SessionContext.Provider value={session(user, online)}>
        <RiftContext.Provider value={user ? f.client : null}>
          <TasksProvider>
            <Stack screenOptions={{ headerShown: false }} />
          </TasksProvider>
        </RiftContext.Provider>
      </SessionContext.Provider>
    );
  };
  await renderRouter(
    {
      _layout: Layout,
      index: HomeScreen,
      archived: ArchivedScreen,
      new: NewTaskScreen,
      login: () => null,
      'task/[device]/[id]': TaskScreen,
    },
    { initialUrl: p?.url ?? '/' },
  );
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

// listed is the task list from the top: its heads as "# name" and the titles of the tasks under them.
export function listed(): string[] {
  return screen
    .getAllByRole(/^(header|button|link)$/)
    .flatMap(({ props: p }) => {
      if (p.accessibilityRole === 'header') return [`# ${p.children}`];
      if (p.accessibilityState?.expanded !== undefined)
        return [`# ${p.accessibilityLabel}`];
      // Only a task's title says what a long press does.
      return p.accessibilityHint ? [String(p.children)] : [];
    });
}
