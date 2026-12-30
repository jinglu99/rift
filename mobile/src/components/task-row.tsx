import { relativeTime } from '@shared/format';
import { isPinned, type Row, rowNote } from '@shared/sessionlist';
import { type DeviceTask, onlyBackground } from '@shared/state';
import { waitNow } from '@shared/waits';
import { memo } from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';

import { AwaitingDot } from '@/components/awaiting-dot';
import { Icon } from '@/components/icon';
import { RightClick } from '@/components/input-view';
import { UnreadCount } from '@/components/unread-count';
import { UnseenDot } from '@/components/unseen-dot';
import { Spinner } from '@/components/spinner';
import { useWaited, WaitMark } from '@/components/waits';
import { useTight } from '@/layout/panes';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

type Props = {
  row: Row;
  // The user's own id.
  me: string;
  // What it waits for the user to answer, said instead of its state.
  ask?: string;
  // It is among others that do not wait for the user, and says so.
  yours?: boolean;
  // Why that is not known, or ''.
  problem: string;
  // It is open beside the list.
  selected: boolean;
  // It ended and was not looked at yet.
  unseen: boolean;
  // How many answers in a talk with a boss the user has not read.
  unread?: number;
  deviceName(device: string): string;
  now: Date;
  onOpen(task: DeviceTask): void;
  onLongPress(task: DeviceTask): void;
};

// The list is drawn again with every event of any task, most of which are about none of its rows.
export const TaskRow = memo(function TaskRow({
  row,
  me,
  ask,
  yours = false,
  problem,
  selected,
  unseen,
  unread = 0,
  deviceName,
  now,
  onOpen,
  onLongPress,
}: Props) {
  const c = usePalette();
  const tight = useTight();
  const { task, offline } = row;
  const failed = task.status === 'error';
  // The turning ring says that it runs.
  const running = task.status === 'running' && !offline;
  const wait = waitNow(task, () => !offline);
  // What it asks of the user goes before what it waits for.
  const waits = useWaited(ask === undefined ? wait : undefined);
  const note =
    ask ?? (running || failed || wait ? '' : rowNote(task, me, offline));
  const meta = [
    // First, as the end may have no room.
    waits,
    row.project,
    row.device !== undefined ? deviceName(row.device) : '',
    offline ? '离线' : '',
    note,
  ]
    .filter(Boolean)
    .join('，');
  const bad = problem
    ? `没能加载要你处理的内容：${problem}`
    : failed
      ? task.last_error
      : '';
  const wrong = bad !== '' && (
    <Text
      accessibilityRole={problem ? 'alert' : undefined}
      numberOfLines={2}
      style={[styles.meta, { color: c.textError }]}
    >
      {bad}
    </Text>
  );
  // In a narrow list the title has the whole width, and the state is below it; a ring alone is not worth a line.
  const below = tight && !(running && meta === '' && bad === '');
  const state = (
    <>
      {unread > 0 ? <UnreadCount n={unread} /> : unseen && <UnseenDot />}
      {isPinned(task, me) && (
        <Icon name="pin" size={14} color={c.textTertiary} />
      )}
      {yours ? (
        <AwaitingDot />
      ) : wait ? (
        <WaitMark size={below ? 13 : 16} />
      ) : running || (onlyBackground(task) && !offline) ? (
        <Spinner size={below ? 13 : undefined} />
      ) : (
        <Text style={[styles.meta, { color: c.textTertiary }]}>
          {relativeTime(row.time, now)}
        </Text>
      )}
    </>
  );
  // The whole row opens the task; the title carries the link for screen readers.
  return (
    <RightClick onMenu={() => onLongPress(task)}>
      <Pressable
        accessible={false}
        onPress={() => onOpen(task)}
        onLongPress={() => onLongPress(task)}
        style={({ pressed }) => [
          styles.row,
          (selected || pressed) && { backgroundColor: c.selected },
        ]}
      >
        <View style={styles.main}>
          <Text
            accessibilityRole="link"
            accessibilityHint={offline ? '设备离线' : '长按打开操作菜单'}
            accessibilityState={{ selected }}
            onPress={() => onOpen(task)}
            onLongPress={() => onLongPress(task)}
            numberOfLines={tight ? 2 : 1}
            style={[styles.title, { color: offline ? c.textTertiary : c.text }]}
          >
            {task.title || '未命名任务'}
          </Text>
          {below ? (
            <View style={styles.below}>
              {meta === '' && bad !== '' ? (
                <View style={styles.where}>{wrong}</View>
              ) : (
                <Text
                  numberOfLines={1}
                  style={[styles.meta, styles.where, { color: c.textTertiary }]}
                >
                  {meta}
                </Text>
              )}
              {state}
            </View>
          ) : (
            meta !== '' && (
              <Text
                numberOfLines={1}
                style={[styles.meta, { color: c.textTertiary }]}
              >
                {meta}
              </Text>
            )
          )}
          {!(below && meta === '') && wrong}
        </View>
        {!below && state}
      </Pressable>
    </RightClick>
  );
});

const styles = StyleSheet.create({
  row: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.md,
    minHeight: 58,
    marginHorizontal: -space.md,
    paddingHorizontal: space.md,
    paddingVertical: space.sm,
    borderRadius: 14,
  },
  main: { flex: 1, minWidth: 0, gap: 1 },
  title: { fontSize: 16, lineHeight: 23, fontWeight: '500' },
  meta: { fontSize: 13, lineHeight: 18 },
  below: { flexDirection: 'row', alignItems: 'center', gap: space.sm },
  where: { flex: 1, minWidth: 0 },
});
