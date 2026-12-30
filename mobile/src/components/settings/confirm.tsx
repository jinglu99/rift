import { type ReactNode, useState } from 'react';
import { StyleSheet, Text, View } from 'react-native';

import { Button } from '@/components/button';
import { Sheet, SheetError } from '@/components/sheet';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// Confirm asks once more before something that cannot be undone from here; it stays open with why it did not work.
export function Confirm(props: {
  title: string;
  body: string;
  action: string;
  cancel?: string;
  danger?: boolean;
  children?: ReactNode;
  // Resolves with an error message, or null to close it.
  onYes(): Promise<string | null>;
  onClose(): void;
}) {
  const c = usePalette();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const yes = async () => {
    setBusy(true);
    setError('');
    const err = await props.onYes();
    setBusy(false);
    if (err) setError(err);
    else props.onClose();
  };
  return (
    <Sheet label={props.title} title={props.title} onClose={props.onClose}>
      <Text style={[styles.p, { color: c.textSecondary }]}>{props.body}</Text>
      {props.children}
      <SheetError>{error}</SheetError>
      <View style={styles.pair}>
        <Button
          label={props.cancel ?? '取消'}
          onPress={props.onClose}
          style={styles.half}
        />
        <Button
          label={props.action}
          danger={props.danger ?? true}
          primary={props.danger === false}
          busy={busy}
          onPress={() => void yes()}
          style={styles.half}
        />
      </View>
    </Sheet>
  );
}

const styles = StyleSheet.create({
  p: { fontSize: 15, lineHeight: 22, paddingBottom: space.sm },
  pair: { flexDirection: 'row', gap: space.sm, paddingTop: space.sm },
  half: { flex: 1 },
});
