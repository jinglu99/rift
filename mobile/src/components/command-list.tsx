import type { SlashCommand } from '@shared/types';
import { Pressable, ScrollView, StyleSheet, Text } from 'react-native';

import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// CommandList is what a "/" can become.
export function CommandList(props: {
  items: SlashCommand[];
  onPick(c: SlashCommand): void;
}) {
  const c = usePalette();
  if (!props.items.length) return null;
  return (
    <ScrollView
      accessibilityLabel="斜杠命令"
      keyboardShouldPersistTaps="handled"
      style={styles.list}
    >
      {props.items.map((x) => (
        <Pressable
          key={x.name}
          accessibilityRole="button"
          accessibilityLabel={`/${x.name}，${x.description}`}
          onPress={() => props.onPick(x)}
          style={({ pressed }) => [styles.one, { opacity: pressed ? 0.5 : 1 }]}
        >
          <Text numberOfLines={1} style={[styles.name, { color: c.text }]}>
            /{x.name}
            {!!x.argument_hint && (
              <Text style={{ color: c.textTertiary }}> {x.argument_hint}</Text>
            )}
          </Text>
          {!!x.description && (
            <Text
              numberOfLines={1}
              style={[styles.about, { color: c.textTertiary }]}
            >
              {x.description}
            </Text>
          )}
        </Pressable>
      ))}
    </ScrollView>
  );
}

const styles = StyleSheet.create({
  // Four, and part of the next to show that there are more.
  list: { maxHeight: 232, flexGrow: 0 },
  one: { minHeight: 50, justifyContent: 'center', paddingVertical: space.xs },
  name: { fontFamily: 'monospace', fontSize: 15, lineHeight: 21 },
  about: { fontSize: 13, lineHeight: 18 },
});
