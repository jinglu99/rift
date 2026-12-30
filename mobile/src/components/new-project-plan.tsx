import { planNote, planRows } from '@shared/hub';
import type { ProjectPlan } from '@shared/types';
import { StyleSheet, Text, View } from 'react-native';

import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// NewProjectPlan is what the user agrees to when a boss wants to make a project; it is changed by saying so.
export function NewProjectPlan({ plan }: { plan: ProjectPlan }) {
  const c = usePalette();
  return (
    <>
      <View style={[styles.rows, { backgroundColor: c.bg }]}>
        {planRows(plan).map((r) => (
          <View key={r.label} style={styles.row}>
            <Text style={[styles.label, { color: c.textTertiary }]}>
              {r.label}
            </Text>
            <View style={styles.words}>
              <Text selectable style={[styles.text, { color: c.text }]}>
                {r.text}
              </Text>
              {!!r.more && (
                <Text
                  selectable
                  style={[
                    r.place ? styles.place : styles.more,
                    { color: c.textTertiary },
                  ]}
                >
                  {r.more}
                </Text>
              )}
            </View>
          </View>
        ))}
      </View>
      <Text style={[styles.more, { color: c.textTertiary }]}>{planNote}</Text>
    </>
  );
}

const styles = StyleSheet.create({
  rows: { padding: space.md, gap: space.sm, borderRadius: radius.control },
  row: { flexDirection: 'row', gap: space.sm },
  // Grows with large text instead of breaking the longest label.
  label: { minWidth: 54, fontSize: 15, lineHeight: 22 },
  words: { flex: 1 },
  text: { fontSize: 15, lineHeight: 22 },
  more: { fontSize: 13, lineHeight: 19 },
  place: { fontFamily: 'monospace', fontSize: 12, lineHeight: 18 },
});
