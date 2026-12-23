import type { ReactNode } from 'react';
import { Dimensions } from 'react-native';
import { act, renderRouter } from 'expo-router/testing-library';

import MainLayout from '@/app/(main)/_layout';
import ArchivedScreen from '@/app/(main)/archived';
import DeviceScreen from '@/app/(main)/devices/[id]';
import DevicesScreen from '@/app/(main)/devices/index';
import HomeScreen from '@/app/(main)/index';
import SearchScreen from '@/app/(main)/search';
import AboutScreen from '@/app/(main)/settings/about';
import AccountScreen from '@/app/(main)/settings/account';
import AccountDevicesScreen from '@/app/(main)/settings/devices';
import SettingsScreen from '@/app/(main)/settings/index';
import TaskScreen from '@/app/(main)/task/[device]/[id]';
import LoginScreen from '@/app/login';
import NewTaskScreen from '@/app/new';
import { TaskMenuProvider } from '@/components/task-menu';
import { RootStack } from '@/layout/root-stack';
import { TasksProvider } from '@/rift/tasks';

const pages = {
  '(main)/_layout': {
    default: MainLayout,
    unstable_settings: { anchor: 'index' },
  },
  '(main)/index': HomeScreen,
  '(main)/archived': ArchivedScreen,
  '(main)/search': SearchScreen,
  '(main)/devices/index': DevicesScreen,
  '(main)/devices/[id]': DeviceScreen,
  '(main)/settings/index': SettingsScreen,
  '(main)/settings/account': AccountScreen,
  '(main)/settings/devices': AccountDevicesScreen,
  '(main)/settings/about': AboutScreen,
  '(main)/task/[device]/[id]': TaskScreen,
  new: NewTaskScreen,
  login: LoginScreen,
};

export const phone = [390, 844] as const;
export const foldable = [820, 880] as const;
export const tablet = [1180, 820] as const;

type Shape = readonly [number, number];

const shape = ([width, height]: Shape) => {
  const window = { width, height, scale: 1, fontScale: 1 };
  Dimensions.set({ window, screen: window });
};

// resize folds, unfolds or turns the device while the app runs.
export const resize = (to: Shape) => act(async () => shape(to));

// openPages starts the app's own pages inside what the test puts around them.
export async function openPages(
  Around: (p: { children: ReactNode }) => ReactNode,
  { url = '/', size }: { url?: string; size?: Shape } = {},
) {
  if (size) shape(size);
  const Layout = () => (
    <Around>
      <TasksProvider>
        <TaskMenuProvider>
          <RootStack />
        </TaskMenuProvider>
      </TasksProvider>
    </Around>
  );
  return renderRouter(
    {
      _layout: {
        default: Layout,
        unstable_settings: { anchor: '(main)' },
      },
      ...pages,
    },
    { initialUrl: url },
  );
}
