import { labelsOf, pieces, projectAbout } from '@shared/projectref';
import type { Quote } from '@shared/quote';
import { type ReactNode, useState } from 'react';
import { type StyleProp, StyleSheet, Text, type TextStyle } from 'react-native';

import { Sheet } from '@/components/sheet';
import { usePalette } from '@/theme/use-palette';

// useTagged gives an input its text with the names of projects as tags (decision 0294). The brackets around a name stay
// in the text and are only not seen: they are what tells a name from other words. Without a name it is plain text, as
// everywhere else.
export function useTagged(
  text: string,
  labels: string[],
): { value: string } | { children: ReactNode } {
  const c = usePalette();
  const parts = labels.length ? pieces(text, labels) : [];
  if (!parts.some((p) => p.label !== undefined)) return { value: text };
  const hidden = { backgroundColor: c.ref, color: c.ref };
  return {
    children: (
      <Text>
        {parts.map((p) =>
          p.label === undefined ? (
            p.text
          ) : (
            <Text key={p.at}>
              <Text style={[styles.edge, hidden]}>「</Text>
              <Text
                style={[
                  styles.tag,
                  { backgroundColor: c.ref, color: c.refText },
                ]}
              >
                {p.label}
              </Text>
              <Text style={[styles.edge, hidden]}>」</Text>
            </Text>
          ),
        )}
      </Text>
    ),
  };
}

// TagWords is one line of a message with the projects it names as tags.
export function TagWords({ text, quotes }: { text: string; quotes?: Quote[] }) {
  const c = usePalette();
  const labels = labelsOf(quotes);
  if (!labels.length) return text;
  return pieces(text, labels).map((p) =>
    p.label === undefined ? (
      p.text
    ) : (
      <Text
        key={p.at}
        style={[styles.tag, { backgroundColor: c.ref, color: c.refText }]}
      >
        {` ${p.label} `}
      </Text>
    ),
  );
}

// SaidWords is a message in the conversation with the projects it names as tags; a tap on one says which it is and where.
export function SaidWords(props: {
  text: string;
  quotes?: Quote[];
  onLongPress?(): void;
  style: StyleProp<TextStyle>;
}) {
  const c = usePalette();
  const { text, quotes, onLongPress } = props;
  const [open, setOpen] = useState<string | null>(null);
  const labels = labelsOf(quotes);
  return (
    <>
      <Text onLongPress={onLongPress} style={props.style}>
        {pieces(text, labels).map((p) =>
          p.label === undefined ? (
            p.text
          ) : (
            <Text
              key={p.at}
              accessibilityRole="button"
              accessibilityLabel={`项目 ${p.label}`}
              suppressHighlighting
              onPress={() => setOpen(p.label!)}
              onLongPress={onLongPress}
              style={[styles.tag, { backgroundColor: c.ref, color: c.refText }]}
            >
              {` ${p.label} `}
            </Text>
          ),
        )}
      </Text>
      {open !== null && (
        <Sheet
          label={`项目 ${open}`}
          title={open}
          onClose={() => setOpen(null)}
        >
          {projectAbout(quotes, open).map((l, i) => (
            <Text
              key={i}
              selectable
              style={[
                styles.line,
                l.startsWith('路径 ') && styles.mono,
                { color: c.textSecondary },
              ]}
            >
              {l.replace(/^路径 /, '')}
            </Text>
          ))}
        </Sheet>
      )}
    </>
  );
}

const styles = StyleSheet.create({
  tag: { fontWeight: '600' },
  edge: { fontSize: 8 },
  line: { fontSize: 15, lineHeight: 22, paddingVertical: 2 },
  mono: { fontFamily: 'monospace', fontSize: 13 },
});
