import type { ReactNode } from 'react';
import { Dimensions } from 'react-native';
import { act, renderRouter } from 'expo-router/testing-library';

import MainLayout from '@/app/(main)/_layout';
import ArchivedScreen from '@/app/(main)/archived';
import DeviceScreen from '@/app/(main)/devices/[id]';
import DevicesScreen from '@/app/(main)/devices/index';
import PortsScreen from '@/app/(main)/devices/ports';
import HomeScreen from '@/app/(main)/index';
import BoardScreen from '@/app/(main)/board';
import SearchScreen from '@/app/(main)/search';
import AboutScreen from '@/app/(main)/settings/about';
import AccountScreen from '@/app/(main)/settings/account';
import AgentsScreen from '@/app/(main)/settings/agents';
import AppearanceScreen from '@/app/(main)/settings/appearance';
import BossesScreen from '@/app/(main)/settings/bosses';
import GeneralScreen from '@/app/(main)/settings/general';
import SettingsScreen from '@/app/(main)/settings/index';
import ProjectScreen from '@/app/(main)/settings/project';
import ProjectRulesScreen from '@/app/(main)/settings/project-rules';
import BossModelsScreen from '@/app/(main)/settings/boss-models';
import ProjectsScreen from '@/app/(main)/settings/projects';
import MemoryScreen from '@/app/(main)/settings/memory';
import MemoryInsideScreen from '@/app/(main)/settings/memory-in';
import ProviderScreen from '@/app/(main)/settings/provider';
import ProxyScreen from '@/app/(main)/settings/proxy';
import ProvidersScreen from '@/app/(main)/settings/providers';
import SessionsScreen from '@/app/(main)/settings/sessions';
import UsersScreen from '@/app/(main)/settings/users';
import ThingScreen from '@/app/(main)/thing/[device]/[id]';
import TaskScreen from '@/app/(main)/task/[device]/[id]';
import LoginScreen from '@/app/login';
import NewTaskScreen from '@/app/new';
import { TaskMenuProvider } from '@/components/task-menu';
import { RootStack } from '@/layout/root-stack';
import { DiffViewProvider } from '@/rift/diff-view';
import { TasksProvider } from '@/rift/tasks';

const pages = {
  '(main)/_layout': {
    default: MainLayout,
    unstable_settings: { anchor: 'index' },
  },
  '(main)/index': HomeScreen,
  '(main)/archived': ArchivedScreen,
  '(main)/board': BoardScreen,
  '(main)/thing/[device]/[id]': ThingScreen,
  '(main)/search': SearchScreen,
  '(main)/devices/index': DevicesScreen,
  '(main)/devices/[id]': DeviceScreen,
  '(main)/devices/ports': PortsScreen,
  '(main)/settings/index': SettingsScreen,
  '(main)/settings/account': AccountScreen,
  '(main)/settings/agents': AgentsScreen,
  '(main)/settings/appearance': AppearanceScreen,
  '(main)/settings/bosses': BossesScreen,
  '(main)/settings/boss-models': BossModelsScreen,
  '(main)/settings/general': GeneralScreen,
  '(main)/settings/project': ProjectScreen,
  '(main)/settings/project-rules': ProjectRulesScreen,
  '(main)/settings/projects': ProjectsScreen,
  '(main)/settings/memory': MemoryScreen,
  '(main)/settings/memory-in': MemoryInsideScreen,
  '(main)/settings/provider': ProviderScreen,
  '(main)/settings/providers': ProvidersScreen,
  '(main)/settings/proxy': ProxyScreen,
  '(main)/settings/sessions': SessionsScreen,
  '(main)/settings/users': UsersScreen,
  '(main)/settings/about': AboutScreen,
  '(main)/task/[device]/[id]': TaskScreen,
  new: NewTaskScreen,
  login: LoginScreen,
};

export const phone = [390, 844] as const;
export const foldable = [820, 880] as const;
export const tablet = [1180, 820] as const;

type Shape = readonly [number, number];

const shape = ([width, height]: Shape, fontScale = 1) => {
  const window = { width, height, scale: 1, fontScale };
  Dimensions.set({ window, screen: window });
};

// resize folds, unfolds or turns the device while the app runs, or changes how large its text is.
export const resize = (to: Shape, fontScale?: number) =>
  act(async () => shape(to, fontScale));

// openPages starts the app's own pages inside what the test puts around them.
export async function openPages(
  Around: (p: { children: ReactNode }) => ReactNode,
  { url = '/', size }: { url?: string; size?: Shape } = {},
) {
  if (size) shape(size);
  const Layout = () => (
    <Around>
      <TasksProvider>
        <DiffViewProvider>
          <TaskMenuProvider>
            <RootStack />
          </TaskMenuProvider>
        </DiffViewProvider>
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
