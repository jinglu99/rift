import { changeFor, type Thing } from '@shared/board';
import type { Quote } from '@shared/quote';
import { routes } from '@shared/routes';
import {
  notTakenBack,
  TAKE_BACK,
  takenHead,
  takenHow,
  takenNow,
  theWords,
  wordsQuote,
} from '@shared/settled';
import { taskOf } from '@shared/state';
import type { SettledNote, Todo } from '@shared/types';
import { missing } from '@shared/outofsight';
import { router } from 'expo-router';
import { useRef, useState } from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';

import { Icon } from '@/components/icon';
import { taskHref, thingHref } from '@/rift/routes';
import { useTaskStore } from '@/rift/tasks';
import { useAsk } from '@/rift/use-ask';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// Took is what a boss took off the board by the user's words, below what it said in that turn: which things, by which
// words and where they went, each to be taken back (decision 0271).
export function Took(props: {
  notes: SettledNote[];
  device: string;
  taskId: string;
  onOpen?(q: Quote): void;
}) {
  const c = usePalette();
  const { notes, onOpen } = props;
  return (
    <View
      accessibilityLabel={takenHead(notes.length)}
      style={[styles.took, { backgroundColor: c.fill }]}
    >
      <View style={styles.head}>
        <Icon name="check" size={16} color={c.textSecondary} />
        <Text style={[styles.title, { color: c.text }]}>
          {takenHead(notes.length)}
        </Text>
      </View>
      {notes.map((n, i) => (
        <TookRow
          key={n.id}
          n={n}
          first={i === 0}
          device={props.device}
          onWords={onOpen && (() => onOpen(wordsQuote(n.words, props.taskId)))}
        />
      ))}
    </View>
  );
}

function TookRow(props: {
  n: SettledNote;
  first: boolean;
  device: string;
  onWords?(): void;
}) {
  const c = usePalette();
  const ask = useAsk();
  const { n } = props;
  const { boards, deviceOnline, putTodo } = useTaskStore();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  // Two taps can come before the button is drawn as off.
  const at = useRef(false);
  const { thing, state, back } = takenNow(n, {
    boards,
    device: props.device,
    online: deviceOnline,
  });
  const takeBack = async () => {
    const req = thing && changeFor(thing, 'next');
    if (!req || at.current) return;
    at.current = true;
    setBusy(true);
    const r = await ask<Todo>(routes.changeTodo(thing.device, thing.id, req));
    if (r.ok) putTodo(thing.device, r.data);
    setError(r.ok ? '' : notTakenBack(r.error));
    setBusy(false);
    at.current = false;
  };
  return (
    <View
      style={[
        styles.row,
        !props.first && {
          borderTopWidth: StyleSheet.hairlineWidth,
          borderTopColor: c.separator,
        },
      ]}
    >
      <View style={styles.grow}>
        <Pressable
          accessibilityRole="button"
          disabled={!thing}
          onPress={() =>
            thing && router.push(thingHref(thing.device, thing.id))
          }
        >
          <Text style={[styles.name, { color: c.text }]}>
            {thing?.title || n.title}
          </Text>
        </Pressable>
        <Words
          text={`你说“${n.words.text}”`}
          onPress={props.onWords}
          title={n.title}
        />
        <Text style={[styles.small, { color: c.textSecondary }]}>
          {back ? `放到「${state}」` : state}
        </Text>
        {error !== '' && (
          <Text
            accessibilityRole="alert"
            style={[styles.small, { color: c.textError }]}
          >
            {error}
          </Text>
        )}
      </View>
      {back && (
        <Pressable
          accessibilityRole="button"
          accessibilityLabel={`${TAKE_BACK}：${n.title}`}
          accessibilityState={{ disabled: busy }}
          disabled={busy}
          onPress={() => void takeBack()}
          style={({ pressed }) => [
            styles.back,
            {
              backgroundColor: c.surface,
              opacity: busy ? 0.5 : pressed ? 0.7 : 1,
            },
          ]}
        >
          <Text style={[styles.backText, { color: c.text }]}>{TAKE_BACK}</Text>
        </Pressable>
      )}
    </View>
  );
}

// Words says something with the way to what the user wrote then beside it.
function Words(props: { text: string; title: string; onPress?(): void }) {
  const c = usePalette();
  return (
    <View style={styles.words}>
      <Text style={[styles.small, styles.shrinks, { color: c.textSecondary }]}>
        {props.text}
      </Text>
      {props.onPress && (
        <Pressable
          accessibilityRole="button"
          accessibilityLabel={`${theWords}：${props.title}`}
          hitSlop={12}
          onPress={props.onPress}
        >
          <Text style={[styles.small, styles.link, { color: c.textSecondary }]}>
            {theWords}
          </Text>
        </Pressable>
      )}
    </View>
  );
}

// TakenPart says on the page of a thing how it was taken away for the user.
export function TakenPart({ t, now }: { t: Thing; now: Date }) {
  const c = usePalette();
  const { state, order, deviceName, deviceOnline } = useTaskStore();
  const [error, setError] = useState('');
  const w = t.settled?.words;
  const talk = w && taskOf(state.tasks, w.device_id || t.device, w.chat_id);
  const how = takenHow(t, now, talk?.role === 'boss_chat');
  if (!how) return null;
  const lead = () => {
    if (!w) return;
    if (!talk)
      return setError(
        `${missing('那段对话', w.chat_id, { ...state, order, online: deviceOnline, deviceName })}。`,
      );
    if (!deviceOnline(talk.device))
      return setError(
        `那段对话在「${deviceName(talk.device)}」上，它现在离线。`,
      );
    setError('');
    router.push(taskHref(talk.device, talk.id, w.seq));
  };
  return (
    <View>
      <Text style={[styles.part, { color: c.textSecondary }]}>{how.name}</Text>
      {how.words && (
        <View style={[styles.quote, { borderLeftColor: c.borderStrong }]}>
          <Text style={[styles.text, { color: c.text }]}>{how.words.text}</Text>
          <Words text={how.words.where} title={t.title} onPress={lead} />
        </View>
      )}
      <Text style={[styles.text, { color: c.text }]}>{how.text}</Text>
      {error !== '' && (
        <Text
          accessibilityRole="alert"
          style={[styles.small, { color: c.textError }]}
        >
          {error}
        </Text>
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  took: {
    paddingTop: space.md,
    paddingBottom: space.xs,
    paddingHorizontal: 14,
    borderRadius: 16,
  },
  head: { flexDirection: 'row', alignItems: 'center', gap: 10 },
  title: { fontSize: 15, lineHeight: 21, fontWeight: '600' },
  row: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
    paddingVertical: 10,
  },
  grow: { flex: 1, minWidth: 0 },
  shrinks: { flexShrink: 1 },
  name: { fontSize: 15, lineHeight: 21, fontWeight: '600' },
  small: { fontSize: 13, lineHeight: 19 },
  words: {
    flexDirection: 'row',
    flexWrap: 'wrap',
    columnGap: space.md,
  },
  link: { textDecorationLine: 'underline' },
  back: {
    minHeight: 44,
    paddingHorizontal: 14,
    alignItems: 'center',
    justifyContent: 'center',
    borderRadius: radius.control,
  },
  backText: { fontSize: 14, lineHeight: 20, fontWeight: '600' },
  part: { fontSize: 14, lineHeight: 20, fontWeight: '600' },
  quote: {
    marginTop: 6,
    marginBottom: space.sm,
    paddingLeft: space.md,
    borderLeftWidth: 2,
  },
  text: { fontSize: 15, lineHeight: 22 },
});
