import type { Queue } from '@shared/state';
import { useState } from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';

import { TextPrompt } from '@/components/text-prompt';
import type { QueueOp } from '@/rift/client';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

type Props = {
  queue: Queue;
  disabled: boolean;
  // Each resolves with an error message to show, or null on success.
  onOp(qid: string, op: QueueOp): Promise<string | null>;
  onResume(): void;
};

// QueueList shows the messages riftd holds until the running turn ends; each can be edited,
// withdrawn or sent into the turn now.
export function QueueList({ queue, disabled, onOp, onResume }: Props) {
  const c = usePalette();
  const [editing, setEditing] = useState<{ id: string; text: string } | null>(
    null,
  );
  if (queue.items.length === 0) return null;
  const btn = (label: string, onPress: () => void) => (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={label}
      disabled={disabled}
      onPress={onPress}
      style={[styles.btn, { opacity: disabled ? 0.5 : 1 }]}
    >
      <Text style={[styles.btnText, { color: c.text }]}>{label}</Text>
    </Pressable>
  );
  return (
    <View
      accessibilityLabel="排队的消息"
      style={[
        styles.box,
        { backgroundColor: c.surface, borderColor: c.separator },
      ]}
    >
      <View style={styles.head}>
        <Text style={[styles.meta, { color: c.textTertiary, flex: 1 }]}>
          {queue.paused
            ? '排队的消息已暂停'
            : `排队中 ${queue.items.length} 条，这一轮结束后依次发出`}
        </Text>
        {queue.paused && btn('继续', onResume)}
      </View>
      {queue.items.map((q, i) => (
        <View key={q.id} style={[styles.row, { borderTopColor: c.separator }]}>
          <Text numberOfLines={2} style={[styles.text, { color: c.text }]}>
            {i + 1}. {q.text}
          </Text>
          <View style={styles.acts}>
            {btn('编辑', () => setEditing({ id: q.id, text: q.text }))}
            {btn('撤回', () => void onOp(q.id, 'withdraw'))}
            {btn('立即插话', () => void onOp(q.id, 'steer'))}
          </View>
        </View>
      ))}
      {editing && (
        <TextPrompt
          title="编辑排队的消息"
          label="消息内容"
          multiline
          initial={editing.text}
          onSave={(t) =>
            t.trim()
              ? onOp(editing.id, { edit: t.trim() })
              : Promise.resolve('消息不能为空')
          }
          onClose={() => setEditing(null)}
        />
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  box: {
    marginHorizontal: space.md,
    marginBottom: space.xs,
    borderWidth: StyleSheet.hairlineWidth,
    borderRadius: radius.container,
    paddingHorizontal: space.md,
    paddingVertical: space.xs,
  },
  head: { flexDirection: 'row', alignItems: 'center', minHeight: 32 },
  meta: { fontSize: 12, lineHeight: 16 },
  row: {
    borderTopWidth: StyleSheet.hairlineWidth,
    paddingVertical: space.xs,
    gap: 2,
  },
  text: { fontSize: 14, lineHeight: 20 },
  acts: { flexDirection: 'row', gap: space.xs, justifyContent: 'flex-end' },
  btn: { minHeight: 32, paddingHorizontal: space.sm, justifyContent: 'center' },
  btnText: { fontSize: 13, lineHeight: 18, fontWeight: '600' },
});
