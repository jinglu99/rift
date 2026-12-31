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
import { noPanel, panelParams } from '@/components/panels';
import { TurnPage } from '@/components/side-pages';
import { MustChangePassword } from '@/components/settings/must-change-password';
import { SettingsList } from '@/components/settings-list';
import { useNotifying } from '@/rift/notify';
import { useAccount, useUser } from '@/rift/session';
import { useStored } from '@/rift/stored';
import { useTaskStore } from '@/rift/tasks';
import { radius } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

import { type Panes, PanesContext, TightContext } from './panes';
import { useResume } from './resume';
import { sizeOf } from './size';

// Whether the list is folded away, for a window that is taller than wide and one that is not.
type Folded = { tall: boolean; flat: boolean };
const asFolded = (v: unknown): Folded => {
  const f = (v ?? {}) as Partial<Folded>;
  return { tall: f.tall === true, flat: f.flat === true };
};

// How wide the user made it, for the same two; missing until they do.
type Widths = { tall?: number; flat?: number };
const asWidths = (v: unknown): Widths => {
  const w = (v ?? {}) as Partial<Record<keyof Widths, unknown>>;
  const of = (x: unknown) => (typeof x === 'number' ? x : undefined);
  return { tall: of(w.tall), flat: of(w.flat) };
};

// panel is what is open beside the task or over it, as the page's parameters say it.
type At = { path: string; panel: string };

// Which one a page of the settings is about.
const settingParams = ['device', 'path', 'id', 'agent', 'boss'];

// Where the user is under a page that covers everything, such as the one for a new task.
function useAt(): At {
  const path = usePathname();
  const params = useGlobalSearchParams<Record<string, string>>();
  const panel = (path.startsWith('/settings/') ? settingParams : panelParams)
    .filter((k) => params[k])
    .map((k) => `${k}=${encodeURIComponent(params[k]!)}`)
    .join('&');
  const [at, setAt] = useState<At>({
    path: path === '/new' ? '/' : path,
    panel,
  });
  if (path === '/new' || (path === at.path && panel === at.panel)) return at;
  const now = { path, panel };
  setAt(now);
  return now;
}

const LEAST = 220;
// Narrower than this, text in the list gets lines of its own; larger text needs it sooner.
const TIGHT = 300;
// As wide as a finger needs to take hold of it.
const EDGE = 28;
// The page beside the list keeps at least as much room as a small phone has.
const mostWide = (window: number) =>
  Math.max(LEAST, Math.min(520, window - 340));
const fit = (to: number, most: number) =>
  Math.round(Math.min(most, Math.max(LEAST, to)));

const swiped = (dx: number, dy: number) => Math.abs(dx) > 2 * Math.abs(dy);

// Shell lays the pages out in as many columns as the window has room for: the list of where the user is on the left, the
// page beside it. The pages stay where they are in the tree, so folding or turning the device takes nothing away.
export function Shell() {
  const c = usePalette();
  const { width, height, fontScale } = useWindowDimensions();
  const size = sizeOf(width);
  const split = size !== 'narrow';
  const user = useUser();
  const account = useAccount();
  const { state, me, deviceOnline } = useTaskStore();
  const at = useAt();
  useResume(at.panel ? `${at.path}?${at.panel}` : at.path);
  const [, area, first, second] = at.path.split('/');
  const task =
    area === 'task' ? taskKey(decodeURIComponent(first), second) : undefined;
  const side = area === 'devices' || area === 'settings' ? area : 'tasks';

  // Another page may lie over it.
  useNotifying(usePathname() === at.path ? task : undefined);
  const [folded, changeFolded] = useStored('rift.layout.folded', asFolded);
  const way = height > width ? 'tall' : 'flat';
  // Two columns have no room for a third: a panel takes the place of the list until it is closed.
  const [widths, changeWidths] = useStored('rift.layout.width', asWidths);
  const most = mostWide(width);
  const wide = fit(widths[way] ?? (size === 'medium' ? 288 : 320), most);
  // While it is dragged; it is kept once the finger is off.
  const [drag, setDrag] = useState<number>();
  const crowded = size === 'medium' && !!task && !!at.panel;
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
        if (crowded) router.setParams(noPanel);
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

  const edge = useMemo(() => {
    const keep = (to: number) =>
      changeWidths((w) => ({ ...w, [way]: fit(to, most) }));
    const pan = PanResponder.create({
      onStartShouldSetPanResponder: () => true,
      onPanResponderTerminationRequest: () => false,
      onPanResponderGrant: () => setDrag(wide),
      onPanResponderMove: (_, g) => setDrag(fit(wide + g.dx, most)),
      onPanResponderRelease: (_, g) => {
        if (g.dx) keep(wide + g.dx);
        setDrag(undefined);
      },
      onPanResponderTerminate: () => setDrag(undefined),
    });
    return { keep, pan: pan.panHandlers };
  }, [wide, most, way, changeWidths]);
  const shown = drag ?? wide;
  // Folded shut under the finger, which then never lets go of it.
  if (!list && drag !== undefined) setDrag(undefined);

  if (user === '') return <Redirect href="/login" />;
  if (account?.account?.must_change_password) return <MustChangePassword />;
  return (
    <PanesContext.Provider value={panes}>
      <TurnPage task={task} />
      <View style={[styles.row, { backgroundColor: c.bg }]}>
        {list && (
          <View
            key="list"
            testID="list-pane"
            style={[
              styles.list,
              {
                width: shown,
                backgroundColor: c.side,
                borderRightColor: c.separator,
              },
            ]}
            {...hide.panHandlers}
          >
            <TightContext.Provider value={shown < TIGHT * fontScale}>
              {side === 'devices' ? (
                <DeviceList />
              ) : side === 'settings' ? (
                <SettingsList />
              ) : (
                <Home />
              )}
            </TightContext.Provider>
          </View>
        )}
        <View
          key="page"
          testID="page-pane"
          // As wide as before until the finger is off: a long conversation cannot keep up with it. Never by a width of
          // its own, which Android keeps after it is taken away.
          style={[styles.page, { marginRight: wide - shown }]}
          {...show.panHandlers}
        >
          <Stack
            screenOptions={{
              headerShown: false,
              animation: split ? 'none' : 'default',
              contentStyle: { backgroundColor: c.bg },
            }}
          />
        </View>
        {list && (
          <View
            key="edge"
            testID="list-edge"
            accessible
            accessibilityRole="adjustable"
            accessibilityLabel="侧边栏宽度"
            accessibilityValue={{ min: LEAST, max: most, now: shown }}
            accessibilityActions={[
              { name: 'increment', label: '加宽' },
              { name: 'decrement', label: '收窄' },
            ]}
            onAccessibilityAction={({ nativeEvent: { actionName } }) =>
              edge.keep(wide + (actionName === 'increment' ? 40 : -40))
            }
            style={[styles.edge, { left: shown - EDGE / 2 }]}
            {...edge.pan}
          >
            <View
              style={[
                styles.grip,
                {
                  backgroundColor:
                    drag === undefined ? c.separator : c.textTertiary,
                },
              ]}
            />
          </View>
        )}
      </View>
    </PanesContext.Provider>
  );
}

const styles = StyleSheet.create({
  row: { flex: 1, flexDirection: 'row', overflow: 'hidden' },
  list: { borderRightWidth: StyleSheet.hairlineWidth },
  edge: {
    position: 'absolute',
    top: 0,
    bottom: 0,
    width: EDGE,
    alignItems: 'center',
    justifyContent: 'center',
  },
  grip: { width: 5, height: 44, borderRadius: radius.pill },
  page: { flex: 1, minWidth: 0 },
});
