import { faceOf } from '@shared/avatar';
import { ALL, placeOf, taskPlaces, thingKey, things } from '@shared/board';
import {
  apart,
  type Boss,
  bossesOf,
  bossNote,
  bossy,
  onDevice,
} from '@shared/bosses';
import { boardsApart, standsApart } from '@shared/workview';
import { sentLine, sentRows } from '@shared/bosspanel';
import { type Report, reportsOf, taskIn } from '@shared/bossreply';
import {
  type BossRow,
  type BossWork,
  bossWork,
  calledOn,
  moreText,
  olderText,
} from '@shared/bosswork';
import { foldAllText, openedBoss } from '@shared/foldall';
import { fromBody, fromText, isAssignment, itsTurn } from '@shared/hub';
import { handsIn, waitsAs } from '@shared/line';
import { missing } from '@shared/outofsight';
import { projectOf } from '@shared/sameproject';
import { isUnseen, unreadOf } from '@shared/seen';
import { CHATS } from '@shared/sessionlist';
import { yourAsk } from '@shared/sidepages';
import { type LinedUp, taskOf } from '@shared/state';
import type { Avatar, MessageFrom } from '@shared/types';
import { router } from 'expo-router';
import { type ComponentRef, useMemo, useRef, useState } from 'react';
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
import { Icon } from '@/components/icon';
import { IconButton } from '@/components/icon-button';
import { QuoteButton } from '@/components/quotes';
import { RightClick } from '@/components/input-view';
import { Line } from '@/components/list-parts';
import { Spinner } from '@/components/spinner';
import { TaskRow } from '@/components/task-row';
import { UnreadCount } from '@/components/unread-count';
import { UnseenDot } from '@/components/unseen-dot';
import type { TaskListing } from '@/components/use-task-list';
import { open as openPage } from '@/layout/go';
import { usePanes, useTight } from '@/layout/panes';
import { Markdown } from '@/markdown/markdown';
import { taskHref, thingHref } from '@/rift/routes';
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

export type ListedBoss = Boss & { shown: BossWork };

// useBossesOn are all bosses with what of their work is to show: that on the one device to show, or all of it
// (decision 0293). What is done in works is listed with those.
export function useBossesOn(only: string | undefined): ListedBoss[] {
  const bosses = useBosses();
  const { boards, deviceOnline, works } = useTaskStore();
  return useMemo(() => {
    const elsewhere = standsApart(works.list, works.lost);
    const own = boardsApart(boards, elsewhere);
    return bosses.map((every) => {
      const all = apart(every, elsewhere, deviceOnline);
      const b = only === undefined ? all : onDevice(all, only, deviceOnline);
      const shown = bossWork(b, own, deviceOnline);
      return { ...b, waiting: shown.waiting, shown };
    });
  }, [bosses, only, boards, works.list, works.lost, deviceOnline]);
}

// FoldAll shuts the work of all bosses, or opens it once all of it is shut. Projects do not open in the list here
// (decision 0148).
export function FoldAll({ listing }: { listing: TaskListing }) {
  const { folded, keepFolded, seen } = useTaskStore();
  const keys = useBossesOn(listing.only)
    .filter(
      (b) =>
        b.shown.first.length > 0 || b.talks.some((t) => unreadOf(t, seen) > 0),
    )
    .map(openedBoss);
  if (keys.length === 0) return null;
  const anyOpen = keys.some((k) => folded.includes(k));
  return (
    <IconButton
      icon={anyOpen ? 'fold-all' : 'unfold-all'}
      label={foldAllText(anyOpen)}
      onPress={() => keepFolded(keys, !anyOpen)}
    />
  );
}

// BossRows leads to each boss, with the first of what goes on under it (decision 0204), which stays folded until the user
// opens it (decisions 0227, 0237).
export function BossRows({ listing }: { listing: TaskListing }) {
  const c = usePalette();
  const {
    deviceName,
    deviceOnline,
    folded,
    me,
    order,
    same,
    seen,
    toggleFolded,
  } = useTaskStore();
  const tight = useTight();
  const { split, task: open } = usePanes();
  // Those of which the user wants to see all.
  const [whole, setWhole] = useState<ReadonlySet<string>>(new Set());
  const bosses = useBossesOn(listing.only);
  if (bosses.length === 0) return null;
  const turnRest = (fold: string) =>
    setWhole((keys) => {
      const next = new Set(keys);
      if (!next.delete(fold)) next.add(fold);
      return next;
    });
  const names = order.length > 1 && listing.only === undefined;
  const row = (r: BossRow) => {
    const { task: t, yours } = r;
    const props = listing.rowProps({
      task: t,
      // Where it is comes before how it is.
      ...(bossy(t)
        ? {}
        : {
            project: [
              t.chat ? CHATS : projectOf(t, same),
              names && deviceName(t.device),
            ]
              .filter(Boolean)
              .join(' · '),
          }),
      offline: !deviceOnline(t.device),
      time: t.active_at || t.updated_at,
    });
    return (
      <TaskRow
        key={t.key}
        {...props}
        ask={yourAsk(r) ?? props.ask}
        yours={yours}
      />
    );
  };
  return (
    <View accessibilityLabel="总管和派出去的事" style={styles.part}>
      {bosses.map((b, i) => {
        const offline = !deviceOnline(b.device);
        const twin = bosses.some((o) => o !== b && o.name === b.name);
        const work = b.shown;
        const { waiting } = work;
        const place = twin ? deviceName(b.device) : '';
        const says = offline ? '离线' : bossNote({ ...b, ...work });
        // Stands out, as it is all there is to see of it while the work is folded.
        const calls = !offline && waiting ? `${waiting} 件等你` : '';
        const fold = openedBoss(b);
        const isOpen = folded.includes(fold);
        const all = whole.has(fold);
        // A talk is not among its work, so one with something to read comes before that.
        const talks = b.talks.filter(
          (t) =>
            unreadOf(t, seen) > 0 &&
            ![...work.first, ...work.rest].some((r) => r.task === t),
        );
        const some = work.first.length + talks.length > 0;
        // The one that is open beside the list shows wherever it is.
        const mine = split ? work.rest.filter((r) => r.task.key === open) : [];
        const left = work.rest.length - mine.length;
        const hidden = b.talks.filter(
          (t) => !isOpen || (!all && work.rest.some((r) => r.task === t)),
        );
        const unread = [b.task, ...hidden].reduce(
          (n, t) => n + unreadOf(t, seen),
          0,
        );
        const news = (rows: BossRow[]) =>
          rows.some((r) => isUnseen(r.task, me, seen));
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
                  accessibilityLabel={[
                    b.name,
                    b.title,
                    place,
                    says,
                    unread > 0 && `${unread} 条没看过`,
                  ]
                    .filter(Boolean)
                    .join('，')}
                  onPress={() => listing.openTask(b.task)}
                  onLongPress={() => listing.openMenu(b.task)}
                  style={({ pressed }) => [
                    styles.boss,
                    tight && styles.bossTight,
                    pressed && { backgroundColor: c.selected },
                  ]}
                >
                  <View>
                    <Face
                      name={b.name}
                      avatar={b.avatar}
                      size={tight ? 32 : 40}
                    />
                    <UnreadCount n={unread} at={split ? c.side : c.bg} />
                  </View>
                  <View style={styles.words}>
                    <Text numberOfLines={1} style={styles.line}>
                      <Text
                        maxFontSizeMultiplier={tight ? 1.3 : undefined}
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
                      numberOfLines={tight ? 3 : 2}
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
                  {some && !isOpen && news([...work.first, ...work.rest]) && (
                    <UnseenDot />
                  )}
                </Pressable>
              </RightClick>
              {some && (
                <Pressable
                  accessibilityRole="button"
                  accessibilityLabel={`${isOpen ? '收起' : '展开'}${b.name}派出去的`}
                  accessibilityState={{ expanded: isOpen }}
                  onPress={() => toggleFolded(fold)}
                  style={styles.fold}
                >
                  {({ pressed }) => (
                    <View
                      style={[
                        styles.knob,
                        { backgroundColor: pressed ? c.separator : c.fill },
                        isOpen && styles.over,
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
            {some && isOpen && (
              <View
                style={[
                  styles.under,
                  tight && styles.underTight,
                  { borderLeftColor: c.separator },
                ]}
              >
                {talks.map((task) =>
                  row({ task, name: task.title, yours: false }),
                )}
                {work.first.map(row)}
                {(all ? work.rest : mine).map(row)}
                {all && work.older > 0 && (
                  <Pressable
                    accessibilityRole="link"
                    onPress={() => openPage('/board?ended=1', split)}
                    style={({ pressed }) => [
                      styles.rest,
                      { opacity: pressed ? 0.5 : 1 },
                    ]}
                  >
                    <Text style={[styles.restText, { color: c.textSecondary }]}>
                      {olderText}
                    </Text>
                    <Icon name="chevron" size={16} color={c.textTertiary} />
                  </Pressable>
                )}
                {(all ? work.rest.length > 0 : left > 0) && (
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
                      (work.rest.some((r) => r.yours) ? (
                        <View accessible accessibilityLabel="有等你的">
                          <AwaitingDot />
                        </View>
                      ) : (
                        news(work.rest) && <UnseenDot />
                      ))}
                    <Text
                      numberOfLines={2}
                      style={[styles.restText, { color: c.textSecondary }]}
                    >
                      {all ? work.less : moreText(left, '件')}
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

// Handed is the line about what a turn gave away, and how each stands on a tap; what there is to do about them is in the
// panel of the boss (decision 0228).
export function Handed(props: {
  ids: string[];
  lined?: Record<string, LinedUp>;
  device: string;
}) {
  const c = usePalette();
  const { boards, categories, state, order, deviceName, deviceOnline } =
    useTaskStore();
  const [open, setOpen] = useState(false);
  const places = useMemo(() => taskPlaces(boards), [boards]);
  const place = (id: string) => {
    const thing = places.get(id);
    return thing && placeOf(thing);
  };
  const hands = handsIn({
    boards,
    categories,
    online: deviceOnline,
    tab: ALL,
  });
  const given = sentRows({
    ids: props.ids,
    lined: props.lined,
    task: (id) => taskOf(state.tasks, props.device, id),
    about: (t) => ({ name: calledOn(t, places.get(t.id)), place: place(t.id) }),
    thing: (id) =>
      things(boards).find((t) => t.key === thingKey(props.device, id)),
    waits: (t) => waitsAs(t, hands),
    online: deviceOnline,
  });
  const count = (how: 'lined' | 'idle') =>
    given.filter((g) => g.how === how).length;
  const line = sentLine(
    given.map((g) => g.name ?? ''),
    count('lined'),
    count('idle'),
  );
  return (
    <View
      accessibilityLabel="派出去的"
      style={[styles.from, { backgroundColor: c.fill }]}
    >
      <Pressable
        accessibilityRole="button"
        accessibilityState={{ expanded: open }}
        accessibilityLabel={line}
        onPress={() => setOpen(!open)}
        style={styles.fromHead}
      >
        <Icon name="message" size={16} color={c.textSecondary} />
        <Text
          numberOfLines={open ? undefined : 1}
          style={[styles.title, styles.words, { color: c.text }]}
        >
          {line}
        </Text>
        <View style={open && styles.turned}>
          <Icon name="chevron" size={16} color={c.textTertiary} />
        </View>
      </Pressable>
      {open && (
        <View style={styles.fromBody}>
          {given.map(({ id, task: t, thing, name, state: says }) => (
            <Pressable
              key={id}
              accessibilityRole="button"
              accessibilityLabel={t || thing ? `打开「${name}」` : undefined}
              disabled={!t && !thing}
              onPress={() =>
                t
                  ? router.push(taskHref(t.device, t.id))
                  : thing && router.push(thingHref(thing.device, thing.id))
              }
              style={styles.sent}
            >
              <Text
                numberOfLines={name ? 1 : undefined}
                style={[
                  styles.goText,
                  styles.words,
                  { color: t || thing ? c.text : c.textTertiary },
                ]}
              >
                {name ??
                  missing('这个任务', id, {
                    ...state,
                    order,
                    online: deviceOnline,
                    deviceName,
                  })}
              </Text>
              {name !== undefined && (
                <Text style={[styles.small, { color: c.textTertiary }]}>
                  {says}
                </Text>
              )}
            </Pressable>
          ))}
        </View>
      )}
    </View>
  );
}

// Answer is another task's own answer to the user.
export function Answer(props: {
  from: MessageFrom;
  text: string;
  isError: boolean;
  device: string;
  onQuote?(): void;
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
        {props.onQuote && (
          <QuoteButton label="引用这个回答" onPress={props.onQuote} />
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
  onQuote?(): void;
}) {
  const c = usePalette();
  const { state } = useTaskStore();
  const [open, setOpen] = useState(false);
  const { from, text } = props;
  const reports = open ? reportsOf(from, text) : null;
  const several = !!reports && reports.length > 1;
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
          name={
            bad
              ? 'alert'
              : given
                ? 'message'
                : from.some((f) => f.waits)
                  ? 'play'
                  : 'check'
          }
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
          {several ? (
            reports.map((r) => (
              <ReportRow
                key={r.from.task_id}
                report={r}
                device={props.device}
              />
            ))
          ) : (
            <Markdown text={reports ? reports[0].text : fromBody(text)} />
          )}
          {props.onQuote && (
            <Pressable
              accessibilityRole="button"
              onPress={() => props.onQuote!()}
              style={styles.go}
            >
              <Text style={[styles.goText, { color: c.text }]}>引用</Text>
            </Pressable>
          )}
          {from.map((f) => {
            const there = taskOf(state.tasks, props.device, f.task_id);
            return (
              !several &&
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

// ReportRow is what came of one of several tasks, with what it said on a tap.
function ReportRow({ report: r, device }: { report: Report; device: string }) {
  const c = usePalette();
  const [open, setOpen] = useState(false);
  return (
    <View style={[styles.report, { borderTopColor: c.separator }]}>
      <View style={styles.reportHead}>
        <Pressable
          accessibilityRole="button"
          accessibilityLabel={[r.from.title, r.note].filter(Boolean).join('，')}
          accessibilityState={{ expanded: open }}
          onPress={() => setOpen(!open)}
          style={styles.reportName}
        >
          <Text style={[styles.reportText, { color: c.text }]}>
            {r.from.title}
            {r.note !== '' && (
              <Text style={{ color: c.textTertiary }}>
                {'  '}
                {r.note}
              </Text>
            )}
          </Text>
        </Pressable>
        <TaskButton ids={[r.from.task_id]} device={device} />
      </View>
      {open && (
        <View style={styles.reportSaid}>
          <Markdown text={r.text} />
        </View>
      )}
    </View>
  );
}

// TaskButton leads to the task something is about, when that is one and it is there.
export function TaskButton(props: { ids: string[]; device: string }) {
  const c = usePalette();
  const { state } = useTaskStore();
  const there = taskIn(props.ids, (id) =>
    taskOf(state.tasks, props.device, id),
  );
  if (!there || bossy(there)) return null;
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={`打开任务「${there.title}」`}
      hitSlop={8}
      onPress={() => router.push(taskHref(there.device, there.id))}
      style={({ pressed }) => [styles.toTask, { opacity: pressed ? 0.5 : 1 }]}
    >
      <Text style={[styles.toTaskText, { color: c.textSecondary }]}>任务</Text>
      <Icon name="chevron" size={14} color={c.textSecondary} />
    </Pressable>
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
  if (itsTurn(props))
    return (
      <Pressable
        accessibilityRole="button"
        disabled={!there}
        onPress={() => there && router.push(taskHref(there.device, there.id))}
        style={[styles.from, styles.fromHead, { backgroundColor: c.fill }]}
      >
        <Icon name="play" size={16} color={c.textSecondary} />
        <Text style={[styles.title, styles.words, { color: c.text }]}>
          {props.text}
        </Text>
        {there && <Icon name="chevron" size={16} color={c.textTertiary} />}
      </Pressable>
    );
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

// Whom is the choice of whom a new conversation is with; '' is a new agent. small leaves only their faces, and the name
// of the one that is chosen.
export function Whom(props: {
  bosses: Boss[];
  value: string;
  small?: boolean;
  onPick(key: string): void;
}) {
  const c = usePalette();
  const { deviceName, deviceOnline } = useTaskStore();
  const { width } = useWindowDimensions();
  const strip = useRef<ComponentRef<typeof ScrollView>>(null);
  const { bosses, small } = props;
  const one = (key: string, name: string, sub: string, b?: Boss) => {
    const on = key === props.value;
    // One that was chosen stays so while its device is away; the others there cannot be picked.
    const away = !!b && !deviceOnline(b.device);
    const says = {
      accessibilityRole: 'radio',
      accessibilityState: { checked: on, disabled: away && !on },
      disabled: away && !on,
      accessibilityLabel: `${name}，${sub}`,
      onPress: () => props.onPick(key),
    } as const;
    if (small)
      return (
        <Pressable
          key={key}
          {...says}
          // One of many may be out of sight, with the face before it to show that there are more.
          onLayout={
            on
              ? (e) =>
                  strip.current?.scrollTo({
                    x: Math.max(0, e.nativeEvent.layout.x - 44),
                    animated: false,
                  })
              : undefined
          }
          style={[
            styles.face44,
            away && styles.faint,
            on && [
              styles.chosen,
              { backgroundColor: c.surface, borderColor: c.text },
            ],
            on && away && styles.dashed,
          ]}
        >
          <Face name={b?.name} avatar={b?.avatar} size={32} />
          {on && (
            <Text
              numberOfLines={1}
              style={[
                styles.title,
                { color: c.text, maxWidth: Math.min(width * 0.4, 240) },
              ]}
            >
              {name}
            </Text>
          )}
        </Pressable>
      );
    return (
      <Pressable
        key={key}
        {...says}
        // The one chosen is in sight.
        onLayout={
          on
            ? (e) => {
                const { x, width: w } = e.nativeEvent.layout;
                if (x + w > width - 20)
                  strip.current?.scrollTo({
                    x: x + w - width + 20,
                    animated: false,
                  });
              }
            : undefined
        }
        style={[
          styles.whom,
          {
            maxWidth: width * 0.7,
            backgroundColor: c.surface,
            borderColor: on ? c.text : 'transparent',
          },
          away && [
            styles.dashed,
            { borderColor: on ? c.textSecondary : c.textTertiary },
          ],
        ]}
      >
        <View style={away && styles.faint}>
          <Face name={b?.name} avatar={b?.avatar} size={32} />
        </View>
        <View style={styles.shrink}>
          <Text
            numberOfLines={1}
            style={[styles.title, { color: away ? c.textSecondary : c.text }]}
          >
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
      ref={strip}
      horizontal
      accessibilityRole="radiogroup"
      accessibilityLabel="和谁聊"
      keyboardShouldPersistTaps="handled"
      showsHorizontalScrollIndicator={false}
      style={small ? styles.faces : styles.strip}
      contentContainerStyle={small ? styles.facesIn : styles.choices}
    >
      {bosses.map((b) =>
        one(
          b.key,
          b.name,
          (!deviceOnline(b.device)
            ? [`「${deviceName(b.device)}」离线`]
            : [
                b.title,
                bosses.some((o) => o !== b && o.name === b.name)
                  ? deviceName(b.device)
                  : '',
              ]
          )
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
  faint: { opacity: 0.5 },
  dashed: {
    backgroundColor: 'transparent',
    borderStyle: 'dashed',
    boxShadow: 'none',
  },
  face: { alignItems: 'center', justifyContent: 'center' },
  letter: { fontWeight: '600' },
  part: { marginTop: space.lg },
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
  // The line stays below the middle of the face.
  bossTight: { gap: space.sm, paddingRight: 0 },
  underTight: { marginLeft: 15, paddingLeft: space.md },
  title: { fontSize: 15, lineHeight: 21, fontWeight: '600' },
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
  sent: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.md,
    minHeight: 44,
  },
  report: { borderTopWidth: StyleSheet.hairlineWidth },
  reportHead: { flexDirection: 'row', alignItems: 'center', gap: space.md },
  reportName: {
    flex: 1,
    minWidth: 0,
    minHeight: 44,
    justifyContent: 'center',
    paddingVertical: space.sm,
  },
  reportText: { fontSize: 15, lineHeight: 21 },
  reportSaid: { paddingBottom: space.md },
  toTask: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 2,
    minHeight: 28,
    marginVertical: -space.xs,
  },
  toTaskText: { fontSize: 14, lineHeight: 20, fontWeight: '500' },
  goText: { fontSize: 14, lineHeight: 20, fontWeight: '600' },
  strip: { flexGrow: 0, flexShrink: 0 },
  faces: { flex: 1 },
  facesIn: { gap: space.xs, paddingRight: space.md },
  face44: {
    minWidth: 44,
    height: 44,
    alignItems: 'center',
    justifyContent: 'center',
  },
  chosen: {
    flexDirection: 'row',
    gap: space.sm,
    paddingLeft: 5,
    paddingRight: 14,
    borderWidth: 2,
    borderRadius: radius.pill,
    boxShadow: shadow.token,
  },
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
