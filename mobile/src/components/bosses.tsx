import { faceOf } from '@shared/avatar';
import { type Boss, bossesOf, bossNote } from '@shared/bosses';
import { doingNow } from '@shared/board';
import { isCut, notDone, waitingForNet } from '@shared/cutoff';
import { bossFold, type BossRow, bossWork } from '@shared/bosswork';
import { ago } from '@shared/devices';
import { agentName } from '@shared/format';
import { fromBody, fromText, isAssignment } from '@shared/hub';
import { isUnseen } from '@shared/seen';
import { rowNote } from '@shared/sessionlist';
import { type DeviceTask, onlyBackground, taskOf } from '@shared/state';
import type { Avatar, MessageFrom } from '@shared/types';
import { router } from 'expo-router';
import { useMemo, useState } from 'react';
import {
  Image,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  useColorScheme,
  useWindowDimensions,
  View,
} from 'react-native';

import { AwaitingDot } from '@/components/awaiting-dot';
import { Small, useGoOn } from '@/components/cut-off';
import { Icon } from '@/components/icon';
import { RightClick } from '@/components/input-view';
import { Line } from '@/components/list-parts';
import { Sheet, SheetItem } from '@/components/sheet';
import { Spinner } from '@/components/spinner';
import { TaskRow } from '@/components/task-row';
import { UnseenDot } from '@/components/unseen-dot';
import type { TaskListing } from '@/components/use-task-list';
import { Markdown } from '@/markdown/markdown';
import { taskHref } from '@/rift/routes';
import { useTaskStore } from '@/rift/tasks';
import { useNow } from '@/rift/use-now';
import { avatarTones, radius, shadow, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

export function useBosses(): Boss[] {
  const { state, categories, order, deviceOnline } = useTaskStore();
  const now = useNow();
  return useMemo(
    () =>
      bossesOf({
        tasks: Object.values(state.tasks),
        categories,
        order,
        online: deviceOnline,
        now,
      }),
    [state.tasks, categories, order, deviceOnline, now],
  );
}

// Face is a boss's avatar: round, so that it is not taken for a project. Without a name it is a new agent.
export function Face(props: { name?: string; avatar?: Avatar; size: number }) {
  const c = usePalette();
  const dark = useColorScheme() === 'dark';
  const { size } = props;
  const look = props.name ? faceOf(props.name, props.avatar) : undefined;
  const box = { width: size, height: size, borderRadius: size / 2 };
  if (look?.image)
    return (
      <Image
        source={{ uri: look.image }}
        style={box}
        accessibilityIgnoresInvertColors
      />
    );
  const tones = avatarTones[dark ? 'dark' : 'light'];
  const color = look?.color ?? 'gray';
  const back =
    color === 'ink' ? c.cta : color === 'gray' ? c.fill : tones[color];
  return (
    <View style={[styles.face, box, { backgroundColor: back }]}>
      {look ? (
        <Text
          allowFontScaling={false}
          style={[
            styles.letter,
            {
              color: color === 'ink' ? c.ctaText : c.text,
              fontSize: Math.round(size * (look.text.length > 2 ? 0.4 : 0.44)),
            },
          ]}
        >
          {look.text}
        </Text>
      ) : (
        <Icon name="plus" size={Math.round(size * 0.5)} color={c.text} />
      )}
    </View>
  );
}

// BossRows leads to each boss, with the first of what goes on under it (decision 0204), which the user can fold away
// (decision 0227).
export function BossRows({ listing }: { listing: TaskListing }) {
  const c = usePalette();
  const { boards, deviceName, deviceOnline, folded, me, seen, toggleFolded } =
    useTaskStore();
  // Those of which the user wants to see all.
  const [whole, setWhole] = useState<ReadonlySet<string>>(new Set());
  const bosses = useBosses().filter(
    (b) => listing.only === undefined || b.device === listing.only,
  );
  if (bosses.length === 0) return null;
  const turnRest = (fold: string) =>
    setWhole((keys) => {
      const next = new Set(keys);
      if (!next.delete(fold)) next.add(fold);
      return next;
    });
  const row = ({ task: t, yours, ask }: BossRow) => {
    const props = listing.rowProps({
      task: t,
      offline: !deviceOnline(t.device),
      time: t.active_at || t.updated_at,
    });
    return (
      <TaskRow key={t.key} {...props} ask={ask ?? props.ask} yours={yours} />
    );
  };
  return (
    <View accessibilityLabel="总管" style={styles.part}>
      <Text
        accessibilityRole="header"
        style={[styles.heading, { color: c.textSecondary }]}
      >
        总管
      </Text>
      {bosses.map((b, i) => {
        const offline = !deviceOnline(b.device);
        const twin = bosses.some((o) => o !== b && o.name === b.name);
        const work = bossWork(b, boards, deviceOnline);
        const { waiting } = work;
        const place = twin ? deviceName(b.device) : '';
        const says = offline ? '离线' : bossNote({ ...b, ...work });
        // Stands out, as it is all there is to see of it while the work is folded.
        const calls = !offline && waiting ? `${waiting} 件等你` : '';
        const fold = bossFold(b);
        const open = !folded.includes(fold);
        const all = whole.has(fold);
        const some = work.first.length + work.rest.length > 0;
        return (
          <View key={b.key}>
            {i > 0 && <Line />}
            <View style={styles.row}>
              <RightClick
                onMenu={() => listing.openMenu(b.task)}
                style={styles.words}
              >
                <Pressable
                  accessibilityRole="button"
                  accessibilityLabel={[b.name, b.title, place, says]
                    .filter(Boolean)
                    .join('，')}
                  onPress={() => listing.openTask(b.task)}
                  onLongPress={() => listing.openMenu(b.task)}
                  style={({ pressed }) => [
                    styles.boss,
                    pressed && { backgroundColor: c.selected },
                  ]}
                >
                  <Face name={b.name} avatar={b.avatar} size={40} />
                  <View style={styles.words}>
                    <Text numberOfLines={1} style={styles.line}>
                      <Text
                        style={[
                          styles.name,
                          { color: offline ? c.textTertiary : c.text },
                        ]}
                      >
                        {b.name}
                      </Text>
                      <Text style={[styles.small, { color: c.textTertiary }]}>
                        {'  '}
                        {b.title}
                      </Text>
                    </Text>
                    <Text
                      // Beside a page the list is narrow, and the numbers are what counts.
                      numberOfLines={2}
                      style={[styles.small, { color: c.textTertiary }]}
                    >
                      {place && `${place}，`}
                      {calls !== '' && (
                        <Text style={[styles.calls, { color: c.textAwaiting }]}>
                          {calls}
                        </Text>
                      )}
                      {says.slice(calls.length)}
                    </Text>
                  </View>
                  {!offline && waiting > 0 ? (
                    <AwaitingDot />
                  ) : (
                    !offline && b.task.status === 'running' && <Spinner />
                  )}
                </Pressable>
              </RightClick>
              {some && (
                <Pressable
                  accessibilityRole="button"
                  accessibilityLabel={`${open ? '收起' : '展开'}${b.name}派出去的`}
                  accessibilityState={{ expanded: open }}
                  onPress={() => toggleFolded(fold)}
                  style={styles.fold}
                >
                  {({ pressed }) => (
                    <View
                      style={[
                        styles.knob,
                        { backgroundColor: pressed ? c.separator : c.fill },
                        open && styles.over,
                      ]}
                    >
                      <Icon
                        name="chevron-down"
                        size={18}
                        weight={2.2}
                        color={c.textSecondary}
                      />
                    </View>
                  )}
                </Pressable>
              )}
            </View>
            {some && open && (
              <View style={[styles.under, { borderLeftColor: c.separator }]}>
                {work.first.map(row)}
                {all && work.rest.map(row)}
                {work.more !== '' && (
                  <Pressable
                    accessibilityRole="button"
                    accessibilityState={{ expanded: all }}
                    onPress={() => turnRest(fold)}
                    style={({ pressed }) => [
                      styles.rest,
                      { opacity: pressed ? 0.5 : 1 },
                    ]}
                  >
                    {!all &&
                      work.rest.some((r) => isUnseen(r.task, me, seen)) && (
                        <UnseenDot />
                      )}
                    <Text
                      numberOfLines={2}
                      style={[styles.restText, { color: c.textSecondary }]}
                    >
                      {all ? work.less : work.more}
                    </Text>
                    <View style={all && styles.over}>
                      <Icon
                        name="chevron-down"
                        size={16}
                        color={c.textTertiary}
                      />
                    </View>
                  </Pressable>
                )}
              </View>
            )}
          </View>
        );
      })}
    </View>
  );
}

// Handed lists what a turn gave away, as it stands now.
export function Handed(props: { ids: string[]; device: string }) {
  const c = usePalette();
  const { state, boards, deviceName, deviceOnline } = useTaskStore();
  const goOn = useGoOn();
  // The one that is being told to go on, and why another could not.
  const [busy, setBusy] = useState('');
  const [failed, setFailed] = useState({ id: '', why: '' });
  return (
    <View
      accessibilityLabel="派出去的"
      style={[
        styles.handed,
        { borderColor: c.separator, backgroundColor: c.surface },
      ]}
    >
      {props.ids.map((id, i) => {
        const t = taskOf(state.tasks, props.device, id);
        const offline = !!t && !deviceOnline(t.device);
        const at =
          !!t && !offline && t.status === 'running' && doingNow(boards, t.id);
        return (
          <View
            key={id}
            style={
              i > 0 && {
                borderTopWidth: StyleSheet.hairlineWidth,
                borderTopColor: c.separator,
              }
            }
          >
            {t ? (
              <Pressable
                accessibilityRole="button"
                accessibilityLabel={`打开「${t.title}」`}
                onPress={() => router.push(taskHref(t.device, t.id))}
                style={({ pressed }) => [
                  styles.job,
                  { opacity: pressed ? 0.6 : 1 },
                ]}
              >
                <View style={styles.words}>
                  <Text
                    numberOfLines={2}
                    style={[styles.title, { color: c.text }]}
                  >
                    {t.title}
                  </Text>
                  <Text
                    numberOfLines={1}
                    style={[styles.small, { color: c.textTertiary }]}
                  >
                    {[
                      t.device !== props.device && deviceName(t.device),
                      agentName[t.agent],
                      t.branch,
                      stand(t, offline),
                    ]
                      .filter(Boolean)
                      .join(' · ')}
                  </Text>
                  {failed.id === id && !!failed.why && (
                    <Text
                      accessibilityRole="alert"
                      style={[styles.small, { color: c.textError }]}
                    >
                      {`没能继续：${failed.why}`}
                    </Text>
                  )}
                  {!!at && (
                    <Text
                      numberOfLines={2}
                      style={[styles.small, { color: c.textSecondary }]}
                    >
                      {at}
                    </Text>
                  )}
                </View>
                {!offline && t.status === 'waiting' ? (
                  <AwaitingDot />
                ) : !offline &&
                  (t.status === 'running' || onlyBackground(t)) ? (
                  <Spinner />
                ) : !offline && isCut(t) && !t.cut_off.going ? (
                  <Small
                    label={t.cut_off.failed ? '再试一次' : '继续'}
                    hint={t.title}
                    disabled={busy === id}
                    onPress={() => {
                      setBusy(id);
                      void goOn(t).then((why) => {
                        setBusy('');
                        setFailed({ id, why: why ?? '' });
                      });
                    }}
                  />
                ) : (
                  <Icon name="chevron" size={16} color={c.textTertiary} />
                )}
              </Pressable>
            ) : (
              <Text style={[styles.gone, { color: c.textTertiary }]}>
                这个任务已经删除
              </Text>
            )}
          </View>
        );
      })}
    </View>
  );
}

function stand(t: DeviceTask, offline: boolean): string {
  if (offline) return '设备离线';
  if (t.status === 'running') return '在做';
  if (isCut(t)) return t.cut_off.going ? waitingForNet : `${notDone}，等你决定`;
  return rowNote(t, '', false) || (t.status === 'idle' ? '做完了' : '');
}

// Answer is another task's own answer to the user.
export function Answer(props: {
  from: MessageFrom;
  text: string;
  isError: boolean;
  device: string;
}) {
  const c = usePalette();
  const { state } = useTaskStore();
  const { from } = props;
  const there = taskOf(state.tasks, props.device, from.task_id);
  return (
    <View style={styles.answer}>
      <View style={styles.origin}>
        <Text style={[styles.small, styles.words, { color: c.textTertiary }]}>
          {props.isError
            ? `「${from.title}」的 Agent 没能回答`
            : `「${from.title}」的 Agent 直接回答`}
        </Text>
        {there && (
          <Pressable
            accessibilityRole="button"
            hitSlop={12}
            onPress={() => router.push(taskHref(there.device, there.id))}
          >
            <Text style={[styles.small, { color: c.textSecondary }]}>
              看原对话
            </Text>
          </Pressable>
        )}
      </View>
      <Markdown text={props.text} />
    </View>
  );
}

// FromOthers is a message the user did not write: one line, and the whole of it on a tap.
export function FromOthers(props: {
  from: MessageFrom[];
  text: string;
  device: string;
}) {
  const c = usePalette();
  const { state } = useTaskStore();
  const [open, setOpen] = useState(false);
  const { from, text } = props;
  const bad = from.some((f) =>
    ['failed', 'stopped', 'gone', 'unhelped'].includes(f.kind),
  );
  const given = isAssignment(text);
  return (
    <View style={[styles.from, { backgroundColor: c.fill }]}>
      <Pressable
        accessibilityRole="button"
        accessibilityState={{ expanded: open }}
        accessibilityLabel={fromText(from, text)}
        onPress={() => setOpen(!open)}
        style={styles.fromHead}
      >
        <Icon
          name={bad ? 'alert' : given ? 'message' : 'check'}
          size={16}
          color={bad ? c.textAttention : c.textSecondary}
        />
        <Text style={[styles.title, styles.words, { color: c.text }]}>
          {fromText(from, text)}
        </Text>
        <View style={open && styles.turned}>
          <Icon name="chevron" size={16} color={c.textTertiary} />
        </View>
      </Pressable>
      {open && (
        <View style={styles.fromBody}>
          <Markdown text={fromBody(text)} />
          {from.map((f) => {
            const there = taskOf(state.tasks, props.device, f.task_id);
            return (
              there && (
                <Pressable
                  key={f.task_id}
                  accessibilityRole="button"
                  onPress={() => router.push(taskHref(there.device, there.id))}
                  style={styles.go}
                >
                  <Text style={[styles.goText, { color: c.text }]}>
                    打开「{f.title}」
                  </Text>
                </Pressable>
              )
            );
          })}
        </View>
      )}
    </View>
  );
}

// Aside is a line about what came back to a talk beside this conversation, with the way there (decision 0213).
export function Aside(props: {
  text: string;
  from: MessageFrom;
  device: string;
}) {
  const c = usePalette();
  const { state } = useTaskStore();
  const there = taskOf(state.tasks, props.device, props.from.task_id);
  return (
    <Pressable
      accessibilityRole="button"
      disabled={!there}
      onPress={() => there && router.push(taskHref(there.device, there.id))}
      style={styles.aside}
    >
      <Text style={[styles.small, styles.mid, { color: c.textTertiary }]}>
        {props.text}
        {there && <Text style={{ color: c.textSecondary }}> · 过去看</Text>}
      </Text>
    </Pressable>
  );
}

// Talks leads to the talks beside a boss's own conversation, and begins another one.
export function Talks(props: {
  boss: Boss;
  onAnother(): void;
  onClose(): void;
}) {
  const now = useNow();
  return (
    <Sheet
      label="单独聊过的"
      title={`和${props.boss.name}单独聊过的`}
      onClose={props.onClose}
    >
      <SheetItem label="另开一段" icon="plus" onPress={props.onAnother} />
      {props.boss.talks.map((t) => (
        <SheetItem
          key={t.key}
          label={t.title}
          note={
            t.status === 'waiting'
              ? '等你'
              : t.status === 'running'
                ? '在说'
                : ago(t.active_at || t.updated_at, now)
          }
          onPress={() => {
            props.onClose();
            router.push(taskHref(t.device, t.id));
          }}
        />
      ))}
    </Sheet>
  );
}

// Whom is the choice of whom a new conversation is with; '' is a new agent.
export function Whom(props: {
  bosses: Boss[];
  value: string;
  onPick(key: string): void;
}) {
  const c = usePalette();
  const { deviceName } = useTaskStore();
  const { width } = useWindowDimensions();
  const { bosses } = props;
  const one = (key: string, name: string, sub: string, b?: Boss) => {
    const on = key === props.value;
    return (
      <Pressable
        key={key}
        accessibilityRole="radio"
        accessibilityState={{ checked: on }}
        accessibilityLabel={`${name}，${sub}`}
        onPress={() => props.onPick(key)}
        style={[
          styles.whom,
          {
            maxWidth: width * 0.7,
            backgroundColor: c.surface,
            borderColor: on ? c.text : 'transparent',
          },
        ]}
      >
        <Face name={b?.name} avatar={b?.avatar} size={32} />
        <View style={styles.shrink}>
          <Text numberOfLines={1} style={[styles.title, { color: c.text }]}>
            {name}
          </Text>
          <Text
            numberOfLines={1}
            style={[styles.small, { color: c.textTertiary }]}
          >
            {sub}
          </Text>
        </View>
      </Pressable>
    );
  };
  return (
    <ScrollView
      horizontal
      accessibilityRole="radiogroup"
      accessibilityLabel="和谁聊"
      keyboardShouldPersistTaps="handled"
      showsHorizontalScrollIndicator={false}
      style={styles.strip}
      contentContainerStyle={styles.choices}
    >
      {bosses.map((b) =>
        one(
          b.key,
          b.name,
          [
            b.title,
            bosses.some((o) => o !== b && o.name === b.name)
              ? deviceName(b.device)
              : '',
          ]
            .filter(Boolean)
            .join('，') || '接着上次说',
          b,
        ),
      )}
      {one('', '新的 Agent', '直接做一件事')}
    </ScrollView>
  );
}

const styles = StyleSheet.create({
  face: { alignItems: 'center', justifyContent: 'center' },
  letter: { fontWeight: '600' },
  part: { marginTop: space.lg },
  heading: {
    fontSize: 14,
    lineHeight: 20,
    fontWeight: '600',
    paddingBottom: space.xs,
  },
  row: {
    flexDirection: 'row',
    alignItems: 'center',
    marginHorizontal: -space.md,
  },
  boss: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.md,
    minHeight: 60,
    paddingHorizontal: space.md,
    borderRadius: 14,
  },
  // As large as it can be beside the way to the conversation.
  fold: {
    width: 60,
    minHeight: 60,
    alignItems: 'center',
    justifyContent: 'center',
  },
  knob: {
    width: 36,
    height: 36,
    borderRadius: radius.pill,
    alignItems: 'center',
    justifyContent: 'center',
  },
  over: { transform: [{ rotate: '180deg' }] },
  calls: { fontWeight: '600' },
  rest: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.sm,
    minHeight: 48,
  },
  restText: {
    flexShrink: 1,
    fontSize: 14,
    lineHeight: 20,
    fontWeight: '500',
  },
  words: { flex: 1, minWidth: 0 },
  shrink: { flexShrink: 1 },
  line: { lineHeight: 24 },
  name: { fontSize: 17, lineHeight: 24, fontWeight: '700' },
  small: { fontSize: 13, lineHeight: 18 },
  aside: { minHeight: 32, justifyContent: 'center' },
  mid: { textAlign: 'center' },
  under: {
    marginLeft: 19,
    marginBottom: space.sm,
    paddingLeft: 32,
    borderLeftWidth: 1,
  },
  handed: {
    borderWidth: StyleSheet.hairlineWidth,
    borderRadius: 16,
    overflow: 'hidden',
  },
  job: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.md,
    minHeight: 60,
    paddingHorizontal: space.lg,
    paddingVertical: space.sm,
  },
  title: { fontSize: 15, lineHeight: 21, fontWeight: '600' },
  gone: { fontSize: 14, lineHeight: 20, padding: space.lg },
  answer: { gap: space.xs },
  origin: { flexDirection: 'row', gap: space.md },
  from: { borderRadius: radius.control },
  fromHead: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.sm,
    minHeight: 48,
    paddingHorizontal: space.md,
    paddingVertical: space.sm,
  },
  turned: { transform: [{ rotate: '90deg' }] },
  fromBody: { paddingHorizontal: space.md, paddingBottom: space.md },
  go: { minHeight: 44, justifyContent: 'center' },
  goText: { fontSize: 14, lineHeight: 20, fontWeight: '600' },
  strip: { flexGrow: 0 },
  choices: {
    gap: 10,
    paddingHorizontal: 20,
    paddingTop: space.xs,
    paddingBottom: space.md,
  },
  whom: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
    minHeight: 60,
    paddingHorizontal: space.md,
    borderWidth: 2,
    borderRadius: 16,
    boxShadow: shadow.token,
  },
});
