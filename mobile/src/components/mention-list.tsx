import { panelRow } from '@shared/bosspanel';
import { parted } from '@shared/mention';
import { nothingFound, standing } from '@shared/workquote';
import { Pressable, ScrollView, StyleSheet, Text, View } from 'react-native';

import { LookMark } from '@/components/boss-panel';
import type { useMention } from '@/rift/use-mention';
import type { Work } from '@/rift/use-work';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// MentionList is what an "@" can become: the tasks a boss gave away.
export function MentionList(props: {
  mention: ReturnType<typeof useMention>;
  its: Work;
}) {
  const c = usePalette();
  const { mark, q, selected, pick } = props.mention;
  const rows = props.mention.rows.tasks;
  const { facts, away } = props.its;
  if (mark !== '@') return null;
  if (rows.length === 0) {
    const none = q.trim()
      ? nothingFound(q, facts.boss.name, away)
      : { text: `${facts.boss.name}还没有派出去的任务`, note: '' };
    return (
      <View accessibilityLabel="引用任务" style={styles.none}>
        <Text style={[styles.name, { color: c.text }]}>{none.text}</Text>
        {!!none.note && (
          <Text style={[styles.about, { color: c.textTertiary }]}>
            {none.note}
          </Text>
        )}
      </View>
    );
  }
  return (
    <ScrollView
      accessibilityLabel="引用任务"
      keyboardShouldPersistTaps="handled"
      style={styles.list}
    >
      {rows.map((r, i) => {
        const row = panelRow(r, facts);
        const text = standing(row);
        const [before, found, after] = parted(r.name, q);
        return (
          <Pressable
            key={r.task.key}
            accessibilityRole="button"
            accessibilityLabel={`${r.name}，${text}`}
            onPress={() => pick(r)}
            style={({ pressed }) => [
              styles.one,
              i === selected && { backgroundColor: c.fill },
              { opacity: pressed ? 0.5 : 1 },
            ]}
          >
            <View style={styles.mark}>
              <LookMark look={row.look} />
            </View>
            <View style={styles.words}>
              <Text numberOfLines={1} style={[styles.name, { color: c.text }]}>
                {before}
                {!!found && <Text style={styles.found}>{found}</Text>}
                {after}
              </Text>
              <Text
                numberOfLines={1}
                style={[styles.about, { color: c.textTertiary }]}
              >
                {text}
              </Text>
            </View>
          </Pressable>
        );
      })}
    </ScrollView>
  );
}

const styles = StyleSheet.create({
  // Four, and part of the next to show that there are more.
  list: { maxHeight: 232, flexGrow: 0 },
  one: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.md,
    minHeight: 50,
    paddingVertical: space.xs,
  },
  mark: { width: 18, alignItems: 'center' },
  words: { flex: 1, minWidth: 0 },
  name: { fontSize: 15, lineHeight: 21, fontWeight: '500' },
  found: { fontWeight: '700', textDecorationLine: 'underline' },
  about: { fontSize: 13, lineHeight: 18 },
  none: { paddingVertical: space.xs },
});
