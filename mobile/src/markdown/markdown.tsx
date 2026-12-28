import {
  copySide,
  diffLines,
  diffSide,
  otherView,
  viewSwitch,
} from '@shared/diffblock';
import { attachmentId, projectImagePath, unseenImage } from '@shared/mdimage';
import type { Kind, PathRef } from '@shared/pathlinks';
import type { ImageSource } from 'expo-image';
import { type ReactNode, useMemo, useState } from 'react';
import { Linking, Pressable, StyleSheet, Text, View } from 'react-native';

import { Icon } from '@/components/icon';
import { SideBySide } from '@/components/side-by-side';
import { SideScroll } from '@/components/side-scroll';
import { copy } from '@/components/toast';
import { useDiffView } from '@/rift/diff-view';
import { radius, space } from '@/theme/tokens';
import { useSized } from '@/theme/look';
import { usePalette } from '@/theme/use-palette';

import { useFound, useMedia } from './context';
import { TaskImage } from './task-image';
import { type Block, type Inline, parse } from './parse';
import { withPaths } from './paths';
import { plain } from './plain';

type Open = (url: string) => void;

const openUrl: Open = (url) => void Linking.openURL(url);

// Markdown renders an agent reply; only web links and paths of the project open, raw HTML shows as text, and images come
// from the task or its project, never from the network.
export function Markdown(props: {
  text: string;
  // Appended to the last paragraph while the reply is still streaming.
  cursor?: string;
  open?: Open;
}) {
  const media = useMedia();
  const workdir = media?.workdir;
  const doc = useMemo(() => {
    const doc = parse(props.text);
    return workdir ? withPaths(doc, workdir) : doc;
  }, [props.text, workdir]);
  const open = props.open ?? media?.openUrl ?? openUrl;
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

function PathText(props: { to: PathRef; children: ReactNode }) {
  const media = useMedia();
  const { to } = props;
  const open = media?.openPath;
  const kind = useFound<Kind | null>(
    open ? to.rel : '',
    media?.gen ?? 0,
    media?.exists.peek,
    media?.exists.check,
  );
  if (!open || !kind || (to.dir && kind !== 'dir'))
    return <Text>{props.children}</Text>;
  return (
    <Text
      accessibilityRole="link"
      onPress={() => open({ ...to, kind })}
      style={styles.link}
    >
      {props.children}
    </Text>
  );
}

function Picture(props: { url: string; alt: string; mentioned?: boolean }) {
  const c = usePalette();
  const sized = useSized();
  const media = useMedia();
  const aid = attachmentId(props.url);
  const rel = aid || !media ? '' : projectImagePath(props.url, media.workdir);
  const from = aid ? media?.attached : media?.images;
  const data = useFound<string | null>(
    aid || rel,
    aid ? 0 : (media?.gen ?? 0),
    from?.peek,
    from?.load,
  );
  const [shape, setShape] = useState(0);
  const [failed, setFailed] = useState(false);
  const source: ImageSource | undefined = data ? { uri: data } : undefined;
  if (!source || failed)
    return props.mentioned ? null : (
      <Text style={[sized(16, 26), { color: c.text }]}>
        {aid && from && (failed || data === null)
          ? unseenImage(props.alt, from.why?.(aid) ?? '')
          : props.alt}
      </Text>
    );
  const name = props.alt || rel || '图片';
  return (
    <Pressable
      accessibilityRole="imagebutton"
      accessibilityLabel={`查看 ${name}`}
      onPress={() => media?.openImage(name, source)}
      style={({ pressed }) => [{ opacity: pressed ? 0.7 : 1 }]}
    >
      <TaskImage
        source={source}
        contentFit="contain"
        contentPosition="left"
        onError={() => setFailed(true)}
        onLoad={({ source: s }) => setShape(s.height ? s.width / s.height : 0)}
        style={[
          styles.picture,
          shape ? { aspectRatio: shape } : { height: 160 },
        ]}
      />
    </Pressable>
  );
}

function Spans({ nodes, open }: { nodes: Inline[]; open: Open }): ReactNode {
  const c = usePalette();
  const sized = useSized();
  return nodes.map((n, i) => {
    switch (n.kind) {
      case 'text':
        return n.text;
      case 'br':
        return '\n';
      case 'code':
        return (
          <Text
            key={i}
            style={[
              styles.icode,
              { fontSize: sized(14, 0).fontSize, backgroundColor: c.code },
            ]}
          >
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
      case 'image':
        return n.alt;
      case 'path':
        return (
          <PathText key={i} to={n.ref}>
            <Spans nodes={n.children} open={open} />
          </PathText>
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

function CopyButton(props: { label: string; text: string }) {
  const c = usePalette();
  if (!props.text.trim()) return null;
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={props.label}
      hitSlop={8}
      onPress={() => void copy(props.text)}
      style={({ pressed }) => [
        styles.copy,
        { backgroundColor: c.code, opacity: pressed ? 0.5 : 1 },
      ]}
    >
      <Icon name="copy" size={16} color={c.textTertiary} />
    </Pressable>
  );
}

// Code is a block of code; one that shows a change has what went and what came in its colors.
function Code(props: { text: string; lang: string; cursor?: string }) {
  const c = usePalette();
  const sized = useSized();
  const { view, setView } = useDiffView();
  const font = [styles.mono, sized(13, 20), { color: c.text }];
  const diff = diffLines(props.text, props.lang);
  const act = (label: string, onPress: () => void) => (
    <Pressable
      key={label}
      accessibilityRole="button"
      onPress={onPress}
      style={({ pressed }) => [styles.act, { opacity: pressed ? 0.5 : 1 }]}
    >
      <Text style={[styles.actText, { color: c.textSecondary }]}>{label}</Text>
    </Pressable>
  );
  return (
    <View style={[styles.code, { backgroundColor: c.code }]}>
      {diff && view === 'two' ? (
        // Clear of the button above it.
        <View style={styles.two}>
          <SideBySide lines={diff} font={font} />
          {props.cursor ? <Text style={font}>{props.cursor}</Text> : null}
        </View>
      ) : (
        <SideScroll
          contentContainerStyle={diff ? styles.diffIn : styles.codeIn}
        >
          {diff ? (
            <View style={styles.diff}>
              {diff.map((l, i) => (
                <Text
                  key={i}
                  selectable
                  style={[
                    font,
                    styles.diffLine,
                    l.mark === '+' && { backgroundColor: c.diffAdd },
                    l.mark === '-' && { backgroundColor: c.diffDel },
                    l.mark === '@' && { color: c.textTertiary },
                  ]}
                >
                  {l.mark === '@' ? '' : `${l.mark === '-' ? '−' : l.mark} `}
                  {l.text}
                  {i === diff.length - 1 ? props.cursor : ''}
                </Text>
              ))}
            </View>
          ) : (
            <Text selectable style={font}>
              {props.text}
              {props.cursor}
            </Text>
          )}
        </SideScroll>
      )}
      <CopyButton label="复制代码" text={props.text} />
      {diff && (
        <View style={[styles.acts, { borderTopColor: c.separator }]}>
          {act(viewSwitch[view], () => setView(otherView(view)))}
          {copySide.map(([side, label]) => {
            const text = diffSide(diff, side);
            return text.trim() ? act(label, () => void copy(text)) : null;
          })}
        </View>
      )}
    </View>
  );
}

const headingSize = [22, 20, 18, 17, 16, 16];

function BlockView(props: {
  block: Block;
  open: Open;
  cursor?: string;
  // It stands in a quote.
  quoted?: boolean;
}): ReactNode {
  const c = usePalette();
  const { block: b, open } = props;
  const sized = useSized();
  const text = { color: c.text };
  const para = sized(16, 26);
  switch (b.kind) {
    case 'heading':
      return (
        <Text
          accessibilityRole="header"
          style={[
            styles.heading,
            text,
            sized(headingSize[b.level - 1], headingSize[b.level - 1] + 8),
          ]}
        >
          <Spans nodes={b.text} open={open} />
          {props.cursor}
        </Text>
      );
    case 'para':
      return (
        <Text style={[para, text]}>
          <Spans nodes={b.text} open={open} />
          {props.cursor}
        </Text>
      );
    case 'code':
      return <Code text={b.text} lang={b.lang} cursor={props.cursor} />;
    case 'image':
      return <Picture {...b} />;
    case 'hr':
      return <View style={[styles.hr, { backgroundColor: c.separator }]} />;
    case 'quote':
      return (
        <View style={[styles.quote, { borderLeftColor: c.separator }]}>
          <View style={styles.quoted}>
            {b.blocks.map((x, i) => (
              <BlockView key={i} block={x} open={open} quoted />
            ))}
          </View>
          {/* What it quotes in turn is copied with it. */}
          {!props.quoted && (
            <CopyButton label="复制引用" text={plain(b.blocks)} />
          )}
        </View>
      );
    case 'list':
      return (
        <View style={styles.list}>
          {b.items.map((item, i) => (
            <View key={i} style={styles.item}>
              <Text style={[para, styles.marker, { color: c.textSecondary }]}>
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
        <SideScroll>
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
                    style={[
                      styles.td,
                      sized(14, 20),
                      text,
                      i === 0 && styles.strong,
                    ]}
                  >
                    <Spans nodes={cell} open={open} />
                  </Text>
                ))}
              </View>
            ))}
          </View>
        </SideScroll>
      );
  }
}

const styles = StyleSheet.create({
  doc: { gap: space.md },
  heading: { fontWeight: '700', marginTop: space.xs },
  strong: { fontWeight: '700' },
  em: { fontStyle: 'italic' },
  del: { textDecorationLine: 'line-through' },
  link: { textDecorationLine: 'underline' },
  picture: { maxWidth: '100%', maxHeight: 420, borderRadius: radius.control },
  icode: { fontFamily: 'monospace' },
  code: { borderRadius: radius.control, overflow: 'hidden' },
  copy: {
    position: 'absolute',
    top: 6,
    right: 6,
    padding: 6,
    borderRadius: radius.small,
  },
  codeIn: { padding: space.md },
  diffIn: { paddingVertical: space.md, minWidth: '100%' },
  diff: { flexGrow: 1 },
  diffLine: { paddingHorizontal: space.md },
  two: { paddingTop: 40, paddingBottom: space.md },
  acts: { flexDirection: 'row', borderTopWidth: StyleSheet.hairlineWidth },
  act: {
    flex: 1,
    minHeight: 40,
    alignItems: 'center',
    justifyContent: 'center',
  },
  actText: { fontSize: 13, lineHeight: 18 },
  mono: { fontFamily: 'monospace' },
  hr: { height: StyleSheet.hairlineWidth, marginVertical: space.xs },
  quote: { borderLeftWidth: 3, paddingLeft: space.md },
  // Beside the button, not under it.
  quoted: { gap: space.sm, paddingRight: 32 },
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
  td: { width: 140, padding: space.sm },
});
