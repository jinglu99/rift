import {
  askedText,
  askNote,
  changeFor,
  hasMoved,
  passedOver,
  settledText,
  type Thing,
} from '@shared/board';
import { reachable } from '@shared/boardaway';
import { routes } from '@shared/routes';
import { taskOf } from '@shared/state';
import type { Event, Todo, TodoAnswer } from '@shared/types';
import { router } from 'expo-router';
import { useLayoutEffect, useRef, useState } from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';

import { AwaitingDot } from '@/components/awaiting-dot';
import { useBoardActs } from '@/components/board-parts';
import { Button } from '@/components/button';
import { DockError, dockStyles } from '@/components/dock';
import { Icon } from '@/components/icon';
import { Spinner } from '@/components/spinner';
import { TextButton } from '@/components/text-button';
import { Markdown } from '@/markdown/markdown';
import { taskHref } from '@/rift/routes';
import { useTaskStore } from '@/rift/tasks';
import { useAsk } from '@/rift/use-ask';
import { colors, radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// A tap this soon after the words changed was meant for what stood there before.
const MOMENT = 800;

// Asks are what a boss wants the user's yes for, at the end of its conversation: the same things as on the board
// (decision 0221). They do not keep the user from going on talking.
export function Asks({
  list,
  events,
  onQuote,
  onPlace,
}: {
  list: Thing[];
  events: Event[];
  // Has the message being written say it is about this one, which approves nothing.
  onQuote?(t: Thing): void;
  // Told of where they are, and of where each one is from there, by its key.
  onPlace?(y: number, key?: string): void;
}) {
  const c = usePalette();
  const [flipped, setFlipped] = useState<Record<string, boolean>>({});
  if (list.length === 0) return null;
  const waiting = list.filter((t) => t.wait === 'major');
  const first = waiting.find((t) => !passedOver(t, events));
  return (
    <View
      accessibilityLabel="等你批准"
      onLayout={(e) => onPlace?.(e.nativeEvent.layout.y)}
      style={styles.asks}
    >
      {waiting.length > 1 && (
        <Text style={[styles.small, { color: c.textTertiary }]}>
          有 {waiting.length} 件事等你批准，互不影响
        </Text>
      )}
      {list.map((t) => {
        const open = flipped[t.key] ?? t === first;
        return t.wait === 'major' ? (
          <AskCard
            key={t.key}
            t={t}
            open={open}
            onFlip={() => setFlipped((f) => ({ ...f, [t.key]: !open }))}
            onQuote={onQuote && (() => onQuote(t))}
            onPlace={(y) => onPlace?.(y, t.key)}
          />
        ) : (
          <View
            key={t.key}
            style={[styles.answered, { backgroundColor: c.fill }]}
          >
            <Spinner size={16} />
            <View style={styles.grow}>
              <Text style={[styles.title, { color: c.text }]}>{t.title}</Text>
              <Text style={[styles.small, { color: c.textTertiary }]}>
                {t.state === 'next' || t.state === 'doing'
                  ? '你批准了，正在安排开工…'
                  : '你没有批准，正在告诉它…'}
              </Text>
            </View>
          </View>
        );
      })}
    </View>
  );
}

function AskCard(props: {
  t: Thing;
  open: boolean;
  onFlip(): void;
  onQuote?(): void;
  onPlace(y: number): void;
}) {
  const { t, open } = props;
  const c = usePalette();
  const ask = useAsk();
  const { deviceName, deviceOnline, putTodo } = useTaskStore();
  const { act, dialog } = useBoardActs();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [whole, setWhole] = useState(false);
  const words = askedText(t);
  const [read, setRead] = useState(words);
  const [changed, setChanged] = useState(false);
  const since = useRef(0);
  if (read !== words) {
    setRead(words);
    if (hasMoved(read, words)) setChanged(true);
    setError('');
  }
  useLayoutEffect(() => {
    if (changed) since.current = Date.now();
  }, [changed, words]);
  const fresh = () => Date.now() - since.current < MOMENT;
  const online = reachable(t, deviceOnline);
  const approve = async () => {
    const req = changeFor(t, 'approve');
    if (busy || !req || fresh()) return;
    setBusy(true);
    setError('');
    const r = await ask<Todo>(routes.changeTodo(t.device, t.id, req));
    setBusy(false);
    if (r.ok) putTodo(t.device, r.data);
    else setError(r.error);
  };
  const brief = t.ask?.start?.request.text;
  const label = [styles.label, { color: c.textSecondary }];
  return (
    <View
      testID={`ask ${t.id}`}
      onLayout={(e) => props.onPlace(e.nativeEvent.layout.y)}
      style={[
        styles.card,
        { backgroundColor: c.surface, borderColor: colors.status.awaiting },
      ]}
    >
      <Pressable
        accessibilityRole="button"
        accessibilityState={{ expanded: open }}
        accessibilityLabel={t.title}
        onPress={props.onFlip}
        style={styles.head}
      >
        <View style={styles.mark}>
          <AwaitingDot />
        </View>
        <View style={styles.grow}>
          <Text style={[styles.title, { color: c.text }]}>{t.title}</Text>
          <Text style={[styles.small, { color: c.textTertiary }]}>
            {!online
              ? '设备离线，重新上线后才能处理'
              : open
                ? [
                    askNote(t),
                    t.ask?.device_id && `在「${deviceName(t.device)}」上`,
                  ]
                    .filter(Boolean)
                    .join(' · ')
                : '等你批准'}
          </Text>
        </View>
        <View style={[styles.mark, open && styles.turned]}>
          <Icon name="chevron" size={16} color={c.textTertiary} />
        </View>
      </Pressable>
      {open && (
        <>
          {changed && (
            <Text style={[styles.small, { color: c.textAttention }]}>
              内容刚改过，看一下最新的再决定
            </Text>
          )}
          {!!t.text && <Markdown text={t.text} />}
          <View style={[styles.part, { backgroundColor: c.fill }]}>
            <Text style={label}>为什么要你批准</Text>
            <Markdown text={t.major ?? ''} />
          </View>
          {!!t.why && (
            <View>
              <Text style={label}>为什么要做</Text>
              <Markdown text={t.why} />
            </View>
          )}
          {!!brief && (
            <View style={styles.brief}>
              <TextButton
                label={whole ? '收起' : '看交给 Agent 的完整要求'}
                quiet
                onPress={() => setWhole(!whole)}
              />
              {whole && (
                <View
                  style={[styles.part, styles.whole, { backgroundColor: c.bg }]}
                >
                  <Markdown text={brief} />
                </View>
              )}
            </View>
          )}
          <DockError>{error}</DockError>
          <View style={dockStyles.pair}>
            <Button
              label="不批准"
              disabled={busy || !online}
              onPress={() => !fresh() && act(t, 'later')}
              style={dockStyles.less}
            />
            <Button
              label="批准"
              primary
              disabled={busy || !online}
              onPress={() => void approve()}
              style={dockStyles.more}
            />
          </View>
          {props.onQuote && (
            <TextButton
              label="引用它，接着讨论"
              quiet
              onPress={props.onQuote}
            />
          )}
        </>
      )}
      {dialog}
    </View>
  );
}

// Answered is what became of such a thing, where the user said it.
export function Answered(props: { answer: TodoAnswer; device: string }) {
  const { answer: a } = props;
  const c = usePalette();
  const { state } = useTaskStore();
  const there = a.task_id
    ? taskOf(state.tasks, a.device_id || props.device, a.task_id)
    : undefined;
  const { text, bad } = settledText(a);
  return (
    <Pressable
      accessibilityRole="button"
      disabled={!there}
      onPress={() => there && router.push(taskHref(there.device, there.id))}
      style={[styles.answered, { backgroundColor: c.fill }]}
    >
      <View style={styles.mark}>
        <Icon
          name={bad ? 'alert' : a.said === 'yes' ? 'check' : 'close'}
          size={16}
          color={bad ? c.textAttention : c.textSecondary}
        />
      </View>
      <View style={styles.grow}>
        <Text style={[styles.title, { color: c.text }]}>{a.title}</Text>
        <Text style={[styles.small, { color: c.textTertiary }]}>
          {text}
          {there && <Text style={{ color: c.textSecondary }}> · 过去看</Text>}
        </Text>
      </View>
    </Pressable>
  );
}

const styles = StyleSheet.create({
  asks: { gap: space.md },
  card: {
    gap: space.md,
    padding: space.lg,
    borderWidth: 1,
    borderRadius: radius.container,
  },
  head: { flexDirection: 'row', alignItems: 'flex-start', gap: space.sm },
  mark: { height: 22, justifyContent: 'center' },
  turned: { transform: [{ rotate: '90deg' }] },
  grow: { flex: 1 },
  title: { fontSize: 16, lineHeight: 22, fontWeight: '600' },
  small: { fontSize: 13, lineHeight: 19 },
  label: { fontSize: 13, lineHeight: 20, fontWeight: '600' },
  part: {
    gap: 2,
    paddingVertical: 10,
    paddingHorizontal: space.md,
    borderRadius: radius.control,
  },
  // The words of the button line up with the rest.
  brief: { alignItems: 'flex-start', gap: space.xs, marginLeft: -space.md },
  whole: { alignSelf: 'stretch', marginLeft: space.md },
  answered: {
    flexDirection: 'row',
    alignItems: 'flex-start',
    gap: space.sm,
    padding: space.md,
    borderRadius: radius.control,
  },
});
