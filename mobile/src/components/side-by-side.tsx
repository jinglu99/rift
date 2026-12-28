import { type DiffLine, sideBySide } from '@shared/diffblock';
import {
  type StyleProp,
  StyleSheet,
  Text,
  type TextStyle,
  View,
} from 'react-native';

import { usePalette } from '@/theme/use-palette';

// SideBySide shows a change with what was there on the left and what is there now on the right; long lines wrap.
export function SideBySide(props: {
  lines: DiffLine[];
  font: StyleProp<TextStyle>;
}) {
  const c = usePalette();
  const half = (l: DiffLine | undefined, right: boolean) => (
    <View
      style={[
        styles.half,
        right && [styles.right, { borderLeftColor: c.separator }],
        !l && { backgroundColor: c.fill },
        l?.mark === '+' && { backgroundColor: c.diffAdd },
        l?.mark === '-' && { backgroundColor: c.diffDel },
      ]}
    >
      {l && (
        <Text selectable style={props.font}>
          {l.mark === '-' ? '−' : l.mark} {l.text}
        </Text>
      )}
    </View>
  );
  return sideBySide(props.lines).map((r, i) =>
    r.left?.mark === '@' ? (
      <Text
        key={i}
        style={[props.font, styles.note, { color: c.textTertiary }]}
      >
        {r.left.text}
      </Text>
    ) : (
      <View key={i} style={styles.row}>
        {half(r.left, false)}
        {half(r.right, true)}
      </View>
    ),
  );
}

const styles = StyleSheet.create({
  row: { flexDirection: 'row' },
  half: { flex: 1, minWidth: 0, paddingHorizontal: 6 },
  right: { borderLeftWidth: StyleSheet.hairlineWidth },
  note: { paddingHorizontal: 6 },
});
