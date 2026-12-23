import { Share, StyleSheet, Text, View } from 'react-native';

import { Button } from '@/components/button';
import { copy } from '@/components/toast';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// ShareText is something to take elsewhere: a command, a link or a password that is shown only once.
export function ShareText({ text, label }: { text: string; label: string }) {
  const c = usePalette();
  return (
    <View accessibilityLabel={label} style={styles.all}>
      <Text
        selectable
        style={[styles.text, { color: c.text, backgroundColor: c.code }]}
      >
        {text}
      </Text>
      <View style={styles.pair}>
        <Button
          label="复制"
          onPress={() => void copy(text)}
          style={styles.half}
        />
        <Button
          label="发送到…"
          onPress={() => void Share.share({ message: text }).catch(() => {})}
          style={styles.half}
        />
      </View>
    </View>
  );
}

const styles = StyleSheet.create({
  all: { gap: space.sm, paddingVertical: space.sm },
  text: {
    fontFamily: 'monospace',
    fontSize: 13,
    lineHeight: 20,
    padding: space.md,
    borderRadius: radius.control,
    overflow: 'hidden',
  },
  pair: { flexDirection: 'row', gap: space.sm },
  half: { flex: 1 },
});
