import {
  type SaidFor,
  type Foot,
  laterParts,
  laterText,
  replyParts,
} from '@shared/bossreply';
import type { Mark } from '@shared/progress';
import type { Quote } from '@shared/quote';
import { hideTasks } from '@shared/tasklink';
import type { AskedWords, Avatar } from '@shared/types';
import { type ReactNode, useMemo } from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';

import { Face, TaskButton } from '@/components/bosses';
import { Icon } from '@/components/icon';
import { RightClick } from '@/components/input-view';
import type { Held } from '@/components/message-menu';
import { Marked, Rest } from '@/components/progress';
import { AskedCards, QuoteButton } from '@/components/quotes';
import { Markdown } from '@/markdown/markdown';
import { useSized } from '@/theme/look';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

export type Speaker = { name: string; avatar?: Avatar };

// BossReply is what a boss says in one go: each thing it reports in a bubble of its own (decision 0239).
export function BossReply(props: {
  text: string;
  device: string;
  cursor?: string;
  // Who speaks, where that has to be said.
  speaker?: Speaker;
  // Why the user hears of it, which stands in place of who speaks.
  mark?: Mark;
  // Puts all but a few of many things behind a line, which shows the rest.
  onRest?(): void;
  // Quotes all of it, or a part.
  onQuote?(part?: string): void;
  onHold?(h: Held): void;
  // What the user had asked for, and the way to where they did.
  asks?: SaidFor;
  taskId?: string;
  onOpen?(q: Quote): void;
}) {
  const c = usePalette();
  const sized = useSized();
  const { text, speaker, onQuote, onHold, asks } = props;
  const cut = useMemo(() => replyParts(text), [text]);
  const lead = cut ? cut.lead : text;
  const later = props.onRest && cut ? laterParts(cut.parts) : undefined;
  const asked = (words?: AskedWords[]) =>
    words && (
      <AskedCards
        words={words}
        home={{ device: props.device, id: props.taskId ?? '' }}
        onOpen={props.onOpen}
      />
    );
  // Held, a bubble offers what is in it.
  const hold = (part?: string) =>
    onHold &&
    (() =>
      onHold({
        text: hideTasks(part ?? text),
        quote: onQuote && ((piece) => onQuote(piece ?? part)),
      }));
  return (
    <View style={styles.reply}>
      {props.mark && <Marked mark={props.mark} />}
      {speaker && !props.mark && (
        <View
          accessible
          accessibilityLabel={`${speaker.name}说`}
          style={styles.who}
        >
          <Face name={speaker.name} avatar={speaker.avatar} size={22} />
          <Text style={[styles.name, { color: c.text }]}>{speaker.name}</Text>
        </View>
      )}
      {(!!lead.trim() || (!cut && !!props.cursor)) && (
        <Bubble onHold={hold(cut ? lead : undefined)}>
          {asked(asks?.all)}
          <Markdown
            text={hideTasks(lead)}
            cursor={cut ? undefined : props.cursor}
          />
        </Bubble>
      )}
      {cut?.parts.map((p, i) =>
        later?.has(i) ? null : (
          <Bubble key={i} label={p.title} onHold={hold(p.text)}>
            {asked(asks?.parts?.[i])}
            <View style={styles.head}>
              <Text
                accessibilityRole="header"
                style={[styles.title, sized(16, 24), { color: c.text }]}
              >
                {p.title}
              </Text>
              {onQuote && (
                <QuoteButton
                  label="引用这一件"
                  onPress={() => onQuote(p.text)}
                />
              )}
              <TaskButton ids={p.ids} device={props.device} />
            </View>
            {(p.body !== '' || i === cut.parts.length - 1) && (
              <Markdown
                text={hideTasks(p.body)}
                cursor={i === cut.parts.length - 1 ? props.cursor : undefined}
              />
            )}
          </Bubble>
        ),
      )}
      {cut && !!later?.size && props.onRest && (
        <Rest text={laterText(cut.parts, later)} onPress={props.onRest} />
      )}
    </View>
  );
}

function Bubble(props: {
  label?: string;
  onHold?(): void;
  children: ReactNode;
}) {
  const c = usePalette();
  return (
    <RightClick onMenu={props.onHold}>
      <Pressable
        accessible={false}
        accessibilityLabel={props.label}
        disabled={!props.onHold}
        onLongPress={props.onHold}
        style={[
          styles.bubble,
          { backgroundColor: c.surface, borderColor: c.separator },
        ]}
      >
        {props.children}
      </Pressable>
    </RightClick>
  );
}

// BossFoot is what the line at the end of a turn of a boss leads on to.
export function BossFoot(props: {
  foot: Foot;
  device: string;
  busy: boolean;
  onQuote(): void;
}) {
  const c = usePalette();
  const { foot, busy } = props;
  return (
    <>
      <Pressable
        accessibilityRole="button"
        accessibilityLabel={foot.several ? '引用全部' : '引用这次回复'}
        accessibilityState={{ disabled: busy }}
        disabled={busy}
        hitSlop={12}
        onPress={props.onQuote}
        style={({ pressed }) => [
          styles.quote,
          { opacity: pressed || busy ? 0.5 : 1 },
        ]}
      >
        <Icon name="quote" size={16} color={c.textTertiary} />
        <Text style={[styles.act, { color: c.textSecondary }]}>
          {foot.several ? '引用全部' : '引用'}
        </Text>
      </Pressable>
      {!!foot.task && <TaskButton ids={[foot.task]} device={props.device} />}
    </>
  );
}

const styles = StyleSheet.create({
  reply: { gap: 10 },
  who: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.sm,
    marginTop: 6,
    marginBottom: -2,
  },
  name: { fontSize: 14, lineHeight: 20, fontWeight: '600' },
  // A little wider than the rest, so that the words are hardly any narrower.
  bubble: {
    marginHorizontal: -space.sm,
    paddingTop: 13,
    paddingBottom: 14,
    paddingHorizontal: 15,
    borderWidth: 1,
    borderRadius: 18,
  },
  head: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.xs,
    marginBottom: space.xs,
  },
  title: { flex: 1, minWidth: 0, fontWeight: '600' },
  quote: { flexDirection: 'row', alignItems: 'center', gap: 5 },
  act: { fontSize: 14, lineHeight: 20, fontWeight: '500' },
});
