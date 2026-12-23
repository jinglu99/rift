import { useState } from 'react';
import { StyleSheet, TextInput, View } from 'react-native';

import { Button } from '@/components/button';
import { Sheet, SheetError } from '@/components/sheet';
import { radius, space } from '@/theme/tokens';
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

// TextPrompt asks for one piece of text; it stays open with the reason when saving fails.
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
    <Sheet label={props.title} title={props.title} onClose={props.onClose}>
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
          { color: c.text, backgroundColor: c.fill },
        ]}
      />
      <SheetError>{error}</SheetError>
      <View style={styles.pair}>
        <Button label="取消" onPress={props.onClose} style={styles.half} />
        <Button
          label="保存"
          primary
          busy={busy}
          onPress={() => void save()}
          style={styles.half}
        />
      </View>
    </Sheet>
  );
}

const styles = StyleSheet.create({
  input: {
    minHeight: 50,
    borderRadius: radius.container,
    paddingHorizontal: 14,
    marginTop: space.sm,
    fontSize: 16,
  },
  multi: {
    minHeight: 110,
    maxHeight: 240,
    lineHeight: 24,
    paddingVertical: space.md,
    textAlignVertical: 'top',
  },
  pair: { flexDirection: 'row', gap: space.sm, marginTop: space.md },
  half: { flex: 1 },
});
