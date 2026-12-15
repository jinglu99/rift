import { editDiff, type FeedItem, toolLabel } from '@shared/state';
import { useState } from 'react';
import {
  ActivityIndicator,
  Pressable,
  StyleSheet,
  Text,
  View,
} from 'react-native';

import { colors, radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

const MAX_LINES = 40;

// Long tool output keeps its tail, where errors and test summaries usually are.
export function tail(text: string): { text: string; cut: number } {
  const lines = text.split('\n');
  if (lines.length <= MAX_LINES) return { text, cut: 0 };
  return {
    text: lines.slice(-MAX_LINES).join('\n'),
    cut: lines.length - MAX_LINES,
  };
}

type Props = { item: FeedItem; workdir: string; running: boolean };

export function FeedRow({ item, workdir, running }: Props) {
  const c = usePalette();
  switch (item.kind) {
    case 'user':
      return (
        <Text style={[styles.me, { backgroundColor: c.fill, color: c.text }]}>
          {item.text}
        </Text>
      );
    case 'say':
      return (
        <Text style={[styles.say, { color: c.text }]}>
          {item.text}
          {item.streaming ? ' ▍' : ''}
        </Text>
      );
    case 'error':
      return (
        <Text
          accessibilityRole="alert"
          style={[styles.say, { color: colors.status.error }]}
        >
          {item.text}
        </Text>
      );
    case 'note':
      return (
        <Text style={[styles.note, { color: c.textTertiary }]}>
          {item.text}
        </Text>
      );
    case 'tool':
      return <ToolRow item={item} workdir={workdir} running={running} />;
  }
}

function ToolRow({
  item,
  workdir,
  running,
}: {
  item: Extract<FeedItem, { kind: 'tool' }>;
  workdir: string;
  running: boolean;
}) {
  const c = usePalette();
  const diff = editDiff(item.tool, item.input);
  const [open, setOpen] = useState(false);
  const added = diff?.filter((l) => l.sign === '+').length ?? 0;
  const removed = diff?.filter((l) => l.sign === '-').length ?? 0;
  const pending = item.result === undefined && !item.denied && running;
  const canOpen = diff !== null || item.result !== undefined;
  const out =
    item.result !== undefined ? tail(item.result || '（没有输出）') : null;

  return (
    <View style={styles.tool}>
      <Pressable
        accessibilityRole="button"
        accessibilityState={{ expanded: open }}
        disabled={!canOpen}
        onPress={() => setOpen(!open)}
        style={styles.toolHead}
      >
        {pending && <ActivityIndicator size="small" color={c.textTertiary} />}
        <Text
          numberOfLines={1}
          style={[styles.toolName, { color: c.textSecondary }]}
        >
          {toolLabel(item.tool, item.input, workdir)}
        </Text>
        {item.denied && (
          <Text style={[styles.meta, { color: colors.status.error }]}>
            {item.denied}
          </Text>
        )}
        {diff && (
          <Text style={styles.meta}>
            <Text style={{ color: colors.status.done }}>+{added}</Text>{' '}
            <Text style={{ color: colors.status.error }}>−{removed}</Text>
          </Text>
        )}
        {canOpen && (
          <Text style={[styles.meta, { color: c.textTertiary }]}>
            {open ? '⌄' : '›'}
          </Text>
        )}
      </Pressable>
      {open && diff && (
        <View style={[styles.box, { borderColor: c.separator }]}>
          {diff.map((l, i) => (
            <Text
              key={i}
              style={[
                styles.mono,
                { color: c.text },
                l.sign === '+' && { backgroundColor: c.diffAdd },
                l.sign === '-' && { backgroundColor: c.diffDel },
              ]}
            >
              {l.sign === '-' ? '−' : '+'} {l.text}
            </Text>
          ))}
        </View>
      )}
      {open && !diff && out && (
        <View
          style={[styles.box, { backgroundColor: c.code, borderColor: c.code }]}
        >
          {out.cut > 0 && (
            <Text style={[styles.meta, { color: c.textTertiary }]}>
              前面还有 {out.cut} 行，只显示最后 {MAX_LINES} 行
            </Text>
          )}
          <Text
            style={[
              styles.mono,
              { color: item.isError ? colors.status.error : c.textSecondary },
            ]}
          >
            {out.text}
          </Text>
        </View>
      )}
    </View>
  );
}

const styles = StyleSheet.create({
  me: {
    alignSelf: 'flex-end',
    maxWidth: '82%',
    borderRadius: radius.container,
    paddingVertical: 10,
    paddingHorizontal: space.md,
    fontSize: 15,
    lineHeight: 21,
    overflow: 'hidden',
  },
  say: { fontSize: 15, lineHeight: 22 },
  note: { fontSize: 13, lineHeight: 18, textAlign: 'center' },
  tool: { gap: space.sm },
  toolHead: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.sm,
    minHeight: 24,
  },
  toolName: { flex: 1, fontSize: 13, lineHeight: 18 },
  meta: { fontSize: 13, lineHeight: 18 },
  box: {
    borderWidth: StyleSheet.hairlineWidth,
    borderRadius: radius.control,
    paddingVertical: space.xs,
    overflow: 'hidden',
  },
  mono: {
    fontFamily: 'monospace',
    fontSize: 12,
    lineHeight: 20,
    paddingHorizontal: space.sm,
  },
});
