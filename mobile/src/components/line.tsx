import type { Thing } from '@shared/board';
import { reachable } from '@shared/boardaway';
import {
  type Extra,
  type Hands,
  type LineAct,
  lineActs,
  lineAway,
  lineSteps,
  stopsOf,
  stopText,
  waitsAs,
} from '@shared/line';
import { routes } from '@shared/routes';
import type { HandTask, Todo } from '@shared/types';
import { taskOf } from '@shared/state';
import { router } from 'expo-router';
import { type ReactNode, useRef, useState } from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';

import { useBoardActs } from '@/components/board-parts';
import { Button } from '@/components/button';
import { Icon } from '@/components/icon';
import { Sheet, SheetItem } from '@/components/sheet';
import { Spinner } from '@/components/spinner';
import { useWaited, useWaits, WaitMark } from '@/components/waits';
import { Markdown } from '@/markdown/markdown';
import { taskHref, thingHref } from '@/rift/routes';
import { useTaskStore } from '@/rift/tasks';
import { useAsk } from '@/rift/use-ask';
import { useNow } from '@/rift/use-now';
import { radius, shadow, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// What waits for room to begin, and the notice that none of it does (decision 0270).

// Line is what there is to know about all that waits: what is shown of it, in order, and how much is at work.
export type Line = { lined: Thing[]; hands: Hands[] };

// useLine does what the user picks for something in the line; says is what to show of it instead of where it stands.
export function useLine(t: Thing | undefined) {
  const ask = useAsk();
  const { putTodo } = useTaskStore();
  const { act: open, dialog } = useBoardActs();
  const [busy, setBusy] = useState<LineAct | null>(null);
  const [error, setError] = useState('');
  // Two taps can come before the button is drawn as off.
  const at = useRef(false);
  const act = async (a: LineAct) => {
    setError('');
    if (!t || t.off || at.current) return;
    if (a === 'later') return open(t, 'later');
    at.current = true;
    setBusy(a);
    const r = await ask<Todo>(
      a === 'start'
        ? routes.startTodo(t.device, t.id, t.version)
        : routes.moveTodo(t.device, t.id, { version: t.version, move: a }),
    );
    at.current = false;
    setBusy(null);
    if (r.ok) putTodo(t.device, r.data);
    else setError(r.error);
  };
  return {
    act,
    busy: !!busy,
    error,
    dialog,
    says: busy === 'start' ? '正在开始…' : '',
  };
}

// useSays is what stands below the title of something in the line, and whether something is wrong with it.
export function useSays(hands: Hands[]) {
  const { deviceName, deviceOnline } = useTaskStore();
  return (t: Thing): { text: string; bad: boolean } =>
    reachable(t, deviceOnline)
      ? { text: waitsAs(t, hands), bad: !!t.queue?.stuck }
      : { text: lineAway(deviceName(t.device)), bad: false };
}

// LineMore is the button beside something in the line with what there is to do about it.
export function LineMore(props: {
  t: Thing;
  line: Line;
  busy: boolean;
  onAct(a: LineAct): void;
}) {
  const c = usePalette();
  const { t, line } = props;
  const [open, setOpen] = useState(false);
  const { text, bad } = useSays(line.hands)(t);
  return (
    <>
      <Pressable
        accessibilityRole="button"
        accessibilityLabel={`更多：${t.title}`}
        accessibilityState={{ disabled: props.busy }}
        disabled={props.busy}
        onPress={() => setOpen(true)}
        style={({ pressed }) => [styles.more, { opacity: pressed ? 0.5 : 1 }]}
      >
        <Icon name="more" size={20} color={c.textTertiary} />
      </Pressable>
      {open && (
        <Sheet label={t.title} title={t.title} onClose={() => setOpen(false)}>
          <Text style={[styles.under, { color: c.textTertiary }]}>
            {bad ? text : `在排队，${text}`}
          </Text>
          {lineActs(t, line.lined, line.hands).map((a) => (
            <SheetItem
              key={a.act}
              label={a.label}
              icon={a.icon}
              note={a.note}
              onPress={() => {
                setOpen(false);
                props.onAct(a.act);
              }}
            />
          ))}
        </Sheet>
      )}
    </>
  );
}

// Slim is a small card: nothing is asked of the user about what is on it.
function Slim(props: {
  title: string;
  mark: ReactNode;
  says: string;
  bad?: boolean;
  alert?: boolean;
  onOpen?(): void;
  children?: ReactNode;
}) {
  const c = usePalette();
  return (
    <View
      style={[
        styles.slim,
        { backgroundColor: c.code, borderColor: c.separator },
      ]}
    >
      <Pressable
        accessibilityRole="button"
        accessibilityLabel={`${props.title}，${props.says}`}
        disabled={!props.onOpen}
        onPress={props.onOpen}
        style={styles.open}
      >
        <Text style={[styles.title, { color: c.text }]}>{props.title}</Text>
        <View style={styles.line}>
          <View style={styles.mark}>{props.mark}</View>
          <Text
            accessibilityRole={props.alert ? 'alert' : undefined}
            style={[
              styles.note,
              styles.grow,
              { color: props.bad ? c.textError : c.textSecondary },
            ]}
          >
            {props.says}
          </Text>
        </View>
      </Pressable>
      {props.children}
    </View>
  );
}

// LinedCard is something in the line among the cards.
export function LinedCard({ t, line }: { t: Thing; line: Line }) {
  const c = usePalette();
  const online = reachable(t, useTaskStore().deviceOnline);
  const { act, busy, dialog, says, ...last } = useLine(t);
  const { text, bad } = useSays(line.hands)(t);
  // Why it could not be changed is old news once its device is away.
  const error = online && last.error;
  const wrong = !!error || (bad && !says);
  return (
    <Slim
      title={t.title}
      says={error || says || text}
      bad={wrong}
      alert={!!error}
      onOpen={() => router.push(thingHref(t.device, t.id))}
      mark={
        wrong ? (
          <Icon name="alert" size={14} color={c.textError} />
        ) : online && !says ? (
          <Text style={[styles.n, { color: c.textTertiary }]}>
            {(t.queue?.ahead ?? 0) + 1}
          </Text>
        ) : (
          <View style={[styles.dash, { borderColor: c.borderStrong }]} />
        )
      }
    >
      {online && (
        <LineMore t={t} line={line} busy={busy} onAct={(a) => void act(a)} />
      )}
      {dialog}
    </Slim>
  );
}

// useOpenHand leads to a task that is at work, wherever it is.
export function useOpenHand() {
  const { state } = useTaskStore();
  return (t: HandTask, device: string) => {
    const at = t.device_id || device;
    const there = taskOf(state.tasks, at, t.task_id);
    router.push(taskHref(there?.device ?? at, t.task_id, 'asked'));
  };
}

// ExtraCard is a task that takes a place and has nothing on the board, such as one that merges.
export function ExtraCard({ x }: { x: Extra }) {
  const open = useOpenHand();
  const wait = useWaits().hand(x);
  const waits = useWaited(wait);
  return (
    <Slim
      title={x.title}
      says={waits ? [x.where, waits].filter(Boolean).join('，') : x.note}
      mark={wait ? <WaitMark size={13} /> : <Spinner size={13} />}
      onOpen={() => open(x, x.device)}
    />
  );
}

// LineSteps is where something in the line stands, on its own page; says goes before that.
export function LineSteps(props: { t: Thing; line: Line; says: string }) {
  const c = usePalette();
  const { t, line } = props;
  const now = useNow();
  const { deviceName, deviceOnline } = useTaskStore();
  const online = reachable(t, deviceOnline);
  const s = lineSteps(t, line.lined, line.hands, now);
  const dash = <View style={[styles.dash, { borderColor: c.borderStrong }]} />;
  const step = (mark: ReactNode, text: string, color: string) => (
    <View style={styles.step}>
      <View style={styles.stepMark}>{mark}</View>
      <Text style={[styles.stepText, styles.grow, { color }]}>{text}</Text>
    </View>
  );
  const next = online ? s.next : lineAway(deviceName(t.device));
  return (
    <>
      <View
        accessibilityLabel="进展"
        style={[styles.steps, { backgroundColor: c.code }]}
      >
        {step(
          <Icon name="check" size={14} color={c.textDone} />,
          s.sent,
          c.textTertiary,
        )}
        {step(
          s.bad ? <Icon name="alert" size={14} color={c.textError} /> : dash,
          props.says || s.at,
          s.bad && !props.says ? c.textError : c.text,
        )}
        {next !== '' && step(dash, next, c.textTertiary)}
      </View>
      <Asked t={t} who={s.who} />
    </>
  );
}

// Asked is all that a boss wrote of what is to be done; it is kept while that waits, and after it was taken out.
export function Asked({ t, who }: { t: Thing; who: string }) {
  const c = usePalette();
  const [open, setOpen] = useState(false);
  const text = t.queue?.start.request.text;
  if (!text) return null;
  return (
    <>
      <Pressable
        accessibilityRole="button"
        accessibilityState={{ expanded: open }}
        onPress={() => setOpen(!open)}
        style={styles.fold}
      >
        <View style={open && styles.turned}>
          <Icon name="chevron" size={14} color={c.textSecondary} />
        </View>
        <Text style={[styles.foldText, { color: c.textSecondary }]}>
          {who}写的完整要求
        </Text>
      </Pressable>
      {open && <Markdown text={text} />}
    </>
  );
}

// StopCards says above all else why nothing begins by itself, with the way to have it go on.
export function StopCards(props: {
  line: Line;
  // Leads to a task that broke down.
  onLook(t: HandTask, device: string): void;
}) {
  const ask = useAsk();
  const now = useNow();
  const { line } = props;
  return line.hands.flatMap((h) =>
    stopsOf(h).map((s) => {
      const [broke] = s.tasks ?? [];
      return (
        <StopCard
          key={`${h.device} ${h.category_id} ${s.why} ${s.at ?? ''}`}
          {...stopText(s, h, line.lined, now)}
          own={s.why === 'user'}
          go={async () => {
            const r = await ask(routes.setQueue(h.device, h.category_id, true));
            return r.ok ? '' : r.error;
          }}
          onLook={broke && (() => props.onLook(broke, h.device))}
        />
      );
    }),
  );
}

function StopCard(props: {
  title: string;
  text: string;
  // The user did it themselves.
  own: boolean;
  // Resolves with why it did not work, or ''.
  go(): Promise<string>;
  onLook?(): void;
}) {
  const c = usePalette();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  return (
    <View
      accessibilityLabel={props.title}
      style={[
        styles.stop,
        {
          backgroundColor: c.surface,
          borderColor: c.ring,
          boxShadow: shadow.token,
        },
      ]}
    >
      <View style={styles.stopHead}>
        <View style={styles.stopMark}>
          <Icon
            name={props.own ? 'square' : 'alert'}
            size={18}
            color={props.own ? c.textTertiary : c.textError}
          />
        </View>
        <View style={styles.grow}>
          <Text style={[styles.stopTitle, { color: c.text }]}>
            {props.title}
          </Text>
          <Text style={[styles.stopText, { color: c.textSecondary }]}>
            {props.text}
          </Text>
          {error !== '' && (
            <Text
              accessibilityRole="alert"
              style={[styles.stopText, { color: c.textError }]}
            >
              {error}
            </Text>
          )}
        </View>
      </View>
      <View style={styles.acts}>
        {props.onLook && (
          <Button
            label="去看看"
            primary
            onPress={props.onLook}
            style={styles.act}
          />
        )}
        <Button
          label="接着开始"
          primary={!props.onLook}
          disabled={busy}
          onPress={() => {
            setBusy(true);
            void props.go().then((e) => {
              setError(e);
              setBusy(false);
            });
          }}
          style={styles.act}
        />
      </View>
    </View>
  );
}

const styles = StyleSheet.create({
  grow: { flex: 1, minWidth: 0 },
  more: {
    width: 44,
    height: 44,
    alignItems: 'center',
    justifyContent: 'center',
  },
  under: { fontSize: 14, lineHeight: 20, paddingBottom: space.sm },
  slim: {
    flexDirection: 'row',
    alignItems: 'center',
    marginBottom: space.sm,
    paddingRight: 6,
    paddingLeft: space.lg,
    borderWidth: StyleSheet.hairlineWidth,
    borderRadius: 16,
  },
  open: { flex: 1, minWidth: 0, gap: 3, paddingVertical: space.md },
  title: { fontSize: 16, lineHeight: 23, fontWeight: '500' },
  line: { flexDirection: 'row', gap: 6 },
  mark: {
    minWidth: 14,
    minHeight: 19,
    justifyContent: 'center',
    alignSelf: 'flex-start',
  },
  note: { fontSize: 13, lineHeight: 19 },
  n: { fontSize: 13, lineHeight: 19, fontWeight: '600' },
  dash: {
    width: 13,
    height: 13,
    borderWidth: 1.5,
    borderStyle: 'dashed',
    borderRadius: 7,
  },
  steps: { gap: 6, padding: 14, borderRadius: radius.control },
  step: { flexDirection: 'row', gap: 10 },
  stepMark: {
    width: 16,
    height: 22,
    alignItems: 'center',
    justifyContent: 'center',
  },
  stepText: { fontSize: 15, lineHeight: 22 },
  fold: { flexDirection: 'row', alignItems: 'center', gap: 6, minHeight: 44 },
  foldText: { fontSize: 15, lineHeight: 22, fontWeight: '500' },
  turned: { transform: [{ rotate: '90deg' }] },
  stop: {
    gap: 10,
    marginTop: space.md,
    marginBottom: space.xs,
    paddingHorizontal: space.lg,
    paddingVertical: 14,
    borderWidth: 3,
    borderRadius: 20,
  },
  stopHead: { flexDirection: 'row', gap: space.md },
  stopMark: { height: 23, justifyContent: 'center' },
  stopTitle: { fontSize: 16, lineHeight: 23, fontWeight: '600' },
  stopText: { fontSize: 14, lineHeight: 21 },
  acts: { flexDirection: 'row', gap: space.sm },
  act: { flex: 1, minHeight: 44 },
});
