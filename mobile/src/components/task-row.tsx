import { askTool, planTool } from '@shared/ask';
import { relativeTime } from '@shared/format';
import { type Row, rowNote } from '@shared/sessionlist';
import { type DeviceTask, permissionTitle, toolLabel } from '@shared/state';
import type { Decision, Event } from '@shared/types';
import { Fragment, memo, type ReactNode, useState } from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';

import { DeviceTag } from '@/components/device-tag';
import { colors, radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

type Props = {
  row: Row;
  // The user's own id.
  me: string;
  // What it waits for the user to answer.
  ask?: Event;
  // Why that is not known, or ''.
  problem: string;
  deviceName(device: string): string;
  now: Date;
  // Resolves with an error message to show, or null when the answer was accepted.
  onDecide(
    task: DeviceTask,
    requestId: string,
    decision: Decision,
  ): Promise<string | null>;
  onOpen(task: DeviceTask): void;
  onLongPress(task: DeviceTask): void;
};

const dotColor = {
  waiting: colors.status.awaiting,
  running: colors.status.auto,
  error: colors.status.error,
  idle: colors.status.done,
  interrupted: colors.status.done,
} as const;

// The list is drawn again with every event of any task, most of which are about none of its rows.
export const TaskRow = memo(function TaskRow({
  row,
  me,
  ask,
  problem,
  deviceName,
  now,
  onDecide,
  onOpen,
  onLongPress,
}: Props) {
  const c = usePalette();
  const { task, offline } = row;
  // Questions and plans need the whole card to answer, so the list only leads there.
  const talk =
    ask?.tool === askTool
      ? { title: 'Claude 有问题想问你', action: '去回答' }
      : ask?.tool === planTool
        ? { title: '计划已写好，等你确认', action: '去确认' }
        : null;
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  const decide = async (d: Decision) => {
    if (!ask?.request_id) return;
    setBusy(true);
    setError('');
    const err = await onDecide(task, ask.request_id, d);
    setBusy(false);
    if (err) setError(err);
  };

  const quiet = { color: c.textTertiary };
  // The dot says that it runs, and the request says that it waits.
  const note =
    ask || task.status === 'running' ? '' : rowNote(task, me, offline);
  const meta: [string, ReactNode][] = [];
  if (row.project !== undefined)
    meta.push([
      'project',
      <Text key="p" numberOfLines={1} style={[styles.metaText, quiet]}>
        {row.project}
      </Text>,
    ]);
  if (row.device !== undefined)
    meta.push([
      'device',
      <DeviceTag key="d" name={deviceName(row.device)} online={!offline} />,
    ]);
  if (note && task.status !== 'error')
    meta.push([
      'note',
      <Text key="n" style={[styles.metaText, quiet]}>
        {note}
      </Text>,
    ]);
  // What it was doing when last seen is not news any more.
  const stale =
    offline && (task.status === 'running' || task.status === 'waiting');
  // The whole card opens the task; it stays out of the accessibility tree so the approve and deny
  // buttons remain separately reachable, and the title carries the link for screen readers.
  return (
    <Pressable
      accessible={false}
      onPress={() => onOpen(task)}
      onLongPress={() => onLongPress(task)}
      style={[
        styles.row,
        { backgroundColor: c.surface, borderColor: c.separator },
      ]}
    >
      <View
        style={[
          styles.dot,
          stale
            ? { borderWidth: 1.5, borderColor: c.textTertiary }
            : { backgroundColor: dotColor[task.status] ?? c.textTertiary },
        ]}
      />
      <View style={styles.main}>
        <View style={styles.head}>
          <Text
            accessibilityRole="link"
            accessibilityHint={offline ? '设备离线' : '长按打开操作菜单'}
            onPress={() => onOpen(task)}
            onLongPress={() => onLongPress(task)}
            numberOfLines={2}
            style={[styles.title, { color: offline ? c.textTertiary : c.text }]}
          >
            {task.title || '未命名任务'}
          </Text>
          <Text style={[styles.time, quiet]}>
            {relativeTime(row.time, now)}
          </Text>
        </View>
        {meta.length > 0 && (
          <View style={styles.meta}>
            {meta.map(([key, part], i) => (
              <Fragment key={key}>
                {i > 0 && <Text style={[styles.metaText, quiet]}>·</Text>}
                {part}
              </Fragment>
            ))}
          </View>
        )}
        {ask && (
          <>
            <Text style={[styles.askLabel, { color: c.textSecondary }]}>
              {talk ? talk.title : permissionTitle(ask.tool ?? '')}
            </Text>
            {!talk && (
              <Text
                numberOfLines={3}
                style={[styles.ask, { color: c.text, backgroundColor: c.code }]}
              >
                {toolLabel(ask.tool ?? '', ask.input ?? {}, task.workdir)}
              </Text>
            )}
            {talk ? (
              <View style={styles.actions}>
                <Pressable
                  accessibilityRole="button"
                  onPress={() => onOpen(task)}
                  style={[styles.btn, { backgroundColor: c.cta }]}
                >
                  <Text style={[styles.btnText, { color: c.ctaText }]}>
                    {talk.action}
                  </Text>
                </Pressable>
              </View>
            ) : (
              <View style={styles.actions}>
                <Pressable
                  accessibilityRole="button"
                  disabled={busy}
                  onPress={() => void decide('allow')}
                  style={[
                    styles.btn,
                    { backgroundColor: c.cta, opacity: busy ? 0.6 : 1 },
                  ]}
                >
                  <Text style={[styles.btnText, { color: c.ctaText }]}>
                    批准
                  </Text>
                </Pressable>
                <Pressable
                  accessibilityRole="button"
                  disabled={busy}
                  onPress={() => void decide('deny')}
                  style={[
                    styles.btn,
                    { borderColor: c.borderStrong, borderWidth: 1 },
                  ]}
                >
                  <Text style={[styles.btnText, { color: c.text }]}>拒绝</Text>
                </Pressable>
              </View>
            )}
            {error !== '' && (
              <Text
                accessibilityRole="alert"
                style={[styles.line, { color: colors.status.error }]}
              >
                {error}
              </Text>
            )}
          </>
        )}
        {!ask && problem !== '' && (
          <Text
            accessibilityRole="alert"
            style={[styles.line, { color: colors.status.error }]}
          >
            没能加载要你处理的内容：{problem}
          </Text>
        )}
        {note !== '' && task.status === 'error' && (
          <Text
            numberOfLines={2}
            style={[styles.line, { color: colors.status.error }]}
          >
            {note}
          </Text>
        )}
      </View>
    </Pressable>
  );
});

const styles = StyleSheet.create({
  row: {
    flexDirection: 'row',
    gap: space.md,
    marginTop: space.sm,
    paddingHorizontal: space.lg,
    paddingVertical: space.md,
    borderRadius: radius.container,
    borderWidth: StyleSheet.hairlineWidth,
  },
  dot: { width: 10, height: 10, borderRadius: radius.pill, marginTop: 6 },
  main: { flex: 1, minWidth: 0, gap: space.xs },
  head: { flexDirection: 'row', gap: space.sm },
  title: { flex: 1, fontSize: 16, lineHeight: 22, fontWeight: '600' },
  time: { fontSize: 13, lineHeight: 22 },
  meta: { flexDirection: 'row', alignItems: 'center', gap: 5 },
  metaText: { fontSize: 13, lineHeight: 18, flexShrink: 1 },
  askLabel: { fontSize: 13, lineHeight: 18 },
  ask: {
    fontFamily: 'monospace',
    fontSize: 13,
    lineHeight: 18,
    padding: space.sm,
    borderRadius: radius.micro,
  },
  actions: { flexDirection: 'row', gap: space.sm, marginTop: space.xs },
  btn: {
    minHeight: 40,
    paddingHorizontal: space.lg,
    borderRadius: radius.control,
    alignItems: 'center',
    justifyContent: 'center',
  },
  btnText: { fontSize: 15, fontWeight: '600' },
  line: { fontSize: 13, lineHeight: 18 },
});
