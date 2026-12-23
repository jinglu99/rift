import { needsYou } from '@shared/sessionlist';
import { taskKey } from '@shared/state';
import {
  Redirect,
  router,
  Stack,
  useGlobalSearchParams,
  usePathname,
} from 'expo-router';
import { useMemo, useState } from 'react';
import {
  PanResponder,
  StyleSheet,
  useWindowDimensions,
  View,
} from 'react-native';

import { DeviceList } from '@/components/device-list';
import { Home } from '@/components/home';
import { SettingsList } from '@/components/settings-list';
import { useUser } from '@/rift/session';
import { useStored } from '@/rift/stored';
import { useTaskStore } from '@/rift/tasks';
import { usePalette } from '@/theme/use-palette';

import { type Panes, PanesContext } from './panes';
import { useResume } from './resume';
import { sizeOf } from './size';

const LIST = 340;

// Whether the list is folded away, for a window that is taller than wide and one that is not.
type Folded = { tall: boolean; flat: boolean };
const asFolded = (v: unknown): Folded => {
  const f = (v ?? {}) as Partial<Folded>;
  return { tall: f.tall === true, flat: f.flat === true };
};

type At = { path: string; agent: string };

// Where the user is under a page that covers everything, such as the one for a new task.
function useAt(): At {
  const path = usePathname();
  const { agent = '' } = useGlobalSearchParams<{ agent?: string }>();
  const [at, setAt] = useState<At>({
    path: path === '/new' ? '/' : path,
    agent,
  });
  if (path === '/new' || (path === at.path && agent === at.agent)) return at;
  const now = { path, agent };
  setAt(now);
  return now;
}

const swiped = (dx: number, dy: number) => Math.abs(dx) > 2 * Math.abs(dy);

// Shell lays the pages out in as many columns as the window has room for: the list of where the user is on the left, the
// page beside it. The pages stay where they are in the tree, so folding or turning the device takes nothing away.
export function Shell() {
  const c = usePalette();
  const { width, height } = useWindowDimensions();
  const size = sizeOf(width);
  const split = size !== 'narrow';
  const user = useUser();
  const { state, me, deviceOnline } = useTaskStore();
  const at = useAt();
  useResume(
    at.agent ? `${at.path}?agent=${encodeURIComponent(at.agent)}` : at.path,
  );
  const [, area, first, second] = at.path.split('/');
  const task =
    area === 'task' ? taskKey(decodeURIComponent(first), second) : undefined;
  const side = area === 'devices' || area === 'settings' ? area : 'tasks';

  const [folded, changeFolded] = useStored('rift.layout.folded', asFolded);
  const way = height > width ? 'tall' : 'flat';
  // Two columns have no room for a third: a panel takes the place of the list until it is closed.
  const crowded = size === 'medium' && !!task && !!at.agent;
  const list =
    split && (side !== 'tasks' || !task || (!folded[way] && !crowded));
  const waiting = useMemo(
    () =>
      Object.values(state.tasks).some(
        (t) => t.key !== task && needsYou(t, me, deviceOnline),
      ),
    [state.tasks, task, me, deviceOnline],
  );
  const panes = useMemo(
    (): Panes => ({
      size,
      split,
      list,
      waiting,
      task,
      device:
        area === 'devices' && first ? decodeURIComponent(first) : undefined,
      setting: area === 'settings' ? first : undefined,
      showList: () => {
        changeFolded((f) => ({ ...f, [way]: false }));
        if (crowded) router.setParams({ agent: undefined });
      },
      hideList: () => changeFolded((f) => ({ ...f, [way]: true })),
    }),
    [size, split, list, waiting, task, area, first, way, crowded, changeFolded],
  );

  const canHide = list && !!task;
  const hide = useMemo(
    () =>
      PanResponder.create({
        onMoveShouldSetPanResponderCapture: (_, g) =>
          canHide && g.dx < -24 && swiped(g.dx, g.dy),
        onPanResponderRelease: (_, g) => {
          if (g.dx < -60) panes.hideList();
        },
      }),
    [canHide, panes],
  );
  const canShow = split && !list;
  const show = useMemo(
    () =>
      PanResponder.create({
        onMoveShouldSetPanResponderCapture: (_, g) =>
          canShow && g.x0 < 48 && g.dx > 24 && swiped(g.dx, g.dy),
        onPanResponderRelease: (_, g) => {
          if (g.dx > 60) panes.showList();
        },
      }),
    [canShow, panes],
  );

  if (user === '') return <Redirect href="/login" />;
  return (
    <PanesContext.Provider value={panes}>
      <View style={[styles.row, { backgroundColor: c.bg }]}>
        {list && (
          <View
            key="list"
            testID="list-pane"
            style={[
              styles.list,
              { backgroundColor: c.side, borderRightColor: c.separator },
            ]}
            {...hide.panHandlers}
          >
            {side === 'devices' ? (
              <DeviceList />
            ) : side === 'settings' ? (
              <SettingsList />
            ) : (
              <Home />
            )}
          </View>
        )}
        <View key="page" style={styles.page} {...show.panHandlers}>
          <Stack
            screenOptions={{
              headerShown: false,
              animation: split ? 'none' : 'default',
              contentStyle: { backgroundColor: c.bg },
            }}
          />
        </View>
      </View>
    </PanesContext.Provider>
  );
}

const styles = StyleSheet.create({
  row: { flex: 1, flexDirection: 'row' },
  list: { width: LIST, borderRightWidth: StyleSheet.hairlineWidth },
  page: { flex: 1, minWidth: 0 },
});
