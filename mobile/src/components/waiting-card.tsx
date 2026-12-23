import { askTool, enterPlanTool, planTool } from '@shared/ask';
import { relativeTime } from '@shared/format';
import type { Row } from '@shared/sessionlist';
import { type DeviceTask, permissionTitle, requestDetail } from '@shared/state';
import type { Decision, Event } from '@shared/types';
import { memo, useState } from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';

import { AwaitingDot } from '@/components/awaiting-dot';
import { Button } from '@/components/button';
import { Icon } from '@/components/icon';
import { RightClick } from '@/components/input-view';
import { radius, shadow, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

export type Decide = (
  task: DeviceTask,
  requestId: string,
  decision: Decision,
) => Promise<string | null>;

// What a task waits for, in a few words.
export function askText(ask: Event | undefined): string {
  switch (ask?.tool) {
    case undefined:
      return '等你处理';
    case askTool:
      return '有问题想问你';
    case planTool:
      return '计划写好了，等你确认';
    case enterPlanTool:
      return '想先出计划';
    default:
      return permissionTitle(ask!.tool!);
  }
}

type Waits = { row: Row; ask?: Event; problem: string };

type CardProps = {
  items: Waits[];
  deviceName(device: string): string;
  now: Date;
  onDecide: Decide;
  onOpen(task: DeviceTask): void;
  onLongPress(task: DeviceTask): void;
};

// The list is drawn again with every event of any task, most of which are not about what waits.
const same = (a: CardProps, b: CardProps) =>
  a.now === b.now &&
  a.deviceName === b.deviceName &&
  a.onDecide === b.onDecide &&
  a.onOpen === b.onOpen &&
  a.onLongPress === b.onLongPress &&
  a.items.length === b.items.length &&
  a.items.every(
    (w, i) =>
      w.row === b.items[i].row &&
      w.ask === b.items[i].ask &&
      w.problem === b.items[i].problem,
  );

// WaitingCard is what needs the user: the first can be answered here, the others are one tap away.
export const WaitingCard = memo(function WaitingCard(props: CardProps) {
  const c = usePalette();
  const { items, now, onOpen, onLongPress } = props;
  const [first, ...rest] = items;
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState({ key: '', why: '' });
  const { task } = first.row;
  const { ask } = first;
  const decide = async (d: Decision) => {
    if (!ask?.request_id) return;
    setBusy(true);
    setFailed({ key: '', why: '' });
    const why = await props.onDecide(task, ask.request_id, d);
    setBusy(false);
    if (why) setFailed({ key: task.key, why });
  };
  const place = (r: Row) => {
    const at = `在 ${props.deviceName(r.task.device)} 上`;
    return r.project ? `${r.project}，${at}` : at;
  };
  // Questions and plans need the whole card to answer, so the list only leads there.
  const talk =
    ask?.tool === askTool ? '去回答' : ask?.tool === planTool ? '去确认' : '';
  const title = (t: DeviceTask, big?: boolean) => (
    <Text
      accessibilityRole="link"
      accessibilityHint="长按打开操作菜单"
      onPress={() => onOpen(t)}
      onLongPress={() => onLongPress(t)}
      numberOfLines={big ? 2 : 1}
      style={[big ? styles.big : styles.title, { color: c.text }]}
    >
      {t.title || '未命名任务'}
    </Text>
  );
  const why = first.problem
    ? `没能加载要你处理的内容：${first.problem}`
    : failed.key === task.key
      ? failed.why
      : '';
  return (
    <View
      style={[
        styles.card,
        { backgroundColor: c.surface, boxShadow: shadow.card },
      ]}
    >
      <RightClick onMenu={() => onLongPress(task)}>
        <Pressable
          accessible={false}
          onPress={() => onOpen(task)}
          onLongPress={() => onLongPress(task)}
          style={styles.first}
        >
          <View style={styles.line}>
            <AwaitingDot />
            <Text
              accessibilityRole="header"
              style={[styles.count, { color: c.textAwaiting }]}
            >
              {`${items.length} 件事等你`}
            </Text>
            <Text style={[styles.meta, { color: c.textTertiary }]}>
              {relativeTime(first.row.time, now)}
            </Text>
          </View>
          <View>
            {title(task, true)}
            <Text
              numberOfLines={1}
              style={[styles.meta, { color: c.textTertiary }]}
            >
              {place(first.row)}，{askText(ask)}
            </Text>
          </View>
          {ask && !talk && (
            <Text
              numberOfLines={3}
              style={[styles.code, { color: c.text, backgroundColor: c.code }]}
            >
              {requestDetail(ask, task.workdir)}
            </Text>
          )}
          {ask &&
            (talk ? (
              <Button label={talk} primary onPress={() => onOpen(task)} />
            ) : (
              <View style={styles.actions}>
                <Button
                  label="拒绝"
                  disabled={busy}
                  onPress={() => void decide('deny')}
                  style={styles.half}
                />
                <Button
                  label="批准"
                  primary
                  disabled={busy}
                  onPress={() => void decide('allow')}
                  style={styles.half}
                />
              </View>
            ))}
          {why !== '' && (
            <Text
              accessibilityRole="alert"
              style={[styles.meta, { color: c.textError }]}
            >
              {why}
            </Text>
          )}
        </Pressable>
      </RightClick>
      {rest.map(({ row, ask: a, problem }) => (
        <RightClick key={row.task.key} onMenu={() => onLongPress(row.task)}>
          <Pressable
            accessible={false}
            onPress={() => onOpen(row.task)}
            onLongPress={() => onLongPress(row.task)}
            style={({ pressed }) => [
              styles.other,
              { borderTopColor: c.separator, opacity: pressed ? 0.5 : 1 },
            ]}
          >
            <View style={styles.words}>
              {title(row.task)}
              <Text
                numberOfLines={1}
                style={[
                  styles.meta,
                  { color: problem ? c.textError : c.textTertiary },
                ]}
              >
                {problem ? `没能加载：${problem}` : askText(a)}
              </Text>
            </View>
            <Icon name="chevron" size={17} color={c.textTertiary} />
          </Pressable>
        </RightClick>
      ))}
    </View>
  );
}, same);

const styles = StyleSheet.create({
  card: { borderRadius: radius.card, marginTop: space.xs },
  first: { padding: space.lg, gap: space.md },
  line: { flexDirection: 'row', alignItems: 'center', gap: space.sm },
  count: { flex: 1, fontSize: 13, lineHeight: 18, fontWeight: '600' },
  big: { fontSize: 18, lineHeight: 25, fontWeight: '600' },
  title: { fontSize: 15, lineHeight: 21, fontWeight: '500' },
  meta: { fontSize: 13, lineHeight: 18 },
  code: {
    fontFamily: 'monospace',
    fontSize: 13,
    lineHeight: 20,
    paddingVertical: 10,
    paddingHorizontal: space.md,
    borderRadius: radius.control,
    overflow: 'hidden',
  },
  actions: { flexDirection: 'row', gap: space.sm },
  half: { flex: 1 },
  other: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.md,
    minHeight: 58,
    paddingVertical: space.sm,
    paddingHorizontal: space.lg,
    borderTopWidth: StyleSheet.hairlineWidth,
  },
  words: { flex: 1, minWidth: 0 },
});
