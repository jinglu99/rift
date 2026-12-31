import { tasksAway } from '@shared/outofsight';
import { viewLabel } from '@shared/sessionlist';
import { router } from 'expo-router';
import { type ReactNode, useState } from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';

import { AwaitingDot } from '@/components/awaiting-dot';
import { DeviceFilter } from '@/components/device-filter';
import { FirstDevice } from '@/components/first-device';
import { Icon } from '@/components/icon';
import { IconButton } from '@/components/icon-button';
import { TaskRow } from '@/components/task-row';
import type { TaskListing } from '@/components/use-task-list';
import { ViewSheet } from '@/components/view-sheet';
import { WaitingCard } from '@/components/waiting-card';
import { usePanes } from '@/layout/panes';
import { archivedHref } from '@/rift/routes';
import { useTaskStore } from '@/rift/tasks';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// ListLine says what the list below shows and lets the user change it; what is out of the ordinary is at its end, as
// that all is well needs no words.
export function ListLine(props: {
  listing: TaskListing;
  onOnly(device: string | undefined): void;
  // What is below is in no groups and has an order of its own.
  fixed?: boolean;
  // Stands at the very end of the line.
  end?: ReactNode;
}) {
  const c = usePalette();
  const { only, waitingOn } = props.listing;
  const store = useTaskStore();
  const { devices, syncing, order, deviceName, deviceOnline } = store;
  const { view, setView, devicesError } = store;
  const { split } = usePanes();
  const [choosing, setChoosing] = useState(false);
  const status =
    devices === null
      ? '正在读取设备…'
      : !order.length
        ? ''
        : !order.some(deviceOnline)
          ? '没有设备在线'
          : syncing.length
            ? '正在同步…'
            : '';
  return (
    <>
      <View style={[styles.line, split && styles.wrap]}>
        {order.length > 1 && (
          <DeviceFilter
            devices={order.map((id) => ({
              id,
              name: deviceName(id),
              online: deviceOnline(id),
              waiting: waitingOn(id),
            }))}
            only={only}
            wraps={split}
            onOnly={props.onOnly}
          />
        )}
        {/* An empty one would still take a line where they wrap. */}
        {(!split || status !== '') && (
          <Text
            numberOfLines={1}
            accessibilityRole="summary"
            style={[
              styles.status,
              split && styles.own,
              { color: c.textTertiary },
            ]}
          >
            {status}
          </Text>
        )}
        <View style={styles.end}>
          {!props.fixed && (
            <IconButton
              icon="sort"
              label={`分组和排序：${viewLabel(view)}`}
              onPress={() => setChoosing(true)}
            />
          )}
          {props.end}
        </View>
      </View>
      {devicesError && (
        <Text
          accessibilityRole="alert"
          style={[styles.p, styles.error, { color: c.textError }]}
        >
          {devicesError}
        </Text>
      )}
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

// Waiting is the card of what needs the user, where the list is a page of its own.
export function Waiting({ listing }: { listing: TaskListing }) {
  const { list, asks, problem, now, answer, openTask, openMenu } = listing;
  const { deviceName } = useTaskStore();
  if (usePanes().split || !list.waiting.length) return null;
  return (
    <WaitingCard
      items={list.waiting.map((row) => ({
        row,
        ask: asks.get(row.task.key),
        problem: problem(row.task),
      }))}
      deviceName={deviceName}
      now={now}
      onDecide={answer}
      onOpen={(t) => openTask(t, 'asked')}
      onLongPress={openMenu}
    />
  );
}

// Heading is above a part of the first screen.
export function Heading(p: {
  mark?: ReactNode;
  right?: ReactNode;
  children: string;
}) {
  const c = usePalette();
  return (
    <View style={styles.heading}>
      {p.mark}
      <Text
        accessibilityRole="header"
        numberOfLines={1}
        style={[styles.headingText, { color: c.textSecondary }]}
      >
        {p.children}
      </Text>
      {p.right}
    </View>
  );
}

// WaitingRows are the same as rows, for beside a page, where there is no room for the card.
export function WaitingRows({ listing }: { listing: TaskListing }) {
  const { waiting } = listing.list;
  if (!usePanes().split || !waiting.length) return null;
  return (
    <View style={styles.part}>
      <Heading mark={<AwaitingDot />}>等你处理</Heading>
      {waiting.map((row, i) => (
        <View key={row.task.key}>
          {i > 0 && <Line />}
          <TaskRow {...listing.rowProps(row)} />
        </View>
      ))}
    </View>
  );
}

// NoTasks is said where there would be a list.
export function NoTasks(props: { archived?: boolean; only?: string }) {
  const c = usePalette();
  const { devices, order, deviceOnline, state } = useTaskStore();
  if (devices === null) return null;
  const away = tasksAway(devices, Object.values(state.tasks), props.only);
  if (!order.length && !props.archived) return <FirstDevice />;
  const none = props.archived
    ? '没有已归档的任务。'
    : props.only !== undefined
      ? !away.length && '这台设备上还没有任务。'
      : order.some(deviceOnline)
        ? '还没有任务。在下面写一句，让 Agent 开始做。'
        : '没有在线的设备。电脑开机并运行 Rift 后，这里会列出它上面的任务。';
  return (
    <Text style={[styles.p, styles.none, { color: c.textTertiary }]}>
      {none &&
      away.length > 0 &&
      props.only === undefined &&
      order.some(deviceOnline)
        ? `看得到的设备上${none}`
        : none}
      {away.map((n) => `${none ? '\n' : ''}${n}。`)}
    </Text>
  );
}

export function ArchiveLink({ listing }: { listing: TaskListing }) {
  const c = usePalette();
  const { inArchive, only } = listing;
  if (!inArchive) return null;
  return (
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
      <Text style={[styles.count, { color: c.textTertiary }]}>{inArchive}</Text>
      <Icon name="chevron" size={17} color={c.textTertiary} />
    </Pressable>
  );
}

// Between two rows.
export function Line() {
  const c = usePalette();
  return <View style={[styles.rule, { backgroundColor: c.separator }]} />;
}

const styles = StyleSheet.create({
  line: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 18,
    paddingHorizontal: 20,
    minHeight: 44,
  },
  // The list beside a page can be too narrow for both choices in one line.
  wrap: { flexWrap: 'wrap', alignContent: 'center', rowGap: 0 },
  own: { flexBasis: 'auto', minHeight: 22 },
  // The sign itself is in line with what is below it; the button around it is wider.
  part: { marginTop: space.lg },
  heading: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.sm,
    minHeight: 32,
  },
  headingText: { flex: 1, fontSize: 14, lineHeight: 20, fontWeight: '600' },
  end: { flexDirection: 'row', marginLeft: 'auto', marginRight: -10 },
  status: { flex: 1, fontSize: 13, lineHeight: 18, textAlign: 'right' },
  p: { fontSize: 15, lineHeight: 21 },
  error: { paddingHorizontal: 20, paddingBottom: space.sm },
  none: { marginTop: space.md },
  archived: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
    minHeight: 52,
    marginTop: space.lg,
    borderTopWidth: StyleSheet.hairlineWidth,
  },
  archivedText: { flex: 1, fontSize: 15, lineHeight: 21, fontWeight: '500' },
  count: { fontSize: 13, lineHeight: 18 },
  rule: { height: StyleSheet.hairlineWidth },
});
