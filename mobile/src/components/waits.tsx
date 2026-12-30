import type { Thing } from '@shared/board';
import type { Extra } from '@shared/line';
import { taskOf } from '@shared/state';
import type { TaskWait } from '@shared/types';
import {
  howLong,
  tillNext,
  waited,
  waitNow,
  waitOn,
  whenSent,
} from '@shared/waits';
import { useEffect, useState } from 'react';
import { StyleSheet, Text, View } from 'react-native';

import { Icon } from '@/components/icon';
import { useTaskStore } from '@/rift/tasks';
import { usePalette } from '@/theme/use-palette';

// useTime is the time, told anew after as long as next says.
function useTime(
  wait: TaskWait | undefined,
  next: (wait: TaskWait, now: number) => number,
): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!wait) return;
    let t: ReturnType<typeof setTimeout>;
    const tell = () => {
      const at = Date.now();
      setNow(at);
      t = setTimeout(tell, next(wait, at));
    };
    tell();
    return () => clearTimeout(t);
  }, [wait, next]);
  return now;
}
const aSecond = () => 1_000;

// useWaits says what the task that does something on the board, or that takes a place without being there, waits for.
export function useWaits() {
  const { deviceOnline, state } = useTaskStore();
  return {
    of: (t: Thing | undefined) =>
      t?.task_id
        ? waitOn(t, taskOf(state.tasks, t.device, t.task_id), deviceOnline)
        : undefined,
    hand: (x: Extra) =>
      waitNow(taskOf(state.tasks, x.device, x.task_id), deviceOnline),
  };
}

type Props = {
  wait: TaskWait;
  // Only for how long, where what for is said already.
  brief?: boolean;
};

// useWaited says what a task waits for and for how long, or '' when it does not. Only what calls it is drawn anew each
// minute, not the list that is in.
export function useWaited(wait: TaskWait | undefined): string {
  const now = useTime(wait, tillNext);
  return wait ? waited(wait, now) : '';
}

// Waited says that inside of a text.
export function Waited({ wait, brief }: Props) {
  const now = useTime(wait, tillNext);
  return <>{brief ? howLong(wait, now) : waited(wait, now)}</>;
}

// WhenSent says, inside of a text, when what is queued gets to the agent.
export function WhenSent({ wait }: { wait: TaskWait }) {
  return <>{whenSent(wait, useTime(wait, aSecond))}</>;
}

// A clock waits; what turns is at work.
export function WaitMark({ size = 16 }: { size?: number }) {
  const c = usePalette();
  return <Icon name="clock" size={size} color={c.textTertiary} />;
}

// WaitLine is that on a line of its own; before goes in front of what it waits for.
export function WaitLine(props: Props & { before?: string }) {
  const c = usePalette();
  return (
    <View style={styles.line}>
      <WaitMark size={13} />
      <Text numberOfLines={1} style={[styles.text, { color: c.textSecondary }]}>
        {props.before}
        <Waited {...props} />
      </Text>
    </View>
  );
}

const styles = StyleSheet.create({
  line: { flexDirection: 'row', alignItems: 'center', gap: 5 },
  text: { flexShrink: 1, fontSize: 13, lineHeight: 18 },
});
