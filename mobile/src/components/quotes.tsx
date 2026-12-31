import { clockTime } from '@shared/format';
import {
  askedQuote,
  partsOf,
  type Quote,
  quoteFrom,
  quoteLook,
  quoteText,
  quoteWhen,
  readable,
} from '@shared/quote';
import { hideTasks } from '@shared/tasklink';
import type { AskedWords } from '@shared/types';
import { Image } from 'expo-image';
import { useState } from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';

import { Button } from '@/components/button';
import { Icon, type IconName } from '@/components/icon';
import { Sheet } from '@/components/sheet';
import { TextButton } from '@/components/text-button';
import { copy } from '@/components/toast';
import { Markdown } from '@/markdown/markdown';
import { useRiftClient } from '@/rift/context';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// Home is the conversation a quote is written in, which has its pictures.
export type Home = { device: string; id: string };

// The sentence itself names the projects.
const inWords = (q: Quote) => q.kind === 'project';

const iconOf = (q: Quote): IconName =>
  q.kind === 'approval'
    ? 'shield-ask'
    : q.chat && q.kind !== 'work'
      ? 'messages'
      : q.kind === 'task'
        ? 'message'
        : 'quote';

function Lines(props: {
  q: Quote;
  home: Home;
  also?: string;
  // How many lines what was said may take.
  lines?: number;
}) {
  const { q, home } = props;
  const c = usePalette();
  const client = useRiftClient();
  const look = quoteLook(q);
  const picture = q.images?.[0];
  const src = picture && client?.attachment(home.device, home.id, picture);
  const meta = [quoteWhen(q, new Date()), look.more, props.also].filter(
    Boolean,
  );
  return (
    <>
      <View style={styles.icon}>
        <Icon name={iconOf(q)} size={16} color={c.textTertiary} />
      </View>
      {src && <Image source={src} contentFit="cover" style={styles.picture} />}
      <View style={styles.words}>
        <Text
          numberOfLines={1}
          style={[styles.small, { color: c.textTertiary }]}
        >
          <Text style={[styles.who, { color: c.textSecondary }]}>
            {quoteFrom(q)}
          </Text>
          {meta.map((m) => ` · ${m}`).join('')}
        </Text>
        <Text
          // What goes along of a whole conversation is to be read in full.
          numberOfLines={q.kind === 'chat' ? 2 : (props.lines ?? 1)}
          style={[
            styles.line,
            look.shape === 'code' && styles.mono,
            { color: c.text },
          ]}
        >
          {look.line}
        </Text>
      </View>
    </>
  );
}

const spoken = (q: Quote) => `引用，${quoteFrom(q)}：${quoteLook(q).line}`;

// QuoteStrip shows what the message being written quotes.
export function QuoteStrip(props: {
  quotes: Quote[];
  home: Home;
  onRemove(i: number): void;
}) {
  const c = usePalette();
  const [open, setOpen] = useState<Quote | null>(null);
  if (props.quotes.every(inWords)) return null;
  return (
    <View accessibilityLabel="要发送的引用" style={styles.list}>
      {props.quotes.map((q, i) =>
        inWords(q) ? null : (
          <View key={i} style={[styles.quote, { backgroundColor: c.fill }]}>
            <Pressable
              accessibilityRole="button"
              accessibilityLabel={spoken(q)}
              accessibilityHint="看全文"
              onPress={() => setOpen(q)}
              style={[styles.open, styles.beside]}
            >
              <Lines q={q} home={props.home} />
            </Pressable>
            <Pressable
              accessibilityRole="button"
              accessibilityLabel="取消引用"
              hitSlop={6}
              onPress={() => props.onRemove(i)}
              style={styles.remove}
            >
              <Icon name="close" size={16} color={c.textSecondary} />
            </Pressable>
          </View>
        ),
      )}
      {open && <QuotedText q={open} onClose={() => setOpen(null)} />}
    </View>
  );
}

// QuoteCards are those of a message that was sent; a tap leads to where it was said.
export function QuoteCards(props: {
  quotes?: Quote[];
  home: Home;
  onOpen?(q: Quote): void;
}) {
  const c = usePalette();
  const quotes = props.quotes?.filter((q) => !inWords(q));
  if (!quotes?.length) return null;
  return (
    <View style={styles.list}>
      {quotes.map((q, i) => (
        <Pressable
          key={i}
          accessibilityRole="button"
          accessibilityLabel={spoken(q)}
          disabled={!props.onOpen}
          onPress={() => props.onOpen?.(q)}
          style={({ pressed }) => [
            styles.quote,
            styles.open,
            { backgroundColor: c.surface, opacity: pressed ? 0.7 : 1 },
          ]}
        >
          <Lines q={q} home={props.home} />
        </Pressable>
      ))}
    </View>
  );
}

// AskedCards is what the user asked for, above what came of it (decision 0257). When they said more, it lists all of that
// first, each leading to where it was said.
export function AskedCards(props: {
  words: AskedWords[];
  home: Home;
  onOpen?(q: Quote): void;
}) {
  const c = usePalette();
  const { words, home } = props;
  const [open, setOpen] = useState(false);
  const several = words.length > 1;
  const folded = several && !open;
  const more = `后来又补充 ${words.length - 1} 句`;
  return (
    <View style={styles.asked}>
      {(folded ? words.slice(0, 1) : words).map((w) => {
        const q = askedQuote(w);
        return (
          <Pressable
            key={w.seq}
            accessibilityRole="button"
            accessibilityLabel={`你说的：${quoteLook(q).line}${folded ? `，${more}` : ''}`}
            accessibilityHint={folded ? '看你说过的每一句' : '看原来的消息'}
            accessibilityState={folded ? { expanded: false } : undefined}
            disabled={!folded && !props.onOpen}
            onPress={() => (folded ? setOpen(true) : props.onOpen?.(q))}
            style={({ pressed }) => [
              styles.quote,
              styles.open,
              { backgroundColor: c.fill, opacity: pressed ? 0.7 : 1 },
            ]}
          >
            <Lines
              q={q}
              home={home}
              also={folded ? more : undefined}
              lines={2}
            />
          </Pressable>
        );
      })}
      {several && open && (
        <TextButton label="收起" onPress={() => setOpen(false)} />
      )}
    </View>
  );
}

// QuotedText is the whole of a quote, as it was when it was quoted; why says what keeps the original from being shown.
// onFile opens the full text that went along with an outline.
export function QuotedText(props: {
  q: Quote;
  why?: string;
  onFile?(): void;
  onClose(): void;
}) {
  const c = usePalette();
  const { q } = props;
  const text = quoteText(q);
  return (
    <Sheet label="引用的内容" title={quoteFrom(q)} onClose={props.onClose}>
      {!!q.at && (
        <Text style={[styles.small, { color: c.textTertiary }]}>
          {clockTime(q.at, new Date())}
        </Text>
      )}
      {!!props.why && (
        <Text
          style={[
            styles.why,
            { backgroundColor: c.fill, color: c.textSecondary },
          ]}
        >
          {props.why}
        </Text>
      )}
      <View style={styles.whole}>
        <Markdown text={text} />
      </View>
      {!!q.file && props.onFile && (
        <TextButton label="看完整原文" onPress={props.onFile} />
      )}
      <TextButton label="复制" onPress={() => void copy(text)} />
    </Sheet>
  );
}

// QuoteButton quotes all of a message, from the line that says when it was.
export function QuoteButton(props: {
  label: string;
  disabled?: boolean;
  onPress(): void;
}) {
  const c = usePalette();
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={props.label}
      accessibilityState={{ disabled: !!props.disabled }}
      disabled={props.disabled}
      onPress={props.onPress}
      style={({ pressed }) => [
        styles.button,
        { opacity: pressed || props.disabled ? 0.5 : 1 },
      ]}
    >
      <Icon name="quote" size={18} color={c.textTertiary} />
    </Pressable>
  );
}

// Parts lets the user point at a piece of a message, as what is selected in a text cannot be read here.
export function Parts(props: { text: string; onPick(part: string): void }) {
  const c = usePalette();
  const [at, setAt] = useState<number | null>(null);
  const parts = partsOf(props.text);
  return (
    <>
      <View accessibilityRole="radiogroup">
        {parts.map((p, i) => (
          <Pressable
            key={i}
            accessibilityRole="radio"
            accessibilityState={{ checked: at === i }}
            accessibilityLabel={readable(p) || hideTasks(p)}
            onPress={() => setAt(i)}
            style={[styles.part, at === i && { backgroundColor: c.fill }]}
          >
            <Mark on={at === i} />
            <Text style={[styles.partText, { color: c.text }]}>
              {(!/^\s*\d+[.)]\s/.test(p) && readable(p)) || hideTasks(p)}
            </Text>
          </Pressable>
        ))}
      </View>
      <Button
        label="引用这一段"
        primary
        disabled={at === null}
        onPress={() => at !== null && props.onPick(parts[at])}
      />
    </>
  );
}

// Mark shows whether something is chosen.
export function Mark({ on }: { on: boolean }) {
  const c = usePalette();
  return (
    <View
      style={[
        styles.mark,
        on
          ? { backgroundColor: c.cta, borderColor: c.cta }
          : { borderColor: c.borderStrong },
      ]}
    >
      {on && <Icon name="check" size={14} color={c.ctaText} />}
    </View>
  );
}

const styles = StyleSheet.create({
  list: { gap: 6, alignSelf: 'stretch' },
  asked: { gap: 6, marginHorizontal: -3, marginBottom: 10 },
  quote: {
    flexDirection: 'row',
    alignItems: 'center',
    borderRadius: radius.control,
  },
  // Only in a row: under each other they would grow as high as the whole conversation.
  beside: { flexGrow: 1, flexShrink: 1, minWidth: 0 },
  open: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
    minHeight: 50,
    paddingVertical: 6,
    paddingHorizontal: space.md,
  },
  icon: { flexShrink: 0 },
  picture: {
    width: 38,
    height: 38,
    flexShrink: 0,
    borderRadius: radius.small,
  },
  words: { flexShrink: 1, minWidth: 0 },
  small: { fontSize: 13, lineHeight: 18 },
  who: { fontWeight: '600' },
  line: { fontSize: 15, lineHeight: 21 },
  mono: { fontFamily: 'monospace', fontSize: 13 },
  remove: {
    width: 44,
    height: 44,
    alignItems: 'center',
    justifyContent: 'center',
  },
  why: {
    marginTop: space.sm,
    padding: space.md,
    borderRadius: radius.control,
    fontSize: 14,
    lineHeight: 20,
  },
  whole: { paddingVertical: space.md },
  // As high as a finger needs, without making the line it is on any higher.
  button: {
    width: 44,
    height: 44,
    marginVertical: -13,
    marginLeft: -space.sm,
    alignItems: 'center',
    justifyContent: 'center',
  },
  part: {
    flexDirection: 'row',
    gap: space.md,
    padding: space.md,
    marginHorizontal: -space.md,
    borderRadius: radius.control,
  },
  partText: { flex: 1, fontSize: 16, lineHeight: 24 },
  mark: {
    width: 22,
    height: 22,
    marginTop: 1,
    alignItems: 'center',
    justifyContent: 'center',
    borderWidth: 1.5,
    borderRadius: radius.pill,
  },
});
