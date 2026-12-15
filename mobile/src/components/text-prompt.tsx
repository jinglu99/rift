import { useState } from 'react';
import {
  KeyboardAvoidingView,
  Modal,
  Pressable,
  StyleSheet,
  Text,
  TextInput,
  View,
} from 'react-native';

import { colors, radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

type Props = {
  title: string;
  initial: string;
  label: string;
  multiline?: boolean;
  // Resolves with an error message to show in the dialog, or null to close it.
  onSave(text: string): Promise<string | null>;
  onClose(): void;
};

// TextPrompt asks for one piece of text in a dialog; it stays open with the reason when saving fails.
export function TextPrompt(props: Props) {
  const c = usePalette();
  const [text, setText] = useState(props.initial);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const save = async () => {
    if (busy) return;
    setBusy(true);
    setError('');
    const err = await props.onSave(text);
    setBusy(false);
    if (err) setError(err);
    else props.onClose();
  };
  return (
    <Modal transparent animationType="fade" onRequestClose={props.onClose}>
      <KeyboardAvoidingView behavior="padding" style={styles.back}>
        <Pressable
          accessibilityLabel="关闭"
          style={StyleSheet.absoluteFill}
          onPress={props.onClose}
        />
        <View
          style={[
            styles.card,
            { backgroundColor: c.surface, borderColor: c.separator },
          ]}
        >
          <Text style={[styles.title, { color: c.text }]}>{props.title}</Text>
          <TextInput
            accessibilityLabel={props.label}
            autoFocus
            multiline={props.multiline}
            value={text}
            onChangeText={setText}
            onSubmitEditing={props.multiline ? undefined : save}
            style={[
              styles.input,
              props.multiline && styles.multi,
              { color: c.text, borderColor: c.separator },
            ]}
          />
          {error !== '' && (
            <Text
              accessibilityRole="alert"
              style={[styles.err, { color: colors.status.error }]}
            >
              {error}
            </Text>
          )}
          <View style={styles.row}>
            <Pressable
              accessibilityRole="button"
              onPress={props.onClose}
              style={[styles.btn, { backgroundColor: c.fill }]}
            >
              <Text style={[styles.btnText, { color: c.text }]}>取消</Text>
            </Pressable>
            <Pressable
              accessibilityRole="button"
              disabled={busy}
              onPress={save}
              style={[
                styles.btn,
                { backgroundColor: c.cta, opacity: busy ? 0.6 : 1 },
              ]}
            >
              <Text style={[styles.btnText, { color: c.ctaText }]}>保存</Text>
            </Pressable>
          </View>
        </View>
      </KeyboardAvoidingView>
    </Modal>
  );
}

const styles = StyleSheet.create({
  back: { flex: 1, justifyContent: 'center', padding: space.xl },
  card: {
    borderRadius: radius.container,
    borderWidth: StyleSheet.hairlineWidth,
    padding: space.lg,
    gap: space.md,
  },
  title: { fontSize: 17, lineHeight: 22, fontWeight: '600' },
  input: {
    minHeight: 44,
    borderWidth: StyleSheet.hairlineWidth,
    borderRadius: radius.control,
    paddingHorizontal: space.md,
    fontSize: 15,
  },
  multi: {
    minHeight: 96,
    maxHeight: 200,
    paddingVertical: space.sm,
    textAlignVertical: 'top',
  },
  err: { fontSize: 13, lineHeight: 18 },
  row: { flexDirection: 'row', gap: space.sm, justifyContent: 'flex-end' },
  btn: {
    minHeight: 40,
    paddingHorizontal: space.lg,
    borderRadius: radius.control,
    alignItems: 'center',
    justifyContent: 'center',
  },
  btnText: { fontSize: 15, fontWeight: '600' },
});
