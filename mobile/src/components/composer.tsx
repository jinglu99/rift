import type { SendMode } from '@shared/types';
import { useState } from 'react';
import { Pressable, StyleSheet, Text, TextInput, View } from 'react-native';

import { colors, radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

type Props = {
  // The agent is working, so a message becomes an interjection and the stop button shows.
  active: boolean;
  // Why nothing can be sent right now; replaces the placeholder and locks the input.
  blocked: string | null;
  // The first message still waits for the init script, so text can only be queued.
  firstPending?: boolean;
  // Each resolves with an error message to show, or null on success.
  onSend(text: string, mode?: SendMode): Promise<string | null>;
  onInterrupt(): Promise<string | null>;
};

// What the buttons do: during a turn an empty box stops it and text is queued or steered in;
// otherwise text is simply sent.
export function composerMode(
  active: boolean,
  hasText: boolean,
): 'interrupt' | 'send' | 'queue' {
  if (!active) return 'send';
  return hasText ? 'queue' : 'interrupt';
}

export function Composer({
  active,
  blocked,
  firstPending = false,
  onSend,
  onInterrupt,
}: Props) {
  const c = usePalette();
  const [text, setText] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  const run = async (fn: () => Promise<string | null>) => {
    setBusy(true);
    setError('');
    const err = await fn();
    setBusy(false);
    if (err) setError(err);
    return err === null;
  };

  const send = async (mode?: SendMode) => {
    const t = text.trim();
    if (!t || busy || blocked) return;
    if (await run(() => onSend(t, mode))) setText('');
  };

  const hasText = text.trim() !== '';
  const mode = composerMode(active || (firstPending && hasText), hasText);
  const canSend = hasText && !busy && !blocked;
  return (
    <View style={styles.wrap}>
      {error !== '' && (
        <Text
          accessibilityRole="alert"
          style={[styles.err, { color: colors.status.error }]}
        >
          {error}
        </Text>
      )}
      <View style={styles.row}>
        <View
          style={[
            styles.input,
            { backgroundColor: c.surface, borderColor: c.separator },
          ]}
        >
          <TextInput
            accessibilityLabel="消息"
            editable={!blocked}
            multiline
            value={text}
            onChangeText={setText}
            placeholder={blocked ?? (active ? '插话或追加指令…' : '继续对话…')}
            placeholderTextColor={c.textTertiary}
            style={[styles.field, { color: c.text }]}
          />
          {canSend && mode === 'send' && (
            <Pressable
              accessibilityRole="button"
              accessibilityLabel="发送"
              onPress={() => send()}
              style={[styles.send, { backgroundColor: c.cta }]}
            >
              <Text style={[styles.sendText, { color: c.ctaText }]}>↑</Text>
            </Pressable>
          )}
        </View>
        {mode === 'queue' && (
          <View style={styles.pair}>
            {!firstPending && (
              <Pressable
                accessibilityRole="button"
                accessibilityLabel="插话"
                accessibilityHint="立刻交给正在进行的这一轮"
                disabled={!canSend}
                onPress={() => send('steer')}
                style={[
                  styles.pill,
                  { backgroundColor: c.fill, opacity: canSend ? 1 : 0.5 },
                ]}
              >
                <Text style={[styles.pillText, { color: c.text }]}>插话</Text>
              </Pressable>
            )}
            <Pressable
              accessibilityRole="button"
              accessibilityLabel="排队"
              accessibilityHint="这一轮结束后再发"
              disabled={!canSend}
              onPress={() => send('queue')}
              style={[
                styles.pill,
                { backgroundColor: c.cta, opacity: canSend ? 1 : 0.5 },
              ]}
            >
              <Text style={[styles.pillText, { color: c.ctaText }]}>排队</Text>
            </Pressable>
          </View>
        )}
        {mode === 'interrupt' && (
          <Pressable
            accessibilityRole="button"
            accessibilityLabel="中断"
            disabled={busy || blocked === '设备离线'}
            onPress={() => run(onInterrupt)}
            style={[
              styles.stop,
              { backgroundColor: c.cta, opacity: busy ? 0.6 : 1 },
            ]}
          >
            <View style={[styles.square, { backgroundColor: c.ctaText }]} />
          </Pressable>
        )}
      </View>
    </View>
  );
}

const styles = StyleSheet.create({
  wrap: { paddingHorizontal: space.md, paddingBottom: space.sm, gap: space.xs },
  err: { fontSize: 13, lineHeight: 18, paddingHorizontal: space.sm },
  row: { flexDirection: 'row', alignItems: 'flex-end', gap: space.sm },
  input: {
    flex: 1,
    flexDirection: 'row',
    alignItems: 'flex-end',
    minHeight: 48,
    borderRadius: 24,
    borderWidth: StyleSheet.hairlineWidth,
    paddingLeft: space.lg,
    paddingRight: 6,
    paddingVertical: 6,
  },
  field: {
    flex: 1,
    fontSize: 15,
    lineHeight: 21,
    maxHeight: 120,
    paddingVertical: 6,
  },
  send: {
    width: 36,
    height: 36,
    borderRadius: radius.pill,
    alignItems: 'center',
    justifyContent: 'center',
  },
  sendText: { fontSize: 18, lineHeight: 22, fontWeight: '700' },
  stop: {
    width: 48,
    height: 48,
    borderRadius: radius.pill,
    alignItems: 'center',
    justifyContent: 'center',
  },
  square: { width: 14, height: 14, borderRadius: 3 },
  pair: { flexDirection: 'row', gap: space.xs },
  pill: {
    height: 48,
    paddingHorizontal: space.md,
    borderRadius: radius.pill,
    alignItems: 'center',
    justifyContent: 'center',
  },
  pillText: { fontSize: 15, lineHeight: 20, fontWeight: '600' },
});
