import { waitingText } from '@shared/hub';
import {
  joinMessage,
  messageLine,
  plainMessage,
  splitMessage,
} from '@shared/pasted';
import type { Queue } from '@shared/state';
import type { AttachmentRef, TaskWait } from '@shared/types';
import { useState } from 'react';
import { ScrollView, StyleSheet, Text, View } from 'react-native';

import { TagWords } from '@/components/tagged';
import { LINE } from '@/components/dock';
import { Icon } from '@/components/icon';
import { Sheet, SheetItem } from '@/components/sheet';
import { TextButton } from '@/components/text-button';
import { TextPrompt } from '@/components/text-prompt';
import { WhenSent } from '@/components/waits';
import type { QueueOp } from '@/rift/client';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

type Props = {
  queue: Queue;
  // What the task does nothing but wait for meanwhile.
  wait?: TaskWait;
  // It waits for another task to be done with the folder, which is said above this.
  held?: boolean;
  disabled: boolean;
  // Each resolves with an error message to show, or null on success.
  onOp(qid: string, op: QueueOp): Promise<string | null>;
  onResume(): void;
};

type Shown = {
  id: string;
  text: string;
  files: AttachmentRef[];
  at: 'menu' | 'edit';
};

// QueueList shows the messages riftd holds until the running turn ends; each can be sent into the turn now, and a tap
// on one offers to edit or withdraw it.
export function QueueList({
  queue,
  wait,
  held,
  disabled,
  onOp,
  onResume,
}: Props) {
  const c = usePalette();
  const [shown, setShown] = useState<Shown | null>(null);
  const n = queue.items.length;
  if (n === 0) return null;
  return (
    <View accessibilityLabel="排队的消息" style={styles.box}>
      {queue.paused && (
        <View style={styles.row}>
          <Text style={[styles.text, { color: c.textAttention }]}>
            排队的消息已暂停
          </Text>
          <TextButton label="继续" disabled={disabled} onPress={onResume} />
        </View>
      )}
      {!queue.paused && wait && !wait.background && (
        <Text style={[styles.when, { color: c.textTertiary }]}>
          <WhenSent wait={wait} />
        </Text>
      )}
      <ScrollView style={styles.list} keyboardShouldPersistTaps="handled">
        {queue.items.map((q, i) => (
          <View key={q.id} style={styles.row}>
            <Icon name="down" size={17} color={c.textTertiary} />
            <Text
              accessibilityRole="button"
              accessibilityHint="编辑或撤回"
              disabled={disabled}
              onPress={() =>
                setShown({
                  id: q.id,
                  text: q.text,
                  files: q.attachments ?? [],
                  at: 'menu',
                })
              }
              numberOfLines={1}
              style={[styles.text, { color: c.textSecondary }]}
            >
              {i === 0 ? `排队 ${n} 条：` : ''}
              <TagWords
                text={[
                  messageLine(waitingText(q)),
                  ...(q.attachments ?? []).map((a) => a.name),
                ]
                  .filter(Boolean)
                  .join('、')}
                quotes={splitMessage(q.text).quotes}
              />
            </Text>
            {/* There is no turn to say it into before the folder is free. */}
            {!held && (
              <TextButton
                label="现在就说"
                disabled={disabled}
                onPress={() => void onOp(q.id, 'steer')}
              />
            )}
          </View>
        ))}
      </ScrollView>
      {shown?.at === 'menu' && (
        <Sheet
          label="排队的消息"
          title="排队的消息"
          onClose={() => setShown(null)}
        >
          {shown.text !== '' && (
            <Text style={[styles.whole, { color: c.textSecondary }]}>
              {plainMessage(shown.text)}
            </Text>
          )}
          {shown.files.length > 0 && (
            <Text style={[styles.whole, { color: c.textTertiary }]}>
              附件：{shown.files.map((a) => a.name).join('、')}
            </Text>
          )}
          <SheetItem
            label="编辑"
            icon="pen"
            onPress={() => setShown({ ...shown, at: 'edit' })}
          />
          <SheetItem
            label="撤回"
            icon="trash"
            danger
            onPress={() => {
              setShown(null);
              void onOp(shown.id, 'withdraw');
            }}
          />
        </Sheet>
      )}
      {shown?.at === 'edit' && (
        <TextPrompt
          title="编辑排队的消息"
          label="消息内容"
          multiline
          // The pasted texts stay as they are.
          initial={splitMessage(shown.text).text}
          onSave={(typed) => {
            // What it quotes stays as well.
            const { pastes, quotes } = splitMessage(shown.text);
            const t = joinMessage({ text: typed, pastes, quotes });
            return typed.trim() || pastes.length || shown.files.length
              ? onOp(shown.id, { edit: t })
              : Promise.resolve('消息不能为空');
          }}
          onClose={() => setShown(null)}
        />
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  box: {
    width: '100%',
    maxWidth: LINE + 40,
    alignSelf: 'center',
    paddingLeft: 20,
    paddingRight: space.sm,
    paddingBottom: space.xs,
  },
  // Three, and part of the next to show that there are more.
  list: { maxHeight: 154, flexGrow: 0 },
  row: { flexDirection: 'row', alignItems: 'center', gap: 10, minHeight: 44 },
  text: { flex: 1, fontSize: 14, lineHeight: 20 },
  when: { fontSize: 13, lineHeight: 18, paddingTop: space.sm },
  whole: { fontSize: 15, lineHeight: 22, paddingVertical: space.sm },
});
