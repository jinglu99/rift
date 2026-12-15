import { checkTitle } from '@shared/title';
import { Modal, Pressable, StyleSheet, Text, View } from 'react-native';

import { TextPrompt } from '@/components/text-prompt';
import { useTaskStore } from '@/rift/tasks';
import { radius, space } from '@/theme/tokens';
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

// TaskMenu is what a long press on a task offers.
export function TaskMenu(props: {
  title: string;
  onRename(): void;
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
});
