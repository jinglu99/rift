import { checkTitle } from '@shared/title';
import { chatArchivePrompt } from '@shared/chat';
import { useState } from 'react';
import { Modal, Pressable, StyleSheet, Text, View } from 'react-native';

import { TextPrompt } from '@/components/text-prompt';
import { useTaskStore } from '@/rift/tasks';
import { colors, radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// RenameTask asks for a task's new name; empty or too long names are refused before any request.
export function RenameTask(props: {
  device: string;
  id: string;
  title: string;
  onClose(): void;
}) {
  const { rename } = useTaskStore();
  return (
    <TextPrompt
      title="重命名任务"
      label="任务名称"
      initial={props.title}
      onSave={(raw) => {
        const r = checkTitle(raw);
        if ('error' in r) return Promise.resolve(r.error);
        return rename(props.device, props.id, r.title);
      }}
      onClose={props.onClose}
    />
  );
}

// ArchiveChat asks before archiving a chat, since that deletes its folder for good.
export function ArchiveChat(props: {
  device: string;
  id: string;
  title: string;
  folder: string;
  onClose(): void;
}) {
  const c = usePalette();
  const { archive } = useTaskStore();
  const [error, setError] = useState('');
  return (
    <Modal transparent animationType="fade" onRequestClose={props.onClose}>
      <Pressable
        accessibilityLabel="关闭"
        style={styles.back}
        onPress={props.onClose}
      >
        <View
          accessibilityLabel={`归档「${props.title}」`}
          style={[
            styles.sheet,
            { backgroundColor: c.surface, borderColor: c.separator },
          ]}
        >
          <Text style={[styles.body, { color: c.text }]}>
            {chatArchivePrompt(props.folder)}
          </Text>
          {error !== '' && (
            <Text
              accessibilityRole="alert"
              style={[styles.body, { color: colors.status.error }]}
            >
              {error}
            </Text>
          )}
          <Pressable
            accessibilityRole="button"
            onPress={async () => {
              const err = await archive(props.device, props.id);
              if (err) setError(err);
              else props.onClose();
            }}
            style={[styles.item, { borderTopColor: c.separator }]}
          >
            <Text style={[styles.text, { color: colors.status.error }]}>
              归档并删除
            </Text>
          </Pressable>
          <Pressable
            accessibilityRole="button"
            onPress={props.onClose}
            style={[styles.item, { borderTopColor: c.separator }]}
          >
            <Text style={[styles.text, { color: c.textSecondary }]}>取消</Text>
          </Pressable>
        </View>
      </Pressable>
    </Modal>
  );
}

// TaskMenu is what a long press on a task offers.
export function TaskMenu(props: {
  title: string;
  onRename(): void;
  // Only chats can be archived from the phone; blocked says why it cannot be right now.
  onArchive?(): void;
  archiveBlocked?: string;
  onClose(): void;
}) {
  const c = usePalette();
  return (
    <Modal transparent animationType="fade" onRequestClose={props.onClose}>
      <Pressable
        accessibilityLabel="关闭"
        style={styles.back}
        onPress={props.onClose}
      >
        <View
          accessibilityLabel={`${props.title} 的操作`}
          style={[
            styles.sheet,
            { backgroundColor: c.surface, borderColor: c.separator },
          ]}
        >
          <Text
            numberOfLines={1}
            style={[styles.head, { color: c.textTertiary }]}
          >
            {props.title}
          </Text>
          <Pressable
            accessibilityRole="button"
            onPress={props.onRename}
            style={[styles.item, { borderTopColor: c.separator }]}
          >
            <Text style={[styles.text, { color: c.text }]}>重命名</Text>
          </Pressable>
          {props.onArchive && (
            <Pressable
              accessibilityRole="button"
              accessibilityLabel="归档"
              accessibilityState={{ disabled: !!props.archiveBlocked }}
              disabled={!!props.archiveBlocked}
              onPress={props.onArchive}
              style={[styles.item, { borderTopColor: c.separator }]}
            >
              <Text
                style={[
                  styles.text,
                  { color: props.archiveBlocked ? c.textTertiary : c.text },
                ]}
              >
                归档
                {props.archiveBlocked ? `（${props.archiveBlocked}）` : ''}
              </Text>
            </Pressable>
          )}
          <Pressable
            accessibilityRole="button"
            onPress={props.onClose}
            style={[styles.item, { borderTopColor: c.separator }]}
          >
            <Text style={[styles.text, { color: c.textSecondary }]}>取消</Text>
          </Pressable>
        </View>
      </Pressable>
    </Modal>
  );
}

const styles = StyleSheet.create({
  back: { flex: 1, justifyContent: 'flex-end', padding: space.md },
  sheet: {
    borderRadius: radius.container,
    borderWidth: StyleSheet.hairlineWidth,
    overflow: 'hidden',
  },
  head: {
    fontSize: 13,
    lineHeight: 18,
    padding: space.md,
    textAlign: 'center',
  },
  item: {
    minHeight: 52,
    justifyContent: 'center',
    alignItems: 'center',
    borderTopWidth: StyleSheet.hairlineWidth,
  },
  text: { fontSize: 16, lineHeight: 22 },
  body: { fontSize: 15, lineHeight: 21, padding: space.md },
});
