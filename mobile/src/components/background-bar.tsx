import {
  type BackgroundEntry,
  backgroundList,
  startTime,
} from '@shared/background';
import { type Block, isLive } from '@shared/state';
import type { TaskWait } from '@shared/types';
import { useMemo, useState } from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';

import { LINE } from '@/components/dock';
import { Icon } from '@/components/icon';
import { useOpenPanel } from '@/components/panels';
import { Spinner } from '@/components/spinner';
import { TextButton } from '@/components/text-button';
import { Waited, WaitMark } from '@/components/waits';
import type { StepAction } from '@/rift/client';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

const SHOWN = 3;

export const runOf = (e: BackgroundEntry) =>
  e.kind === 'step' ? e.step : e.card;

// useOpenEntry shows what a background run did: a command its output, a sub-agent its conversation.
export function useOpenEntry() {
  const open = useOpenPanel();
  return (e: BackgroundEntry, over = false) =>
    open(
      e.kind === 'step' ? { think: e.key } : { agent: e.path.join(',') },
      over,
    );
}

// BackgroundBar keeps what still runs in the background in sight over the message box; two or more fold into a line.
export function BackgroundBar(props: {
  items: Block[];
  // Set when the task does nothing but wait for them.
  wait?: TaskWait;
  disabled: boolean;
  onStep(id: string, action: StepAction): void;
}) {
  const c = usePalette();
  const [open, setOpen] = useState(false);
  const show = useOpenPanel();
  const openEntry = useOpenEntry();
  const live = useMemo(
    () => backgroundList(props.items).filter((e) => isLive(runOf(e).state)),
    [props.items],
  );
  if (!live.length) return null;
  const { wait } = props;
  const mark = wait ? <WaitMark /> : <Spinner size={16} />;
  const time = wait && (
    <Text style={[styles.at, { color: c.textTertiary }]}>
      <Waited wait={wait} brief />
    </Text>
  );
  const folds = live.length > 1;
  const rows = folds && !open ? [] : live.slice(0, SHOWN);
  return (
    <View accessibilityLabel="正在运行的后台任务" style={styles.box}>
      {folds && (
        <Pressable
          accessibilityRole="button"
          accessibilityLabel={`${live.length} 个后台任务在运行`}
          accessibilityState={{ expanded: open }}
          onPress={() => setOpen(!open)}
          style={styles.row}
        >
          {mark}
          <Text style={[styles.text, { color: c.textSecondary }]}>
            {live.length} 个后台任务在运行
          </Text>
          {time}
          <Icon
            name={open ? 'chevron-down' : 'chevron'}
            size={16}
            color={c.textTertiary}
          />
        </Pressable>
      )}
      {rows.map((e) => {
        const { id, startedAt } = runOf(e);
        const at = startTime(startedAt);
        return (
          <View key={e.key} style={styles.row}>
            <Pressable
              accessibilityRole="button"
              accessibilityLabel={`${e.label}，后台运行中${at && `，${at} 开始`}`}
              onPress={() => openEntry(e)}
              style={styles.main}
            >
              {!folds && mark}
              <Text
                numberOfLines={1}
                style={[styles.text, { color: c.textSecondary }]}
              >
                {e.label}
              </Text>
              {!folds && time}
              {(folds || !wait) && !!at && (
                <Text style={[styles.at, { color: c.textTertiary }]}>
                  {at} 开始
                </Text>
              )}
            </Pressable>
            {!!id && (
              <TextButton
                label="终止"
                quiet
                disabled={props.disabled}
                onPress={() => props.onStep(id, 'stop')}
              />
            )}
          </View>
        );
      })}
      {rows.length > 0 && live.length > rows.length && (
        <TextButton
          label={`还有 ${live.length - rows.length} 个，查看全部`}
          quiet
          onPress={() => show({ panel: 'background' })}
        />
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  box: {
    width: '100%',
    maxWidth: LINE + 40,
    alignSelf: 'center',
    paddingLeft: 20,
    paddingRight: space.sm,
  },
  row: { flexDirection: 'row', alignItems: 'center', gap: 10, minHeight: 44 },
  main: {
    flex: 1,
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
    minHeight: 44,
  },
  text: { flex: 1, fontSize: 14, lineHeight: 20 },
  at: { fontSize: 13, lineHeight: 18 },
});
