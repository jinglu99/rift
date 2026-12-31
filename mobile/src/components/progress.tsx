import { hourText } from '@shared/format';
import {
  type listed,
  type Mark,
  type Passed,
  type ProgressBlock,
  progressLine,
} from '@shared/progress';
import { Fragment, type ReactNode } from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';

import { TaskButton } from '@/components/bosses';
import { Icon } from '@/components/icon';
import { colors, radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// Progress is the line for what a boss did on its own that asks nothing of the user (decision 0290): how many turns that
// were and what the last came to, then each of them, and all of one on a tap.
export function Progress(props: {
  block: ProgressBlock;
  device: string;
  open: boolean;
  onToggle(): void;
  // What of it shows once it is open, and more of it.
  list: ReturnType<typeof listed>;
  onEarlier(): void;
  // The turns shown in full, by the event that ended each.
  whole: ReadonlySet<number>;
  onWhole(seq: number): void;
  // All of a turn, as it was said.
  all(t: Passed): ReactNode;
}) {
  const c = usePalette();
  const { block, open, whole, list } = props;
  const line = progressLine(block);
  return (
    <View style={[styles.box, { backgroundColor: c.fill }]}>
      <Pressable
        accessibilityRole="button"
        accessibilityLabel={`进展，${line}`}
        accessibilityState={{ expanded: open }}
        onPress={props.onToggle}
        style={styles.head}
      >
        <Icon name="activity" size={16} color={c.textSecondary} />
        <Text
          numberOfLines={1}
          style={[styles.text, styles.words, { color: c.textSecondary }]}
        >
          <Text style={styles.name}>进展</Text>
          {`　${line}`}
        </Text>
        <View style={open ? styles.up : styles.down}>
          <Icon name="chevron" size={16} color={c.textTertiary} />
        </View>
      </Pressable>
      {open && (
        <View style={styles.list}>
          {list.earlier && (
            <Pressable
              accessibilityRole="button"
              accessibilityState={{ expanded: list.earlier.open }}
              onPress={props.onEarlier}
              style={[styles.more, { borderTopColor: c.separator }]}
            >
              <Text
                style={[styles.at, styles.words, { color: c.textTertiary }]}
              >
                {list.earlier.text}
              </Text>
              <View style={list.earlier.open ? styles.up : styles.down}>
                <Icon name="chevron" size={14} color={c.textTertiary} />
              </View>
            </Pressable>
          )}
          {list.days.map(({ day, turns }) => (
            <Fragment key={turns[0].seq}>
              {day !== '' && (
                <Text
                  style={[
                    styles.day,
                    { color: c.textTertiary, borderTopColor: c.separator },
                  ]}
                >
                  {day}
                </Text>
              )}
              {turns.map((t) => (
                <View
                  key={t.seq}
                  style={[styles.turn, { borderTopColor: c.separator }]}
                >
                  <View style={styles.row}>
                    <Pressable
                      accessibilityRole="button"
                      accessibilityLabel={`${hourText(t.at)}，${t.text}`}
                      accessibilityHint="看这一轮的原文"
                      accessibilityState={{ expanded: whole.has(t.seq) }}
                      onPress={() => props.onWhole(t.seq)}
                      style={({ pressed }) => [
                        styles.said,
                        { opacity: pressed ? 0.5 : 1 },
                      ]}
                    >
                      <Text style={[styles.at, { color: c.textTertiary }]}>
                        {hourText(t.at)}
                      </Text>
                      <Text
                        style={[
                          styles.text,
                          styles.words,
                          { color: c.textSecondary },
                        ]}
                      >
                        {t.text}
                      </Text>
                    </Pressable>
                    <TaskButton ids={t.tasks} device={props.device} />
                  </View>
                  {whole.has(t.seq) && (
                    <View style={styles.all}>{props.all(t)}</View>
                  )}
                </View>
              ))}
            </Fragment>
          ))}
        </View>
      )}
    </View>
  );
}

// Rest is the line behind which a reply about many things keeps all but a few of them.
export function Rest(props: { text: string; onPress(): void }) {
  const c = usePalette();
  return (
    <Pressable
      accessibilityRole="button"
      onPress={props.onPress}
      style={[
        styles.rest,
        { backgroundColor: c.surface, borderColor: c.separator },
      ]}
    >
      <View style={[styles.halo, { backgroundColor: c.ring }]}>
        <View
          style={[styles.dot, { backgroundColor: colors.status.awaiting }]}
        />
      </View>
      <Text style={[styles.restText, styles.words, { color: c.text }]}>
        {props.text}
      </Text>
      <View style={styles.down}>
        <Icon name="chevron" size={16} color={c.textTertiary} />
      </View>
    </Pressable>
  );
}

// Marked says why the user hears of what a boss says of its own accord, in place of its face.
export function Marked({ mark }: { mark: Mark }) {
  const c = usePalette();
  const color = mark.bad ? c.textError : c.textAwaiting;
  return (
    <View style={styles.mark}>
      {mark.bad ? (
        <Icon name="alert" size={16} color={color} />
      ) : (
        <View style={[styles.halo, { backgroundColor: c.ring }]}>
          <View
            style={[styles.dot, { backgroundColor: colors.status.awaiting }]}
          />
        </View>
      )}
      <Text style={[styles.markText, { color }]}>{mark.text}</Text>
    </View>
  );
}

const styles = StyleSheet.create({
  box: { borderRadius: radius.control },
  head: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.sm,
    minHeight: 48,
    paddingHorizontal: space.md,
  },
  words: { flex: 1, minWidth: 0 },
  text: { fontSize: 14, lineHeight: 20 },
  name: { fontWeight: '600' },
  down: { transform: [{ rotate: '90deg' }] },
  up: { transform: [{ rotate: '-90deg' }] },
  list: { paddingHorizontal: space.md, paddingBottom: space.xs },
  turn: { borderTopWidth: StyleSheet.hairlineWidth },
  row: { flexDirection: 'row', alignItems: 'center', gap: space.md },
  said: {
    flex: 1,
    minWidth: 0,
    flexDirection: 'row',
    gap: space.md,
    minHeight: 44,
    paddingVertical: space.md,
  },
  at: {
    fontSize: 13,
    lineHeight: 20,
    minWidth: 38,
    fontVariant: ['tabular-nums'],
  },
  more: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.md,
    minHeight: 44,
    borderTopWidth: StyleSheet.hairlineWidth,
  },
  day: {
    paddingTop: space.md,
    fontSize: 13,
    lineHeight: 18,
    fontWeight: '500',
    borderTopWidth: StyleSheet.hairlineWidth,
  },
  rest: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.sm,
    minHeight: 48,
    marginHorizontal: -space.sm,
    paddingHorizontal: 15,
    borderWidth: 1,
    borderRadius: 18,
  },
  restText: { fontSize: 15, lineHeight: 21, fontWeight: '500' },
  all: { gap: space.md, paddingTop: space.xs, paddingBottom: space.md },
  mark: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.sm,
    marginTop: 6,
    marginBottom: -2,
  },
  halo: {
    width: 16,
    height: 16,
    borderRadius: radius.pill,
    alignItems: 'center',
    justifyContent: 'center',
  },
  dot: { width: 8, height: 8, borderRadius: radius.pill },
  markText: { fontSize: 14, lineHeight: 20, fontWeight: '600' },
});
