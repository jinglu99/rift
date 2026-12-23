import { type ReactNode, useMemo } from 'react';
import { Linking, ScrollView, StyleSheet, Text, View } from 'react-native';

import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

import { type Block, type Inline, parse } from './parse';

type Open = (url: string) => void;

const openUrl: Open = (url) => void Linking.openURL(url);

// Markdown renders an agent reply; only web links open, raw HTML shows as text and images as their alt text.
export function Markdown(props: {
  text: string;
  // Appended to the last paragraph while the reply is still streaming.
  cursor?: string;
  open?: Open;
}) {
  const doc = useMemo(() => parse(props.text), [props.text]);
  const open = props.open ?? openUrl;
  return (
    <View style={styles.doc}>
      {doc.map((b, i) => (
        <BlockView
          key={i}
          block={b}
          open={open}
          cursor={i === doc.length - 1 ? props.cursor : undefined}
        />
      ))}
      {doc.length === 0 && props.cursor ? <Text>{props.cursor}</Text> : null}
    </View>
  );
}

function Spans({ nodes, open }: { nodes: Inline[]; open: Open }): ReactNode {
  const c = usePalette();
  return nodes.map((n, i) => {
    switch (n.kind) {
      case 'text':
        return n.text;
      case 'br':
        return '\n';
      case 'code':
        return (
          <Text key={i} style={[styles.icode, { backgroundColor: c.code }]}>
            {n.text}
          </Text>
        );
      case 'strong':
        return (
          <Text key={i} style={styles.strong}>
            <Spans nodes={n.children} open={open} />
          </Text>
        );
      case 'em':
        return (
          <Text key={i} style={styles.em}>
            <Spans nodes={n.children} open={open} />
          </Text>
        );
      case 'del':
        return (
          <Text key={i} style={styles.del}>
            <Spans nodes={n.children} open={open} />
          </Text>
        );
      case 'link': {
        const url = n.url;
        if (!url)
          return (
            <Text key={i}>
              <Spans nodes={n.children} open={open} />
            </Text>
          );
        return (
          <Text
            key={i}
            accessibilityRole="link"
            onPress={() => open(url)}
            style={styles.link}
          >
            <Spans nodes={n.children} open={open} />
          </Text>
        );
      }
    }
  });
}

const headingSize = [22, 20, 18, 17, 16, 16];

function BlockView(props: {
  block: Block;
  open: Open;
  cursor?: string;
}): ReactNode {
  const c = usePalette();
  const { block: b, open } = props;
  const text = { color: c.text };
  switch (b.kind) {
    case 'heading':
      return (
        <Text
          accessibilityRole="header"
          style={[
            styles.heading,
            text,
            {
              fontSize: headingSize[b.level - 1],
              lineHeight: headingSize[b.level - 1] + 8,
            },
          ]}
        >
          <Spans nodes={b.text} open={open} />
          {props.cursor}
        </Text>
      );
    case 'para':
      return (
        <Text style={[styles.para, text]}>
          <Spans nodes={b.text} open={open} />
          {props.cursor}
        </Text>
      );
    case 'code':
      return (
        <ScrollView
          horizontal
          style={[styles.code, { backgroundColor: c.code }]}
          contentContainerStyle={styles.codeIn}
        >
          <Text selectable style={[styles.mono, { color: c.text }]}>
            {b.text}
            {props.cursor}
          </Text>
        </ScrollView>
      );
    case 'hr':
      return <View style={[styles.hr, { backgroundColor: c.separator }]} />;
    case 'quote':
      return (
        <View style={[styles.quote, { borderLeftColor: c.separator }]}>
          {b.blocks.map((x, i) => (
            <BlockView key={i} block={x} open={open} />
          ))}
        </View>
      );
    case 'list':
      return (
        <View style={styles.list}>
          {b.items.map((item, i) => (
            <View key={i} style={styles.item}>
              <Text
                style={[styles.para, styles.marker, { color: c.textSecondary }]}
              >
                {b.ordered ? `${b.start + i}.` : '•'}
              </Text>
              <View style={styles.itemBody}>
                {item.map((x, j) => (
                  <BlockView
                    key={j}
                    block={x}
                    open={open}
                    cursor={
                      i === b.items.length - 1 && j === item.length - 1
                        ? props.cursor
                        : undefined
                    }
                  />
                ))}
              </View>
            </View>
          ))}
        </View>
      );
    case 'table':
      return (
        <ScrollView horizontal>
          <View style={[styles.table, { borderColor: c.separator }]}>
            {[b.head, ...b.rows].map((row, i) => (
              <View
                key={i}
                style={[
                  styles.tr,
                  { borderColor: c.separator },
                  i === 0 && { backgroundColor: c.fill },
                ]}
              >
                {row.map((cell, j) => (
                  <Text
                    key={j}
                    style={[styles.td, text, i === 0 && styles.strong]}
                  >
                    <Spans nodes={cell} open={open} />
                  </Text>
                ))}
              </View>
            ))}
          </View>
        </ScrollView>
      );
  }
}

const styles = StyleSheet.create({
  doc: { gap: space.md },
  para: { fontSize: 16, lineHeight: 26 },
  heading: { fontWeight: '700', marginTop: space.xs },
  strong: { fontWeight: '700' },
  em: { fontStyle: 'italic' },
  del: { textDecorationLine: 'line-through' },
  link: { textDecorationLine: 'underline' },
  icode: { fontFamily: 'monospace', fontSize: 14 },
  code: { borderRadius: radius.control, flexGrow: 0 },
  codeIn: { padding: space.md },
  mono: { fontFamily: 'monospace', fontSize: 13, lineHeight: 20 },
  hr: { height: StyleSheet.hairlineWidth, marginVertical: space.xs },
  quote: { borderLeftWidth: 3, paddingLeft: space.md, gap: space.sm },
  list: { gap: space.xs },
  item: { flexDirection: 'row', gap: space.sm },
  marker: { minWidth: 16 },
  itemBody: { flex: 1, minWidth: 0, gap: space.xs },
  table: {
    borderWidth: StyleSheet.hairlineWidth,
    borderRadius: radius.control,
    overflow: 'hidden',
  },
  tr: { flexDirection: 'row', borderTopWidth: StyleSheet.hairlineWidth },
  td: { width: 140, padding: space.sm, fontSize: 14, lineHeight: 20 },
});
