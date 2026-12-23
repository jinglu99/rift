import { ago } from '@shared/devices';
import {
  needsYou,
  type Row,
  type Section,
  sessionList,
  viewLabel,
} from '@shared/sessionlist';
import { type DeviceTask, pendingRequests } from '@shared/state';
import type { Decision } from '@shared/types';
import { router } from 'expo-router';
import { type ReactNode, useCallback, useMemo, useState } from 'react';
import { Pressable, SectionList, StyleSheet, Text, View } from 'react-native';

import { AwaitingDot } from '@/components/awaiting-dot';
import { DeviceFilter, Drop } from '@/components/device-filter';
import { Icon } from '@/components/icon';
import { FirstDevice } from '@/components/first-device';
import { ProjectIcon } from '@/components/project-icon';
import { useTaskMenu } from '@/components/task-menu';
import { TaskRow } from '@/components/task-row';
import { useSettled } from '@/components/use-settled';
import { ViewSheet } from '@/components/view-sheet';
import { askText, WaitingCard } from '@/components/waiting-card';
import { open } from '@/layout/go';
import { usePanes } from '@/layout/panes';
import { keep, peekKept } from '@/rift/kept';
import { archivedHref, taskHref } from '@/rift/routes';
import { useTaskStore } from '@/rift/tasks';
import { useNow } from '@/rift/use-now';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// How many tasks a group shows before the rest are folded away.
const LIMIT = 3;

const nothing: ReadonlySet<string> = new Set();

// One head with the rows under it. section is missing for the two that are always on top.
type Part = {
  key: string;
  name: string;
  folds: boolean;
  open: boolean;
  count?: number;
  section?: Section;
  data: Row[];
};

// The tasks of every device, laid out by the same rules as the desktop sidebar (decision 0130).
export function TaskList(props: {
  // The archived tasks instead of the others.
  archived?: boolean;
  // The one device to show, if any.
  only: string | undefined;
  onOnly(device: string | undefined): void;
  // Shown above the tasks, and scrolls away with them.
  top?: ReactNode;
}) {
  const archived = !!props.archived;
  const c = usePalette();
  const {
    devices,
    devicesError: error,
    state,
    syncing,
    decide,
    me,
    order,
    deviceName,
    deviceOnline,
    same,
    view,
    setView,
    folded,
    toggleFolded,
    history,
  } = useTaskStore();
  const now = useNow();
  const [expanded, setExpanded] = useState(nothing);
  const [choosing, setChoosing] = useState(false);
  const openMenu = useTaskMenu();
  const { split, task: shown } = usePanes();
  const openTask = useCallback(
    (t: DeviceTask) => {
      if (t.key !== shown || !split)
        open(taskHref(t.device, t.id), split && shown !== undefined);
    },
    [split, shown],
  );
  // Where the reader was, for when the list moves beside a page or back.
  const place = archived ? '' : 'home.at';
  const [start] = useState(() => (place && peekKept<number>(place)) || 0);

  // A device that is gone from the account takes the filter with it.
  const only =
    props.only !== undefined && order.includes(props.only)
      ? props.only
      : undefined;
  const tasks = useMemo(() => Object.values(state.tasks), [state.tasks]);
  const list = useMemo(
    () =>
      sessionList({
        tasks,
        archived,
        view,
        device: only,
        me,
        online: deviceOnline,
        same,
        hidden: nothing,
        order,
        deviceName,
        expanded,
        limit: LIMIT,
        now,
      }),
    [
      tasks,
      archived,
      view,
      only,
      me,
      deviceOnline,
      same,
      order,
      deviceName,
      expanded,
      now,
    ],
  );
  const inArchive = useMemo(
    () =>
      tasks.filter(
        (t) => t.archived && (only === undefined || t.device === only),
      ).length,
    [tasks, only],
  );
  const lastSeen = useMemo(
    () => new Map(devices?.map((d) => [d.info.device_id, d.last_seen])),
    [devices],
  );

  // The request of each task that waits for the user, once its history is there.
  const asks = new Map(
    list.waiting.map(({ task: t }) => [
      t.key,
      pendingRequests(state.events[t.key] ?? [])[0],
    ]),
  );
  // Another request at the top moves all the others, under a tap that was meant for one of them.
  const settled = useSettled(
    [...asks].map(([key, ask]) => `${key} ${ask?.request_id}`).join(),
  );
  const answer = useCallback(
    (t: DeviceTask, requestId: string, decision: Decision) =>
      settled()
        ? decide(t.device, t.id, requestId, { decision })
        : Promise.resolve(null),
    [settled, decide],
  );

  const part = (p: Omit<Part, 'open' | 'data'>, rows: Row[]): Part => {
    const open = !p.folds || !folded.includes(p.key);
    return { ...p, open, data: open ? rows : [] };
  };
  const parts: Part[] = [];
  if (list.waiting.length && split)
    parts.push(
      part(
        {
          key: 'waiting',
          name: '等你处理',
          folds: false,
          count: list.waiting.length,
        },
        list.waiting,
      ),
    );
  if (list.pinned.length)
    parts.push(part({ key: 'pinned', name: '置顶', folds: true }, list.pinned));
  // One whose tasks are all on top is left out: here its head has no menu to keep it for.
  for (const s of list.sections)
    if (s.total)
      parts.push(
        part(
          { key: s.key, name: s.name, folds: s.kind !== 'day', section: s },
          s.rows,
        ),
      );

  const online = order.some(deviceOnline);
  const problem = (t: DeviceTask) =>
    asks.has(t.key) ? history(t.device, t.id).error : '';
  // What is out of the ordinary; that all is well needs no words.
  const status =
    devices === null
      ? '正在读取设备…'
      : !order.length
        ? ''
        : !online
          ? '没有设备在线'
          : syncing.length
            ? '正在同步…'
            : '';
  const toggleRest = (key: string) =>
    setExpanded((keys) => {
      const next = new Set(keys);
      if (!next.delete(key)) next.add(key);
      return next;
    });

  // What a head says besides its name: where its tasks are, or how its device is.
  function aside(s: Section | undefined): string {
    if (!s) return '';
    const off = (id: string) => (deviceOnline(id) ? '' : ' 离线');
    if (s.kind === 'device') {
      const id = s.device ?? '';
      const at = lastSeen.get(id);
      return deviceOnline(id) ? '在线' : `离线${at ? `，${ago(at, now)}` : ''}`;
    }
    if (s.devices.length === 1)
      return `${deviceName(s.devices[0])}${off(s.devices[0])}`;
    return s.kind === 'project' && s.devices.length > 1
      ? `${s.devices.length} 台设备`
      : '';
  }

  return (
    <>
      <View style={styles.line}>
        {order.length > 1 && (
          <DeviceFilter
            devices={order.map((id) => ({
              id,
              name: deviceName(id),
              online: deviceOnline(id),
              waiting: tasks.filter(
                (t) => t.device === id && needsYou(t, me, deviceOnline),
              ).length,
            }))}
            only={only}
            onOnly={props.onOnly}
          />
        )}
        <Drop
          text={viewLabel(view).replace(' · ', '，')}
          label={`分组和排序：${viewLabel(view)}`}
          onPress={() => setChoosing(true)}
        />
        <Text
          numberOfLines={1}
          accessibilityRole="summary"
          style={[styles.status, { color: c.textTertiary }]}
        >
          {status}
        </Text>
      </View>
      {error && (
        <Text
          accessibilityRole="alert"
          style={[styles.p, styles.pad, { color: c.textError }]}
        >
          {error}
        </Text>
      )}
      <SectionList
        sections={parts}
        keyExtractor={(row) => row.task.key}
        stickySectionHeadersEnabled={false}
        initialNumToRender={20}
        style={styles.list}
        contentContainerStyle={styles.content}
        contentOffset={{ x: 0, y: start }}
        scrollEventThrottle={100}
        onScroll={(e) => {
          if (place) keep(place, e.nativeEvent.contentOffset.y);
        }}
        ListHeaderComponent={
          <>
            {props.top}
            {!split && list.waiting.length > 0 && (
              <WaitingCard
                items={list.waiting.map((row) => ({
                  row,
                  ask: asks.get(row.task.key),
                  problem: problem(row.task),
                }))}
                deviceName={deviceName}
                now={now}
                onDecide={answer}
                onOpen={openTask}
                onLongPress={openMenu}
              />
            )}
          </>
        }
        ListEmptyComponent={
          devices === null ||
          (list.waiting.length > 0 && !split) ? undefined : !order.length &&
            !archived ? (
            <FirstDevice />
          ) : (
            <Text style={[styles.p, { color: c.textTertiary }]}>
              {archived
                ? '没有已归档的任务。'
                : only !== undefined
                  ? '这台设备上还没有任务。'
                  : online
                    ? '还没有任务。在下面写一句，让 Agent 开始做。'
                    : '没有在线的设备。电脑开机并运行 Rift 后，这里会列出它上面的任务。'}
            </Text>
          )
        }
        renderSectionHeader={({ section: p }) => (
          <GroupHead
            part={p}
            aside={aside(p.section)}
            onToggle={() => toggleFolded(p.key)}
          />
        )}
        renderItem={({ item: row }) => (
          <TaskRow
            row={row}
            me={me}
            ask={
              asks.has(row.task.key)
                ? askText(asks.get(row.task.key))
                : undefined
            }
            problem={problem(row.task)}
            selected={split && row.task.key === shown}
            deviceName={deviceName}
            now={now}
            onOpen={openTask}
            onLongPress={openMenu}
          />
        )}
        renderSectionFooter={({ section: { section: s, open } }) =>
          s && open ? (
            <Rest
              more={s.more}
              all={expanded.has(s.key) && s.total > LIMIT}
              onPress={() => toggleRest(s.key)}
            />
          ) : null
        }
        ListFooterComponent={
          !archived && inArchive > 0 ? (
            <Pressable
              accessibilityRole="link"
              accessibilityLabel={`已归档，${inArchive} 个`}
              onPress={() => router.push(archivedHref(only))}
              style={[styles.archived, { borderTopColor: c.separator }]}
            >
              <Icon name="archive" size={19} color={c.textTertiary} />
              <Text style={[styles.archivedText, { color: c.textSecondary }]}>
                已归档
              </Text>
              <Text style={[styles.aside, { color: c.textTertiary }]}>
                {inArchive}
              </Text>
              <Icon name="chevron" size={17} color={c.textTertiary} />
            </Pressable>
          ) : undefined
        }
      />
      {choosing && (
        <ViewSheet
          view={view}
          onView={setView}
          onClose={() => setChoosing(false)}
        />
      )}
    </>
  );
}

function GroupHead(props: { part: Part; aside: string; onToggle(): void }) {
  const c = usePalette();
  const { part, aside } = props;
  if (!part.name) return null;
  const words = (
    <>
      {part.key === 'waiting' && <AwaitingDot />}
      {part.section?.places?.some((p) => p.project) && (
        <ProjectIcon name={part.name.split(' · ')[0]} size={20} />
      )}
      <Text
        numberOfLines={1}
        accessibilityRole={part.folds ? undefined : 'header'}
        style={[styles.name, { color: c.textSecondary }]}
      >
        {part.name}
      </Text>
      {!part.open && <Icon name="chevron" size={15} color={c.textTertiary} />}
      <View style={styles.grow} />
      <Text numberOfLines={1} style={[styles.aside, { color: c.textTertiary }]}>
        {part.count ?? aside}
      </Text>
    </>
  );
  if (!part.folds) return <View style={styles.head}>{words}</View>;
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={[part.name, aside].filter(Boolean).join('，')}
      accessibilityState={{ expanded: part.open }}
      onPress={props.onToggle}
      style={styles.head}
    >
      {words}
    </Pressable>
  );
}

// The line that shows the rest of a long group, or folds it again.
function Rest(props: { more: number; all: boolean; onPress(): void }) {
  const c = usePalette();
  if (!props.more && !props.all) return null;
  return (
    <Pressable
      accessibilityRole="button"
      onPress={props.onPress}
      style={styles.rest}
    >
      <Text style={[styles.restText, { color: c.textSecondary }]}>
        {props.more ? `还有 ${props.more} 个` : '收起'}
      </Text>
    </Pressable>
  );
}

const styles = StyleSheet.create({
  line: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 18,
    paddingHorizontal: 20,
    minHeight: 44,
  },
  status: { flex: 1, fontSize: 13, lineHeight: 18, textAlign: 'right' },
  p: { fontSize: 15, lineHeight: 21, marginTop: space.md },
  pad: { marginTop: 0, paddingHorizontal: 20, paddingBottom: space.sm },
  list: { flex: 1 },
  // Clear of the entry for a new task that floats over its end.
  content: { paddingHorizontal: 20, paddingBottom: 96 },
  head: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.sm,
    minHeight: 44,
    marginTop: space.sm,
  },
  name: { fontSize: 14, lineHeight: 20, fontWeight: '600', flexShrink: 1 },
  grow: { flex: 1 },
  aside: { fontSize: 13, lineHeight: 18 },
  rest: { minHeight: 44, justifyContent: 'center' },
  restText: { fontSize: 14, lineHeight: 20, fontWeight: '500' },
  archived: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
    minHeight: 52,
    marginTop: space.lg,
    borderTopWidth: StyleSheet.hairlineWidth,
  },
  archivedText: { flex: 1, fontSize: 15, lineHeight: 21, fontWeight: '500' },
});
