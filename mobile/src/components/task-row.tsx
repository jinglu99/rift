import { askTool, planTool } from '@shared/ask';
import { agentShort, relativeTime } from '@shared/format';
import {
  type DeviceTask,
  pendingRequests,
  permissionTitle,
  toolLabel,
} from '@shared/state';
import type { Decision, Event } from '@shared/types';
import { useState } from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';

import { colors, radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

type Props = {
  task: DeviceTask;
  events: Event[];
  deviceName: string;
  deviceOnline: boolean;
  now: Date;
  // Resolves with an error message to show, or null when the answer was accepted.
  onDecide(requestId: string, decision: Decision): Promise<string | null>;
  onOpen(): void;
  onLongPress(): void;
};

const dotColor = {
  waiting: colors.status.awaiting,
  running: colors.status.auto,
  error: colors.status.error,
  idle: colors.status.done,
  interrupted: colors.status.done,
} as const;

export function TaskRow({
  task,
  events,
  deviceName,
  deviceOnline,
  now,
  onDecide,
  onOpen,
  onLongPress,
}: Props) {
  const c = usePalette();
  const ask =
    task.status === 'waiting' ? pendingRequests(events)[0] : undefined;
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
    const err = await onDecide(ask.request_id, d);
    setBusy(false);
    if (err) setError(err);
  };

  const line =
    task.status === 'error' ? task.last_error : !deviceOnline ? '设备离线' : '';
  // The whole card opens the task; it stays out of the accessibility tree so the approve and deny
  // buttons remain separately reachable, and the title carries the link for screen readers.
  return (
    <Pressable
      accessible={false}
      onPress={onOpen}
      onLongPress={onLongPress}
      style={[
        styles.row,
        { backgroundColor: c.surface, borderColor: c.separator },
      ]}
    >
      <View
        style={[
          styles.dot,
          { backgroundColor: dotColor[task.status] ?? c.textTertiary },
        ]}
      />
      <View style={styles.main}>
        <View style={styles.head}>
          <Text
            accessibilityRole="link"
            accessibilityHint="长按可以重命名"
            onPress={onOpen}
            onLongPress={onLongPress}
            numberOfLines={2}
            style={[styles.title, { color: c.text }]}
          >
            {task.title || '未命名任务'}
          </Text>
          <Text style={[styles.time, { color: c.textTertiary }]}>
            {relativeTime(task.updated_at, now)}
          </Text>
        </View>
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
                  onPress={onOpen}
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
                  disabled={busy || !deviceOnline}
                  onPress={() => decide('allow')}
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
                  disabled={busy || !deviceOnline}
                  onPress={() => decide('deny')}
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
        {line !== '' && (
          <Text
            numberOfLines={2}
            style={[
              styles.line,
              {
                color:
                  task.status === 'error'
                    ? colors.status.error
                    : c.textTertiary,
              },
            ]}
          >
            {line}
          </Text>
        )}
        <View style={styles.meta}>
          <Text
            style={[
              styles.chip,
              { color: c.textSecondary, backgroundColor: c.fill },
            ]}
          >
            {agentShort[task.agent] ?? task.agent}
          </Text>
          <Text style={[styles.metaText, { color: c.textTertiary }]}>
            {deviceName}
          </Text>
        </View>
      </View>
    </Pressable>
  );
}

const styles = StyleSheet.create({
  row: {
    flexDirection: 'row',
    gap: space.md,
    padding: space.lg,
    borderRadius: radius.container,
    borderWidth: StyleSheet.hairlineWidth,
  },
  dot: { width: 10, height: 10, borderRadius: radius.pill, marginTop: 6 },
  main: { flex: 1, minWidth: 0, gap: space.xs },
  head: { flexDirection: 'row', gap: space.sm },
  title: { flex: 1, fontSize: 16, lineHeight: 22, fontWeight: '600' },
  time: { fontSize: 13, lineHeight: 22 },
  askLabel: { fontSize: 13, lineHeight: 18, marginTop: space.xs },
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
  meta: { flexDirection: 'row', alignItems: 'center', gap: space.sm },
  chip: {
    fontSize: 11,
    lineHeight: 16,
    fontWeight: '600',
    paddingHorizontal: 6,
    borderRadius: radius.micro,
    overflow: 'hidden',
  },
  metaText: { fontSize: 12, lineHeight: 16 },
});
