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
import {
  type ReactNode,
  useCallback,
  useEffect,
  useMemo,
  useState,
} from 'react';
import { Pressable, SectionList, StyleSheet, Text, View } from 'react-native';

import { DeviceFilter } from '@/components/device-filter';
import { DeviceTag } from '@/components/device-tag';
import { ProjectIcon } from '@/components/project-icon';
import { useTaskMenu } from '@/components/task-menu';
import { TaskRow } from '@/components/task-row';
import { useSettled } from '@/components/use-settled';
import { ViewSheet } from '@/components/view-sheet';
import { archivedHref, taskHref } from '@/rift/routes';
import { useTaskStore } from '@/rift/tasks';
import { colors, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// How many tasks a group shows before the rest are folded away.
const LIMIT = 3;

const nothing: ReadonlySet<string> = new Set();

const openTask = (t: DeviceTask) => router.push(taskHref(t.device, t.id));

// One head with the rows under it. section is missing for the two that are always on top.
type Part = {
  key: string;
  name: string;
  folds: boolean;
  open: boolean;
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
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    const t = setInterval(() => setNow(new Date()), 60_000);
    return () => clearInterval(t);
  }, []);
  const [expanded, setExpanded] = useState(nothing);
  const [choosing, setChoosing] = useState(false);
  const openMenu = useTaskMenu();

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
  if (list.waiting.length)
    parts.push(
      part({ key: 'waiting', name: '等你处理', folds: false }, list.waiting),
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

  const online = order.filter(deviceOnline).length;
  const waiting = tasks.filter((t) => needsYou(t, me, deviceOnline)).length;
  const status = archived
    ? [inArchive ? `共 ${inArchive} 个` : '']
    : [`${online} 台设备在线`, waiting ? `${waiting} 个等你处理` : ''];
  const toggleRest = (key: string) =>
    setExpanded((keys) => {
      const next = new Set(keys);
      if (!next.delete(key)) next.add(key);
      return next;
    });

  // What a head says besides its name: where its tasks are, or how its device is.
  function aside(s: Section | undefined): Aside | undefined {
    if (!s) return undefined;
    if (s.kind === 'device') {
      const id = s.device ?? '';
      const at = lastSeen.get(id);
      return deviceOnline(id)
        ? { device: '在线', online: true }
        : { device: `离线${at ? ` · ${ago(at, now)}` : ''}`, online: false };
    }
    if (s.devices.length === 1)
      return {
        device: deviceName(s.devices[0]),
        online: deviceOnline(s.devices[0]),
      };
    return s.kind === 'project' && s.devices.length > 1
      ? `${s.devices.length} 台设备`
      : undefined;
  }

  return (
    <>
      <View style={styles.line}>
        <Text style={[styles.sub, { color: c.textTertiary }]}>
          {devices === null
            ? '正在读取设备…'
            : [...status, syncing.length ? '正在同步…' : '']
                .filter(Boolean)
                .join(' · ')}
        </Text>
        <Pressable
          accessibilityRole="button"
          accessibilityLabel={`分组和排序：${viewLabel(view)}`}
          hitSlop={{ top: 6, bottom: 6, left: 8 }}
          onPress={() => setChoosing(true)}
          style={styles.view}
        >
          <Text style={[styles.viewText, { color: c.textSecondary }]}>
            {viewLabel(view)} ▾
          </Text>
        </Pressable>
      </View>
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
      {error && (
        <Text
          accessibilityRole="alert"
          style={[styles.p, { color: colors.status.error }]}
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
        ListEmptyComponent={
          devices === null ? undefined : (
            <Text style={[styles.p, { color: c.textTertiary }]}>
              {archived
                ? '没有已归档的任务。'
                : only !== undefined
                  ? '这台设备上还没有任务。'
                  : online
                    ? '还没有任务。在电脑上新建一个任务后，它会出现在这里。'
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
            ask={asks.get(row.task.key)}
            problem={
              asks.has(row.task.key)
                ? history(row.task.device, row.task.id).error
                : ''
            }
            deviceName={deviceName}
            now={now}
            onDecide={answer}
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
              <Text style={[styles.archivedText, { color: c.textSecondary }]}>
                已归档 {inArchive}
              </Text>
              <Text style={[styles.archivedText, { color: c.textTertiary }]}>
                ›
              </Text>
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

type Aside = string | { device: string; online: boolean };

function GroupHead(props: {
  part: Part;
  aside: Aside | undefined;
  onToggle(): void;
}) {
  const c = usePalette();
  const { part, aside } = props;
  if (!part.name) return null;
  const name = (
    <Text
      numberOfLines={1}
      accessibilityRole={part.folds ? undefined : 'header'}
      style={[styles.name, { color: c.text }]}
    >
      {part.name}
    </Text>
  );
  if (!part.folds) return <View style={styles.head}>{name}</View>;
  let end: ReactNode = null;
  if (typeof aside === 'string')
    end = (
      <Text style={[styles.aside, { color: c.textTertiary }]}>{aside}</Text>
    );
  else if (aside) end = <DeviceTag name={aside.device} online={aside.online} />;
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={[
        part.name,
        typeof aside === 'string' ? aside : aside?.device,
      ]
        .filter(Boolean)
        .join('，')}
      accessibilityState={{ expanded: part.open }}
      onPress={props.onToggle}
      style={styles.head}
    >
      <Text style={[styles.chev, { color: c.textTertiary }]}>
        {part.open ? '▾' : '▸'}
      </Text>
      {part.section?.places?.some((p) => p.project) && (
        <ProjectIcon name={part.name.split(' · ')[0]} size={16} />
      )}
      {name}
      <View style={styles.end}>{end}</View>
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
      <Text style={[styles.restText, { color: c.textTertiary }]}>
        {props.more ? `显示其余 ${props.more} 个` : '收起'}
      </Text>
    </Pressable>
  );
}

const styles = StyleSheet.create({
  line: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.md,
    marginTop: space.xs,
  },
  sub: { flex: 1, fontSize: 13, lineHeight: 18 },
  view: { minHeight: 32, justifyContent: 'center' },
  viewText: { fontSize: 13, lineHeight: 18, fontWeight: '600' },
  p: { fontSize: 15, lineHeight: 21, marginTop: space.md },
  list: { flex: 1 },
  content: { paddingBottom: space.xxl },
  head: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.sm,
    minHeight: 32,
    marginTop: space.md,
    marginBottom: -space.xs,
  },
  chev: { fontSize: 18, lineHeight: 20, width: 14 },
  name: { fontSize: 15, lineHeight: 20, fontWeight: '600', flexShrink: 1 },
  end: { flex: 1, minWidth: 60, alignItems: 'flex-end' },
  aside: { fontSize: 12, lineHeight: 16 },
  rest: { minHeight: 40, justifyContent: 'center', paddingLeft: 38 },
  restText: { fontSize: 14, lineHeight: 20 },
  archived: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    minHeight: 48,
    marginTop: space.lg,
    borderTopWidth: StyleSheet.hairlineWidth,
  },
  archivedText: { fontSize: 15, lineHeight: 20 },
});
