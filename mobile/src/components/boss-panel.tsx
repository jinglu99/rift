import {
  changeFor,
  type EndAct,
  GO_ON,
  notEnded,
  type Thing,
} from '@shared/board';
import { reachable } from '@shared/boardaway';
import type { Boss } from '@shared/bosses';
import {
  bossPanelName,
  type Look,
  panelCall,
  type PanelRow,
  panelRow,
  panelTalks,
  panelTasks,
  splitPanel,
  type TalkRow,
} from '@shared/bosspanel';
import type { BossRow } from '@shared/bosswork';
import { workAt, workQuote } from '@shared/workquote';
import { busyInWorks } from '@shared/workview';
import { isCut } from '@shared/cutoff';
import { endedSince } from '@shared/ended';
import { routes } from '@shared/routes';
import { isUnseen, unreadOf } from '@shared/seen';
import { notTakenBack } from '@shared/settled';
import type { DeviceTask } from '@shared/state';
import type { Todo } from '@shared/types';
import { router } from 'expo-router';
import { useEffect, useRef, useState } from 'react';
import {
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  useWindowDimensions,
  View,
} from 'react-native';

import { AwaitingDot } from '@/components/awaiting-dot';
import { Small, useGoOn } from '@/components/cut-off';
import { Icon } from '@/components/icon';
import {
  type Line,
  LineMore,
  StopCards,
  useLine,
  useOpenHand,
  useSays,
} from '@/components/line';
import { RightClick } from '@/components/input-view';
import { Sheet, type SheetRoom } from '@/components/sheet';
import { Spinner } from '@/components/spinner';
import { useTaskMenu } from '@/components/task-menu';
import { useWaited, WaitMark } from '@/components/waits';
import { LongRead } from '@/components/took';
import { UnreadCount } from '@/components/unread-count';
import { UnseenDot } from '@/components/unseen-dot';
import { taskHref, thingHref } from '@/rift/routes';
import { useTaskStore } from '@/rift/tasks';
import { useAsk } from '@/rift/use-ask';
import { useQuotes } from '@/rift/use-quoting';
import { useWork } from '@/rift/use-work';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// useBossPanel is what there is to show about a boss beside its conversation, by the rules all clients share (decision
// 0228).
function useBossPanel(all: Boss, fits?: number) {
  const store = useTaskStore();
  const { deviceOnline: online, me, seen } = store;
  const { work, facts } = useWork(all, 'listed')!;
  const { now, boss } = facts;
  const talks = panelTalks(boss, {
    online,
    unseen: (t) => isUnseen(t, me, seen),
    now,
    fits,
  });
  return { store, facts, work, talks };
}

// useParts divides the page between the work and the talks, by the rules of the computer but with nothing to drag, which
// would be in the way of scrolling (decision 0269).
function useParts(talks: number, { room, bottom }: SheetRoom) {
  const { fontScale } = useWindowDimensions();
  // What all of the work takes, once that is known.
  const [work, setWork] = useState(Infinity);
  const least = (high: number, text: number) =>
    Math.max(high, text * fontScale);
  const head = least(HEAD, 24);
  return {
    setWork,
    split: splitPanel({
      room,
      tasks: head + work,
      least: head + 2 * (least(WORK - 16, 21 + 18) + 16),
      // While there is none, a few words are in their place.
      talks: talks || 1,
      talk: talks ? least(TALK, 21) : 63 * fontScale + space.lg,
      more: least(TALK, 18),
      frame: head + space.xs + 1 + bottom,
    }),
  };
}

// BossPanelButton leads to the work of a boss and the talks beside it, and says how much of it waits for the user.
export function BossPanelButton(props: {
  boss: Boss;
  // The conversation it is beside, where what is quoted goes.
  here: DeviceTask;
  // Why nothing can be quoted now, or ''.
  noQuote: string;
  onQuoted(): void;
  // Its device is away.
  blocked: boolean;
  onTalkAside(): void;
}) {
  const c = usePalette();
  const { work, talks } = useBossPanel(props.boss);
  const [open, setOpen] = useState(false);
  const call = panelCall(work, talks);
  return (
    <>
      <Pressable
        accessibilityRole="button"
        accessibilityLabel={[bossPanelName, call?.text]
          .filter(Boolean)
          .join('，')}
        hitSlop={4}
        onPress={() => setOpen(true)}
        style={({ pressed }) => [
          styles.call,
          { backgroundColor: c.fill, opacity: pressed ? 0.6 : 1 },
        ]}
      >
        {call && (call.waits ? <AwaitingDot /> : <UnseenDot />)}
        <Text style={[styles.callText, { color: c.text }]}>
          {call?.text ?? bossPanelName}
        </Text>
      </Pressable>
      {open && <BossPanel {...props} onClose={() => setOpen(false)} />}
    </>
  );
}

type PanelProps = Parameters<typeof BossPanelButton>[0] & { onClose(): void };

const BossPanel = (props: PanelProps) => (
  <Sheet label={bossPanelName} onClose={props.onClose}>
    {(has) => <Parts {...props} has={has} />}
  </Sheet>
);

function Parts(props: PanelProps & { has: SheetRoom }) {
  const c = usePalette();
  const { boss, has } = props;
  const { split, setWork } = useParts(boss.talks.length, has);
  const { store, facts, work, talks } = useBossPanel(boss, split?.fits);
  const { ended, putTodo, send } = store;
  const { seen } = store;
  const ask = useAsk();
  const goOn = useGoOn();
  const quoting = useQuotes(props.here.key);
  const openMenu = useTaskMenu();
  const [allFinished, setAllFinished] = useState(false);
  const [allDone, setAllDone] = useState(false);
  const [allTalks, setAllTalks] = useState(false);
  // What had ended before is with what is over.
  const [before] = useState(ended);
  const tasks = panelTasks(
    work,
    endedSince(ended, before),
    store.deviceOnline,
    busyInWorks(work, store.works.list),
  );
  const line: Line = {
    lined: tasks.lined,
    hands: work.hands ? [work.hands] : [],
  };
  const openHand = useOpenHand();
  const go = (t: DeviceTask, at?: 'asked') => {
    props.onClose();
    router.push(taskHref(t.device, t.id, at));
  };
  // Each resolves with why it was not done, or null.
  const settle = async (thing: Thing, act: EndAct) => {
    const req = changeFor(thing, act);
    if (!req) return null;
    const r = await ask<Todo>(routes.changeTodo(thing.device, thing.id, req));
    if (r.ok) putTodo(thing.device, r.data, thing);
    return r.ok ? null : r.error;
  };
  const goOnWith = (t: DeviceTask) =>
    isCut(t) ? goOn(t) : send(t.device, t.id, GO_ON);
  const quote = (r: BossRow) => {
    const i = workAt(quoting.quotes, r.task.id);
    if (i >= 0) return quoting.remove(i);
    quoting.add([workQuote(r, facts)]);
    props.onClose();
    props.onQuoted();
  };
  const row = (r: BossRow) => {
    const p = panelRow(r, facts);
    const act = async () => {
      const does = p.act?.does;
      if (r.thing && does === 'settle') return settle(r.thing, 'done');
      if (r.about && does === 'takeBack') {
        const why = await settle(r.about, 'next');
        return why && notTakenBack(why);
      }
      if (!r.about || (does !== 'end' && does !== 'undo'))
        return goOnWith(r.task);
      const to = does === 'end' ? 'done' : 'next';
      const why = await settle(r.about, to);
      return why && notEnded(to, why);
    };
    return (
      <WorkRow
        // What was asked of it is over once it has changed.
        key={`${r.task.key} ${r.task.updated_at} ${r.about?.version ?? ''}`}
        row={p}
        onOpen={() => go(r.task, 'asked')}
        act={act}
        quoted={workAt(quoting.quotes, r.task.id) >= 0}
        noQuote={props.noQuote}
        onQuote={() => quote(r)}
      />
    );
  };
  const talk = (r: TalkRow) => {
    // Opened but not read to its end, it is nothing new any more and still has some.
    const n = unreadOf(r.task, seen);
    return (
      <RightClick
        key={r.task.key}
        onMenu={() => {
          props.onClose();
          openMenu(r.task);
        }}
      >
        <Pressable
          accessibilityRole="button"
          accessibilityLabel={[
            r.task.title,
            n > 0 ? `${n} 条没看过` : r.look === 'new' && '有新回复',
            r.time,
          ]
            .filter(Boolean)
            .join('，')}
          onPress={() => go(r.task)}
          onLongPress={() => {
            props.onClose();
            openMenu(r.task);
          }}
          style={({ pressed }) => [styles.talk, { opacity: pressed ? 0.5 : 1 }]}
        >
          <View style={styles.mark}>
            {r.look === 'asks' ? (
              <AwaitingDot />
            ) : r.look === 'goes' ? (
              <Spinner />
            ) : (
              <Icon name="message" size={16} color={c.textTertiary} />
            )}
          </View>
          <Text
            numberOfLines={1}
            style={[
              styles.talkText,
              ['new', 'asks'].includes(r.look) && styles.strong,
              { color: r.look === 'away' ? c.textTertiary : c.text },
            ]}
          >
            {r.task.title}
          </Text>
          {n > 0 ? <UnreadCount n={n} /> : r.look === 'new' && <UnseenDot />}
          <Text style={[styles.small, { color: c.textTertiary }]}>
            {r.time}
          </Text>
        </Pressable>
      </RightClick>
    );
  };
  const none = (text: string) => (
    <Text style={[styles.none, { color: c.textTertiary }]}>{text}</Text>
  );
  const given = (
    <View onLayout={(e) => setWork(Math.ceil(e.nativeEvent.layout.height))}>
      <StopCards
        line={line}
        onLook={(t, device) => {
          props.onClose();
          openHand(t, device);
        }}
      />
      {tasks.open.length +
        tasks.long.length +
        tasks.lined.length +
        tasks.finished.length +
        tasks.done.length ===
        0 &&
        none(`没有派出去的事。告诉${boss.name}要做什么，派出去的会列在这里。`)}
      {tasks.open.map(row)}
      <LongRead list={tasks.long.flatMap((r) => r.thing ?? [])}>
        {tasks.long.map(row)}
      </LongRead>
      {tasks.lined.map((t) => (
        <LinedRow
          key={t.key}
          t={t}
          line={line}
          onOpen={() => {
            props.onClose();
            router.push(thingHref(t.device, t.id));
          }}
        />
      ))}
      {tasks.finished.map(row)}
      {tasks.more.length > 0 && (
        <Fold
          label={`还有 ${tasks.more.length} 件已完成`}
          open={allFinished}
          onPress={() => setAllFinished(!allFinished)}
        />
      )}
      {allFinished && tasks.more.map(row)}
      {tasks.done.length > 0 && (
        <Fold
          label={`刚结束 ${tasks.done.length} 件`}
          mark={<Icon name="check" size={16} color={c.textDone} />}
          open={allDone}
          onPress={() => setAllDone(!allDone)}
        />
      )}
      {allDone && tasks.done.map(row)}
    </View>
  );
  const beside = (
    <>
      {boss.talks.length === 0 &&
        none('想避开别的进展，细聊一件事，就在这里另开一段。')}
      {talks.first.map(talk)}
      {talks.rest.length > 0 && (
        <Fold
          label={allTalks ? '收起更早的' : `更早的 ${talks.rest.length} 段`}
          open={allTalks}
          onPress={() => setAllTalks(!allTalks)}
        />
      )}
      {allTalks && talks.rest.map(talk)}
    </>
  );
  const parts = (
    <>
      <View
        accessibilityLabel="任务"
        style={split && { maxHeight: split.tasks }}
      >
        <Head title="任务" note={tasks.note} />
        {split ? <Scroll>{given}</Scroll> : given}
      </View>
      <View
        accessibilityLabel="单独聊"
        style={[
          styles.talks,
          !!split && styles.shrinks,
          { borderTopColor: c.separator },
        ]}
      >
        <Head
          title="单独聊"
          note={talks.note}
          right={
            <Pressable
              accessibilityRole="button"
              accessibilityLabel="另开一段"
              accessibilityState={{ disabled: props.blocked }}
              disabled={props.blocked}
              hitSlop={6}
              onPress={() => {
                props.onClose();
                props.onTalkAside();
              }}
              style={({ pressed }) => [
                styles.plus,
                { opacity: pressed || props.blocked ? 0.5 : 1 },
              ]}
            >
              <Icon name="plus" size={16} color={c.text} />
              <Text style={[styles.plusText, { color: c.text }]}>另开一段</Text>
            </Pressable>
          }
        />
        {split ? <Scroll bottom={has.bottom}>{beside}</Scroll> : beside}
      </View>
    </>
  );
  // Without room for some of both they scroll as one.
  return split ? (
    <View style={[styles.shrinks, { maxHeight: has.room }]}>{parts}</View>
  ) : (
    <Scroll bottom={has.bottom}>{parts}</Scroll>
  );
}

// Scroll is no higher than what is in it, and reaches to the edges of the sheet.
const Scroll = (props: { bottom?: number; children: React.ReactNode }) => (
  <ScrollView
    bounces={false}
    keyboardShouldPersistTaps="handled"
    style={styles.scroll}
    contentContainerStyle={[
      styles.scrolled,
      { paddingBottom: props.bottom ?? 0 },
    ]}
  >
    {props.children}
  </ScrollView>
);

function Head(props: { title: string; note: string; right?: React.ReactNode }) {
  const c = usePalette();
  return (
    <View style={styles.head}>
      <Text
        accessibilityRole="header"
        style={[styles.title, { color: c.text }]}
      >
        {props.title}
      </Text>
      <Text
        numberOfLines={1}
        style={[styles.small, styles.grow, { color: c.textTertiary }]}
      >
        {props.note}
      </Text>
      {props.right}
    </View>
  );
}

function Fold(props: {
  label: string;
  mark?: React.ReactNode;
  open: boolean;
  onPress(): void;
}) {
  const c = usePalette();
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityState={{ expanded: props.open }}
      onPress={props.onPress}
      style={({ pressed }) => [styles.talk, { opacity: pressed ? 0.5 : 1 }]}
    >
      <View style={styles.mark}>{props.mark}</View>
      <Text style={[styles.small, styles.grow, { color: c.textTertiary }]}>
        {props.label}
      </Text>
      <View style={props.open && styles.turned}>
        <Icon name="chevron" size={16} color={c.textTertiary} />
      </View>
    </Pressable>
  );
}

// LinedRow is something that waits for room: no task does it yet, so there is none to quote.
function LinedRow(props: { t: Thing; line: Line; onOpen(): void }) {
  const c = usePalette();
  const { t, line } = props;
  const online = reachable(t, useTaskStore().deviceOnline);
  const { act, busy, dialog, says, ...last } = useLine(t);
  const { text, bad } = useSays(line.hands)(t);
  const error = online && last.error;
  const wrong = !!error || (bad && !says);
  const words = error || says || (bad || !online ? text : `在排队，${text}`);
  return (
    <View style={[styles.work, { borderBottomColor: c.separator }]}>
      <Pressable
        accessibilityRole="button"
        accessibilityLabel={`${t.title}，${words}`}
        onPress={props.onOpen}
        style={({ pressed }) => [styles.open, { opacity: pressed ? 0.5 : 1 }]}
      >
        <View style={styles.mark}>
          {wrong ? (
            <Icon name="alert" size={16} color={c.textError} />
          ) : (
            <View style={[styles.dash, { borderColor: c.borderStrong }]} />
          )}
        </View>
        <View style={styles.grow}>
          <Text
            numberOfLines={1}
            style={[styles.name, styles.plain, { color: c.textSecondary }]}
          >
            {t.title}
          </Text>
          <Text
            accessibilityRole={error ? 'alert' : undefined}
            style={[
              styles.small,
              { color: wrong ? c.textError : c.textTertiary },
            ]}
          >
            {words}
          </Text>
        </View>
      </Pressable>
      {online && (
        <LineMore t={t} line={line} busy={busy} onAct={(a) => void act(a)} />
      )}
      {dialog}
    </View>
  );
}

function WorkRow(props: {
  row: PanelRow;
  onOpen(): void;
  act(): Promise<string | null>;
  quoted: boolean;
  noQuote: string;
  onQuote(): void;
}) {
  const c = usePalette();
  const { task: t, name, look, bad, act, wait, before = '' } = props.row;
  const waits = useWaited(wait);
  const text = waits ? before + waits : props.row.text;
  // It stays off once it was done, until what comes of it is here.
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const { going, failed } = t.cut_off ?? {};
  // How it goes on with what was cut off changes no time of the task.
  useEffect(() => setError(''), [going, failed]);
  // Two taps can come before the button is drawn as off.
  const at = useRef(false);
  const run = async () => {
    if (at.current) return;
    at.current = true;
    setBusy(true);
    setError('');
    const why = await props.act();
    // It may fail to go on in the very same way, with nothing to tell; asked twice, it still goes on once.
    if (why === null && !isCut(t)) return;
    at.current = false;
    setError(why ?? '');
    setBusy(false);
  };
  const dim = ['away', 'done', 'still', 'finished', 'ended'].includes(look);
  return (
    <View style={[styles.work, { borderBottomColor: c.separator }]}>
      <Pressable
        accessibilityRole="button"
        accessibilityLabel={`${name}，${error || text}`}
        onPress={props.onOpen}
        style={({ pressed }) => [styles.open, { opacity: pressed ? 0.5 : 1 }]}
      >
        <View style={styles.mark}>
          <LookMark look={look} />
        </View>
        <View style={styles.grow}>
          <Text
            numberOfLines={1}
            style={[
              styles.name,
              dim && styles.plain,
              {
                color:
                  look === 'ended'
                    ? c.textTertiary
                    : dim
                      ? c.textSecondary
                      : c.text,
              },
            ]}
          >
            {name}
          </Text>
          <Text
            numberOfLines={2}
            accessibilityRole={error ? 'alert' : undefined}
            style={[
              styles.small,
              { color: bad || error ? c.textError : c.textTertiary },
            ]}
          >
            {error || text}
          </Text>
        </View>
      </Pressable>
      {act?.does !== 'takeBack' && (
        <Pressable
          accessibilityRole="button"
          accessibilityLabel={`引用：${name}`}
          accessibilityHint={props.noQuote || undefined}
          accessibilityState={{
            selected: props.quoted,
            disabled: !!props.noQuote,
          }}
          disabled={!!props.noQuote}
          onPress={props.onQuote}
          style={({ pressed }) => [
            styles.quote,
            props.quoted && { backgroundColor: c.cta },
            { opacity: pressed || props.noQuote ? 0.5 : 1 },
          ]}
        >
          <Icon
            name="quote"
            size={18}
            color={props.quoted ? c.ctaText : c.textTertiary}
          />
        </Pressable>
      )}
      <View style={styles.end}>
        {act ? (
          <Small
            label={act.label}
            hint={name}
            undo={act.does === 'undo'}
            disabled={busy}
            onPress={act.does === 'open' ? props.onOpen : () => void run()}
          />
        ) : (
          <Icon name="chevron" size={16} color={c.textTertiary} />
        )}
      </View>
    </View>
  );
}

export function LookMark({ look }: { look: Look }) {
  const c = usePalette();
  switch (look) {
    case 'asks':
      return <AwaitingDot />;
    case 'goes':
      return <Spinner />;
    case 'waits':
      return <WaitMark />;
    case 'finished':
      return <Icon name="check-ring" size={16} color={c.textTertiary} />;
    case 'ended':
      return <Icon name="check" size={16} color={c.textTertiary} />;
    case 'done':
      return <Icon name="check" size={16} color={c.textDone} />;
    case 'still':
      return <Icon name="square" size={14} color={c.textTertiary} />;
    case 'away':
      return <Icon name="wifi-off" size={16} color={c.textTertiary} />;
    default:
      return (
        <Icon
          name="alert"
          size={16}
          color={look === 'bad' ? c.textError : c.textTertiary}
        />
      );
  }
}

// How high a head, a piece of work and a talk are at least.
const HEAD = 48;
const WORK = 60;
const TALK = 46;

const styles = StyleSheet.create({
  call: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 6,
    minHeight: 36,
    paddingHorizontal: space.md,
    borderRadius: radius.control,
  },
  callText: { fontSize: 14, lineHeight: 20, fontWeight: '600' },
  head: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.sm,
    minHeight: HEAD,
  },
  title: { fontSize: 17, lineHeight: 24, fontWeight: '700' },
  small: { fontSize: 13, lineHeight: 18 },
  grow: { flex: 1, minWidth: 0 },
  none: { fontSize: 14, lineHeight: 21, paddingBottom: space.lg },
  work: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.sm,
    borderBottomWidth: StyleSheet.hairlineWidth,
  },
  open: {
    flex: 1,
    minWidth: 0,
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.md,
    minHeight: WORK,
    paddingVertical: space.sm,
  },
  dash: {
    width: 13,
    height: 13,
    borderWidth: 1.5,
    borderStyle: 'dashed',
    borderRadius: 7,
  },
  mark: { width: 18, alignItems: 'center' },
  quote: {
    width: 44,
    height: 44,
    alignItems: 'center',
    justifyContent: 'center',
    borderRadius: radius.control,
  },
  // One column for what there is to do, so that the one for quoting is straight.
  end: { minWidth: 72, alignItems: 'flex-end' },
  name: { fontSize: 15, lineHeight: 21, fontWeight: '600' },
  plain: { fontWeight: '400' },
  shrinks: { flexShrink: 1 },
  scroll: { flexGrow: 0, flexShrink: 1, marginHorizontal: -20 },
  scrolled: { paddingHorizontal: 20 },
  talks: {
    marginTop: space.xs,
    borderTopWidth: StyleSheet.hairlineWidth,
  },
  plus: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 6,
    minHeight: 44,
  },
  plusText: { fontSize: 15, lineHeight: 21, fontWeight: '600' },
  talk: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.md,
    minHeight: TALK,
  },
  talkText: { flex: 1, fontSize: 15, lineHeight: 21 },
  strong: { fontWeight: '600' },
  turned: { transform: [{ rotate: '90deg' }] },
});
