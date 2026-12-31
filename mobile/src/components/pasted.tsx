import {
  joinMessage,
  messageProblem,
  PASTED,
  pasteSize,
  takePaste,
} from '@shared/pasted';
import type { Quote } from '@shared/quote';
import { useState } from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';

import { Icon } from '@/components/icon';
import { TextButton } from '@/components/text-button';
import { Viewer } from '@/components/viewer';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// quotes are only read: what a message says of projects goes by the names in its text.
type Draft = { text: string; pastes: string[]; quotes?: Quote[] };

// drafting is what changes a message being written: an input tells only what is in it now, so a long text that came in
// at once is taken for pasted and kept apart.
export function drafting(now: Draft, change: (to: Draft) => void) {
  const message = joinMessage(now);
  return {
    message,
    problem: messageProblem(message),
    type: (next: string) => {
      change({ ...now, text: next });
      const got = takePaste(now.text, next);
      // A frame later: an input whose text ends as it was stays as high as the long text made it.
      if (got)
        requestAnimationFrame(() =>
          change({ text: got.text, pastes: [...now.pastes, got.paste] }),
        );
    },
    remove: (i: number) =>
      change({ ...now, pastes: now.pastes.filter((_, j) => j !== i) }),
    // Puts one into the input, to be changed.
    open: (i: number) =>
      change({
        text: now.text.trim() ? `${now.text}\n${now.pastes[i]}` : now.pastes[i],
        pastes: now.pastes.filter((_, j) => j !== i),
      }),
  };
}

function Card(props: { paste: string; onPress(): void }) {
  const c = usePalette();
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={`查看${PASTED}，${pasteSize(props.paste)}`}
      onPress={props.onPress}
      style={({ pressed }) => [
        styles.card,
        { backgroundColor: c.fill, opacity: pressed ? 0.7 : 1 },
      ]}
    >
      <Icon name="copy" size={18} color={c.textSecondary} />
      <Text style={[styles.name, { color: c.text }]}>{PASTED}</Text>
      <Text style={[styles.size, { color: c.textTertiary }]}>
        {pasteSize(props.paste)}
      </Text>
    </Pressable>
  );
}

// PastedStrip shows the pasted texts that go with the message being written.
export function PastedStrip(props: {
  pastes: string[];
  onRemove(i: number): void;
  onOpen(i: number): void;
}) {
  const c = usePalette();
  const [shown, setShown] = useState<number | null>(null);
  if (!props.pastes.length) return null;
  return (
    <View accessibilityLabel={`要发送的${PASTED}`} style={styles.strip}>
      {props.pastes.map((p, i) => (
        <View key={i} style={styles.one}>
          <Card paste={p} onPress={() => setShown(i)} />
          <Pressable
            accessibilityRole="button"
            accessibilityLabel={`移除${PASTED}`}
            hitSlop={8}
            onPress={() => props.onRemove(i)}
            style={styles.remove}
          >
            <Icon name="close" size={16} color={c.textSecondary} />
          </Pressable>
        </View>
      ))}
      {shown !== null && props.pastes[shown] !== undefined && (
        <Viewer
          of={{ kind: 'text', name: PASTED, text: props.pastes[shown] }}
          onClose={() => setShown(null)}
        >
          <TextButton
            label="放进输入框修改"
            onPress={() => {
              setShown(null);
              props.onOpen(shown);
            }}
          />
        </Viewer>
      )}
    </View>
  );
}

// PastedCards are those of a message that was sent.
export function PastedCards({ pastes }: { pastes: string[] }) {
  const [shown, setShown] = useState<string | null>(null);
  if (!pastes.length) return null;
  return (
    <View style={styles.sent}>
      {pastes.map((p, i) => (
        <Card key={i} paste={p} onPress={() => setShown(p)} />
      ))}
      {shown !== null && (
        <Viewer
          of={{ kind: 'text', name: PASTED, text: shown }}
          onClose={() => setShown(null)}
        />
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  strip: { flexDirection: 'row', flexWrap: 'wrap', gap: space.sm },
  sent: { gap: space.sm, alignItems: 'flex-end' },
  one: { flexDirection: 'row', alignItems: 'center' },
  card: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.sm,
    minHeight: 44,
    paddingHorizontal: space.md,
    borderRadius: radius.control,
  },
  name: { fontSize: 15, lineHeight: 21 },
  size: { fontSize: 13, lineHeight: 18 },
  remove: { padding: space.sm },
});
