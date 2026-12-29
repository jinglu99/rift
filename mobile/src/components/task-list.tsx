import { moreText } from '@shared/bosswork';
import { ago } from '@shared/devices';
import type { Row, Section } from '@shared/sessionlist';
import { type ReactNode, useMemo, useState } from 'react';
import { Pressable, SectionList, StyleSheet, Text, View } from 'react-native';

import { AwaitingDot } from '@/components/awaiting-dot';
import { BossRows, useBossesOn } from '@/components/bosses';
import { CutOffCard } from '@/components/cut-off';
import { Icon } from '@/components/icon';
import {
  ArchiveLink,
  Line,
  ListLine,
  NoTasks,
  Waiting,
} from '@/components/list-parts';
import { ProjectIcon } from '@/components/project-icon';
import { TaskRow } from '@/components/task-row';
import { useTaskList } from '@/components/use-task-list';
import { usePanes } from '@/layout/panes';
import { keep, peekKept } from '@/rift/kept';
import { useTaskStore } from '@/rift/tasks';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// How many tasks a group shows before the rest are folded away.
const LIMIT = 3;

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

// TaskList shows the tasks themselves, under the heads of their groups if they are in any: the archive, and the first page
// for those who want no groups.
export function TaskList(props: {
  // The archived tasks instead of the others.
  archived?: boolean;
  // The one device to show, if any.
  only: string | undefined;
  // Given, the line to change what is shown is above it.
  onOnly?(device: string | undefined): void;
  // Shown above the tasks, and scrolls away with them.
  top?: ReactNode;
}) {
  const archived = !!props.archived;
  const { devices, deviceName, deviceOnline, folded, toggleFolded } =
    useTaskStore();
  const [expanded, setExpanded] = useState<ReadonlySet<string>>(new Set());
  const listing = useTaskList({
    archived,
    only: props.only,
    limit: LIMIT,
    expanded,
  });
  const { list, now, only } = listing;
  const { split } = usePanes();
  const bosses = useBossesOn(only).length > 0 && !archived;
  // Where the reader was, for when the list moves beside a page or back.
  const place = archived ? '' : 'home.at';
  const [start] = useState(() => (place && peekKept<number>(place)) || 0);
  const lastSeen = useMemo(
    () => new Map(devices?.map((d) => [d.info.device_id, d.last_seen])),
    [devices],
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
  // Days are no place a task belongs in, as its project is, so what is pinned shows once here. One whose tasks are all on
  // top is left out: here its head has no menu to keep it for.
  const pinned = new Set(list.pinned.map((r) => r.task.key));
  for (const s of list.sections) {
    const rows = s.rows.filter((r) => !pinned.has(r.task.key));
    if (rows.length)
      parts.push(
        part(
          { key: s.key, name: s.name, folds: s.kind !== 'day', section: s },
          rows,
        ),
      );
  }
  const toggleRest = (key: string) =>
    setExpanded((keys) => {
      const next = new Set(keys);
      if (!next.delete(key)) next.add(key);
      return next;
    });

  // What a head says besides its name: where its tasks are, or how its device is.
  function aside(s: Section | undefined): string {
    if (!s) return '';
    if (s.kind === 'device') {
      const id = s.device ?? '';
      const at = lastSeen.get(id);
      return deviceOnline(id) ? '在线' : `离线${at ? `，${ago(at, now)}` : ''}`;
    }
    return devicesText(s, deviceName, deviceOnline);
  }

  return (
    <>
      {props.onOnly && <ListLine listing={listing} onOnly={props.onOnly} />}
      <SectionList
        keyboardShouldPersistTaps="handled"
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
            {!archived && <Waiting listing={listing} />}
            {!archived && <CutOffCard listing={listing} />}
            {!archived && <BossRows listing={listing} />}
          </>
        }
        ListEmptyComponent={
          bosses || (list.waiting.length > 0 && !split) ? undefined : (
            <NoTasks archived={archived} only={only} />
          )
        }
        ItemSeparatorComponent={Line}
        renderSectionHeader={({ section: p }) => (
          <GroupHead
            part={p}
            aside={aside(p.section)}
            onToggle={() => toggleFolded(p.key)}
          />
        )}
        renderItem={({ item: row }) => <TaskRow {...listing.rowProps(row)} />}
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
          archived ? undefined : <ArchiveLink listing={listing} />
        }
      />
    </>
  );
}

// devicesText names where the tasks of a group are: one device, and whether it is there, or how many.
export function devicesText(
  s: Section,
  deviceName: (id: string) => string,
  online: (id: string) => boolean,
): string {
  const [first] = s.devices;
  if (s.devices.length === 1)
    return `${deviceName(first)}${online(first) ? '' : ' 离线'}`;
  return s.kind === 'project' && s.devices.length > 1
    ? `${s.devices.length} 台设备`
    : '';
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
        style={[styles.name, { color: c.text }]}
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
        {props.more ? moreText(props.more, '个') : '收起'}
      </Text>
    </Pressable>
  );
}

const styles = StyleSheet.create({
  list: { flex: 1 },
  // Clear of the entry for a new task that floats over its end.
  content: { paddingHorizontal: 20, paddingBottom: 96 },
  head: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.sm,
    minHeight: 44,
    marginTop: space.lg,
  },
  name: { fontSize: 17, lineHeight: 24, fontWeight: '700', flexShrink: 1 },
  grow: { flex: 1 },
  aside: { fontSize: 13, lineHeight: 18 },
  rest: { minHeight: 44, justifyContent: 'center' },
  restText: { fontSize: 14, lineHeight: 20, fontWeight: '500' },
});
