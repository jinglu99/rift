import {
  cutDock,
  cutHead,
  cutLine,
  isCut,
  waitingForNet,
} from '@shared/cutoff';
import { routes } from '@shared/routes';
import type { Row } from '@shared/sessionlist';
import type { DeviceTask } from '@shared/state';
import { useState } from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';

import { AwaitingDot } from '@/components/awaiting-dot';
import { Button } from '@/components/button';
import { RightClick } from '@/components/input-view';
import { Spinner } from '@/components/spinner';
import { TextButton } from '@/components/text-button';
import type { TaskListing } from '@/components/use-task-list';
import { useSettled } from '@/components/use-settled';
import { useTaskStore } from '@/rift/tasks';
import { radius, shadow, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// How many show before the user asks for the others.
const FIRST = 4;

// useGoOn has a task that was cut off go on; it resolves with why not, or null.
export function useGoOn() {
  const { act } = useTaskStore();
  return (t: DeviceTask) =>
    act(routes.continueTask(t.device, t.id, t.cut_off?.id));
}

// CutOffCard is on top of the first page while tasks that were cut off wait for the user to have them go on
// (decision 0223).
export function CutOffCard({ listing }: { listing: TaskListing }) {
  const c = usePalette();
  const { act, deviceName } = useTaskStore();
  const goOn = useGoOn();
  const [all, setAll] = useState(false);
  const [busy, setBusy] = useState<ReadonlySet<string>>(new Set());
  const [failed, setFailed] = useState<Record<string, string>>({});
  const rows = listing.list.cut.filter((r) => isCut(r.task));
  if (rows.length === 0) return null;
  const run = async (
    list: Row[],
    what: (t: DeviceTask) => Promise<string | null>,
  ) => {
    const keys = list.map((r) => r.task.key);
    setBusy((b) => new Set([...b, ...keys]));
    await Promise.all(
      list.map(async ({ task }) => {
        const why = (await what(task)) ?? '';
        setFailed((f) => ({ ...f, [task.key]: why }));
      }),
    );
    setBusy((b) => new Set([...b].filter((k) => !keys.includes(k))));
  };
  // Those the user has not decided on yet.
  const idle = rows.filter(
    (r) => !busy.has(r.task.key) && !r.task.cut_off?.going,
  );
  const [only] = rows.length === 1 ? rows : [];
  const more = all ? 0 : rows.length - FIRST;
  // One device needs saying only once.
  const [first] = rows;
  const device =
    first.device !== undefined && rows.every((r) => r.device === first.device)
      ? deviceName(first.device)
      : '';
  return (
    <View
      accessibilityLabel="上次没做完"
      style={[
        styles.card,
        { backgroundColor: c.surface, boxShadow: shadow.card },
      ]}
    >
      <View style={styles.head}>
        <AwaitingDot />
        <Text
          accessibilityRole="header"
          style={[styles.count, { color: c.textAwaiting }]}
        >
          {cutHead(rows.length)}
        </Text>
        <Text
          numberOfLines={1}
          style={[styles.meta, { color: c.textTertiary }]}
        >
          {device}
        </Text>
      </View>
      {(more > 1 ? rows.slice(0, FIRST) : rows).map((r, i) => {
        const t = r.task;
        const own = failed[t.key];
        const line = own
          ? { text: own, bad: true }
          : cutLine(
              t.cut_off!,
              [
                r.project,
                device || r.device === undefined
                  ? undefined
                  : deviceName(r.device),
              ],
              r.boss,
            );
        return (
          <RightClick key={t.key} onMenu={() => listing.openMenu(t)}>
            <Pressable
              accessible={false}
              onPress={() => listing.openTask(t)}
              onLongPress={() => listing.openMenu(t)}
              style={({ pressed }) => [
                styles.row,
                i > 0 && {
                  borderTopWidth: StyleSheet.hairlineWidth,
                  borderTopColor: c.separator,
                },
                { opacity: pressed ? 0.6 : 1 },
              ]}
            >
              <View style={styles.words}>
                <Text
                  accessibilityRole="link"
                  numberOfLines={1}
                  onPress={() => listing.openTask(t)}
                  onLongPress={() => listing.openMenu(t)}
                  style={[styles.title, { color: c.text }]}
                >
                  {t.title || '未命名任务'}
                </Text>
                <Text
                  accessibilityRole={line.bad ? 'alert' : undefined}
                  numberOfLines={line.bad ? 3 : 1}
                  style={[
                    styles.meta,
                    { color: line.bad ? c.textError : c.textTertiary },
                  ]}
                >
                  {line.text}
                </Text>
              </View>
              {busy.has(t.key) || t.cut_off?.going ? (
                <View accessibilityLabel={waitingForNet}>
                  <Spinner />
                </View>
              ) : only ? null : (
                <Small
                  label={line.bad ? '再试一次' : '继续'}
                  hint={t.title}
                  onPress={() => void run([r], goOn)}
                />
              )}
            </Pressable>
          </RightClick>
        );
      })}
      {more > 1 && (
        <View style={styles.more}>
          <TextButton
            label={`还有 ${more} 个`}
            quiet
            onPress={() => setAll(true)}
          />
        </View>
      )}
      <View style={styles.acts}>
        <Button
          label="先不管"
          disabled={idle.length === 0}
          style={styles.half}
          onPress={() =>
            void run(idle, (t) =>
              act(routes.continueLater(t.device, t.id, t.cut_off?.id)),
            )
          }
        />
        <Button
          label={
            !only
              ? '全部继续'
              : only.task.cut_off?.failed || failed[only.task.key]
                ? '再试一次'
                : '继续'
          }
          primary
          disabled={idle.length === 0}
          style={styles.half}
          onPress={() => void run(idle, goOn)}
        />
      </View>
    </View>
  );
}

// Small is the button at the end of a row.
export function Small(props: {
  label: string;
  // What it is about, for who only hears it.
  hint: string;
  disabled?: boolean;
  // It takes back what was done right here. The second tap of a double tap was meant for what stood there before.
  undo?: boolean;
  // What it stands on is filled itself.
  deep?: boolean;
  onPress(): void;
}) {
  const c = usePalette();
  const settled = useSettled(props.label);
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={`${props.label}：${props.hint}`}
      accessibilityState={{ disabled: !!props.disabled }}
      disabled={props.disabled}
      hitSlop={6}
      onPress={() => {
        if (!props.undo || settled()) props.onPress();
      }}
      style={({ pressed }) => [
        styles.small,
        props.undo && [styles.undo, { borderColor: c.borderStrong }],
        {
          backgroundColor: props.undo
            ? undefined
            : props.deep
              ? c.separator
              : c.fill,
          opacity: props.disabled ? 0.5 : pressed ? 0.7 : 1,
        },
      ]}
    >
      <Text style={[styles.smallText, { color: c.text }]}>{props.label}</Text>
    </Pressable>
  );
}

// CutOffDock says so in the conversation itself, above the message box, also after the user put it off.
export function CutOffDock(props: {
  task: DeviceTask;
  disabled: boolean;
  onFail(why: string | null): void;
}) {
  const c = usePalette();
  const goOn = useGoOn();
  const [busy, setBusy] = useState(false);
  const { task } = props;
  if (!isCut(task)) return null;
  const d = cutDock(task.cut_off);
  return (
    <View
      accessibilityLabel="上次没做完"
      style={[
        styles.card,
        styles.dock,
        { backgroundColor: c.surface, boxShadow: shadow.card },
      ]}
    >
      <View style={styles.dockHead}>
        <AwaitingDot />
        <Text style={[styles.dockTitle, { color: c.text }]}>{d.title}</Text>
      </View>
      <Text
        accessibilityRole={d.bad ? 'alert' : undefined}
        style={[
          styles.dockText,
          { color: d.bad ? c.textError : c.textTertiary },
        ]}
      >
        {d.text}
      </Text>
      <Button
        label={d.button}
        primary
        busy={busy || !!task.cut_off.going}
        disabled={props.disabled}
        onPress={() => {
          setBusy(true);
          void goOn(task).then((why) => {
            setBusy(false);
            props.onFail(why);
          });
        }}
      />
    </View>
  );
}

const styles = StyleSheet.create({
  card: { borderRadius: radius.card, marginTop: space.xs },
  head: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.sm,
    paddingTop: space.lg,
    paddingBottom: space.xs,
    paddingHorizontal: space.lg,
  },
  count: { flex: 1, fontSize: 13, lineHeight: 18, fontWeight: '600' },
  meta: { fontSize: 13, lineHeight: 18 },
  row: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.md,
    minHeight: 62,
    marginHorizontal: space.lg,
    paddingVertical: space.sm,
  },
  words: { flex: 1, minWidth: 0 },
  title: { fontSize: 15, lineHeight: 21, fontWeight: '500' },
  small: {
    height: 36,
    paddingHorizontal: 14,
    borderRadius: radius.control,
    alignItems: 'center',
    justifyContent: 'center',
  },
  undo: { borderWidth: 1 },
  smallText: { fontSize: 14, lineHeight: 20, fontWeight: '600' },
  more: { paddingHorizontal: space.lg, alignItems: 'flex-start' },
  acts: {
    flexDirection: 'row',
    gap: space.sm,
    padding: space.lg,
    paddingTop: space.sm,
  },
  half: { flex: 1 },
  dock: {
    marginHorizontal: space.lg,
    marginBottom: space.sm,
    padding: space.lg,
  },
  dockHead: { flexDirection: 'row', alignItems: 'center', gap: space.sm },
  dockTitle: { fontSize: 17, lineHeight: 24, fontWeight: '600' },
  dockText: { fontSize: 14, lineHeight: 20, marginBottom: space.md },
});
