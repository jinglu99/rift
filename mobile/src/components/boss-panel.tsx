import { changeFor, GO_ON } from '@shared/board';
import type { Boss } from '@shared/bosses';
import {
  bossPanelName,
  type Look,
  panelCall,
  type PanelRow,
  panelRow,
  panelTalks,
  panelTasks,
  type TalkRow,
} from '@shared/bosspanel';
import type { BossRow } from '@shared/bosswork';
import { workAt, workQuote } from '@shared/workquote';
import { isCut } from '@shared/cutoff';
import { routes } from '@shared/routes';
import { isUnseen, unreadOf } from '@shared/seen';
import type { DeviceTask } from '@shared/state';
import type { Todo } from '@shared/types';
import { router } from 'expo-router';
import { useEffect, useState } from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';

import { AwaitingDot } from '@/components/awaiting-dot';
import { Small, useGoOn } from '@/components/cut-off';
import { Icon } from '@/components/icon';
import { RightClick } from '@/components/input-view';
import { Sheet } from '@/components/sheet';
import { Spinner } from '@/components/spinner';
import { useTaskMenu } from '@/components/task-menu';
import { UnreadCount } from '@/components/unread-count';
import { UnseenDot } from '@/components/unseen-dot';
import { taskHref } from '@/rift/routes';
import { useTaskStore } from '@/rift/tasks';
import { useAsk } from '@/rift/use-ask';
import { useQuotes } from '@/rift/use-quoting';
import { useWork } from '@/rift/use-work';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// useBossPanel is what there is to show about a boss beside its conversation, by the rules all clients share (decision
// 0228).
function useBossPanel(boss: Boss) {
  const store = useTaskStore();
  const { deviceOnline: online, me, seen } = store;
  const { work, facts } = useWork(boss)!;
  const { now } = facts;
  const talks = panelTalks(boss, {
    online,
    unseen: (t) => isUnseen(t, me, seen),
    now,
  });
  return { store, facts, work, talks };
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

function BossPanel(
  props: Parameters<typeof BossPanelButton>[0] & { onClose(): void },
) {
  const c = usePalette();
  const { boss } = props;
  const { store, facts, work, talks } = useBossPanel(boss);
  const { putTodo, send } = store;
  const { seen } = store;
  const ask = useAsk();
  const goOn = useGoOn();
  const quoting = useQuotes(props.here.key);
  const openMenu = useTaskMenu();
  const [allFinished, setAllFinished] = useState(false);
  const [allDone, setAllDone] = useState(false);
  const [allTalks, setAllTalks] = useState(false);
  const tasks = panelTasks(work);
  const go = (t: DeviceTask, at?: 'asked') => {
    props.onClose();
    router.push(taskHref(t.device, t.id, at));
  };
  // Each resolves with why it was not done, or null.
  const settle = async ({ thing }: BossRow) => {
    const req = thing && changeFor(thing, 'done');
    if (!req) return null;
    const r = await ask<Todo>(routes.changeTodo(thing.device, thing.id, req));
    if (r.ok) putTodo(thing.device, r.data);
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
    return (
      <WorkRow
        // What was asked of it is over once it has changed.
        key={`${r.task.key} ${r.task.updated_at} ${r.thing?.version ?? ''}`}
        row={p}
        onOpen={() => go(r.task, 'asked')}
        act={() => (p.act?.does === 'settle' ? settle(r) : goOnWith(r.task))}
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
  return (
    <Sheet label={bossPanelName} onClose={props.onClose}>
      <View accessibilityLabel="任务">
        <Head title="任务" note={tasks.note} />
        {tasks.open.length + tasks.finished.length + tasks.done.length === 0 &&
          none(
            `没有派出去的事。告诉${boss.name}要做什么，派出去的会列在这里。`,
          )}
        {tasks.open.map(row)}
        {tasks.finished.length > 0 && (
          <Fold
            label={`${tasks.finished.length} 件已完成`}
            mark={<Icon name="check-ring" size={16} color={c.textTertiary} />}
            open={allFinished}
            onPress={() => setAllFinished(!allFinished)}
          />
        )}
        {allFinished && tasks.finished.map(row)}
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
      <View
        accessibilityLabel="单独聊"
        style={[styles.talks, { borderTopColor: c.separator }]}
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
      </View>
    </Sheet>
  );
}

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

function WorkRow(props: {
  row: PanelRow;
  onOpen(): void;
  act(): Promise<string | null>;
  quoted: boolean;
  noQuote: string;
  onQuote(): void;
}) {
  const c = usePalette();
  const { task: t, name, look, text, bad, act } = props.row;
  // It stays off once it was done, until what comes of it is here.
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const { going, failed } = t.cut_off ?? {};
  // How it goes on with what was cut off changes no time of the task.
  useEffect(() => setError(''), [going, failed]);
  const run = async () => {
    setBusy(true);
    setError('');
    const why = await props.act();
    // It may fail to go on in the very same way, with nothing to tell; asked twice, it still goes on once.
    if (why === null && !isCut(t)) return;
    setError(why ?? '');
    setBusy(false);
  };
  const dim = ['away', 'done', 'still', 'finished'].includes(look);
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
              { color: dim ? c.textSecondary : c.text },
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
      <View style={styles.end}>
        {act ? (
          <Small
            label={act.label}
            hint={name}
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
    case 'finished':
      return <Icon name="check-ring" size={16} color={c.textTertiary} />;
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
    minHeight: 48,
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
    minHeight: 60,
    paddingVertical: space.sm,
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
    minHeight: 46,
  },
  talkText: { flex: 1, fontSize: 15, lineHeight: 21 },
  strong: { fontWeight: '600' },
  turned: { transform: [{ rotate: '90deg' }] },
});
