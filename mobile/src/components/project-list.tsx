import { parted } from '@shared/mention';
import { noOffer, type Offer, offerSays } from '@shared/projectref';
import { useState } from 'react';
import {
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  TextInput,
  View,
} from 'react-native';

import { Button } from '@/components/button';
import { Icon } from '@/components/icon';
import { ProjectIcon } from '@/components/project-icon';
import { Sheet } from '@/components/sheet';
import { TextButton } from '@/components/text-button';
import type { useMention } from '@/rift/use-mention';
import type { Offers } from '@/rift/use-offers';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

function Found({ name, q }: { name: string; q: string }) {
  const [before, found, after] = parted(name, q);
  return (
    <>
      {before}
      {!!found && <Text style={styles.found}>{found}</Text>}
      {after}
    </>
  );
}

// ProjectList is what a "#" can become: the user's projects and project groups, and with a name also what is in them
// (decision 0294).
export function ProjectList(props: {
  mention: ReturnType<typeof useMention>;
  its: Offers;
}) {
  const c = usePalette();
  const { mark, q, selected, refer, group, into } = props.mention;
  const rows = props.mention.rows.projects;
  const { whose, away } = props.its;
  if (mark !== '#') return null;
  if (group)
    return (
      <RepoSheet
        group={group}
        onPick={(some) => refer(group, some)}
        onClose={() => into(null)}
      />
    );
  if (rows.length === 0) {
    const none = noOffer(q, away);
    return (
      <View accessibilityLabel="引用项目" style={styles.none}>
        <Text style={[styles.name, { color: c.text }]}>{none.text}</Text>
        {!!none.note && (
          <Text style={[styles.about, { color: c.textTertiary }]}>
            {none.note}
          </Text>
        )}
      </View>
    );
  }
  const mixed = rows.some((o) => o.of);
  return (
    <ScrollView
      accessibilityLabel="引用项目"
      keyboardShouldPersistTaps="handled"
      style={styles.list}
    >
      {rows.map((o, i) => {
        const text = offerSays(o, { ...whose, mixed });
        return (
          <View
            key={o.key}
            style={[
              styles.row,
              i > 0 && {
                borderTopWidth: StyleSheet.hairlineWidth,
                borderTopColor: c.separator,
              },
              i === selected && { backgroundColor: c.fill },
            ]}
          >
            <Pressable
              accessibilityRole="button"
              accessibilityLabel={`${o.name}，${text}`}
              onPress={() => refer(o)}
              style={({ pressed }) => [
                styles.one,
                { opacity: pressed ? 0.5 : 1 },
              ]}
            >
              <ProjectIcon name={o.name} size={26} />
              <View style={styles.words}>
                <Text
                  numberOfLines={1}
                  style={[styles.name, { color: c.text }]}
                >
                  <Found name={o.name} q={q} />
                </Text>
                <Text style={[styles.about, { color: c.textTertiary }]}>
                  {text}
                </Text>
              </View>
            </Pressable>
            {!!o.repos?.length && (
              <Pressable
                accessibilityRole="button"
                accessibilityLabel={`从${o.name}里自选`}
                hitSlop={6}
                onPress={() => into(o)}
                style={({ pressed }) => [
                  styles.some,
                  { backgroundColor: c.fill, opacity: pressed ? 0.5 : 1 },
                ]}
              >
                <Text style={[styles.someText, { color: c.text }]}>自选</Text>
              </Pressable>
            )}
          </View>
        );
      })}
    </ScrollView>
  );
}

// RepoSheet picks some of the repositories in a project group; all of them are to begin with.
function RepoSheet(props: {
  group: Offer;
  onPick(some: string[]): void;
  onClose(): void;
}) {
  const c = usePalette();
  const { group, onPick, onClose } = props;
  const repos = group.repos ?? [];
  const [on, setOn] = useState<ReadonlySet<string>>(() => new Set(repos));
  const [q, setQ] = useState('');
  const want = q.trim().toLowerCase();
  const rows = repos.filter((r) => r.toLowerCase().includes(want));
  // In the order they are listed, whatever order they were picked in.
  const picked = repos.filter((r) => on.has(r));
  const toggle = (r: string) => {
    const next = new Set(on);
    if (!next.delete(r)) next.add(r);
    setOn(next);
  };
  return (
    <Sheet
      label={`从${group.name}里自选`}
      title={group.name}
      onClose={onClose}
      foot={
        <Button
          label={
            picked.length === repos.length
              ? '加整组'
              : picked.length
                ? `加这 ${picked.length} 个`
                : '先勾一个'
          }
          primary
          disabled={picked.length === 0}
          onPress={() => onPick(picked)}
          style={styles.add}
        />
      }
    >
      <View style={styles.head}>
        <Text
          accessibilityLiveRegion="polite"
          style={[styles.count, { color: c.textTertiary }]}
        >
          {repos.length} 个里选了 {picked.length} 个
        </Text>
        <TextButton label="全选" onPress={() => setOn(new Set(repos))} />
        <TextButton label="全不选" onPress={() => setOn(new Set())} />
      </View>
      <View style={[styles.find, { backgroundColor: c.fill }]}>
        <Icon name="search" size={16} color={c.textTertiary} />
        <TextInput
          accessibilityLabel={`在${group.name}里找`}
          value={q}
          onChangeText={setQ}
          placeholder={`在${group.name}里找`}
          placeholderTextColor={c.textTertiary}
          autoCapitalize="none"
          autoCorrect={false}
          style={[styles.input, { color: c.text }]}
        />
      </View>
      {rows.map((r) => (
        <Pressable
          key={r}
          accessibilityRole="checkbox"
          accessibilityLabel={r}
          accessibilityState={{ checked: on.has(r) }}
          onPress={() => toggle(r)}
          style={({ pressed }) => [
            styles.repo,
            {
              borderTopWidth: StyleSheet.hairlineWidth,
              borderTopColor: c.separator,
              opacity: pressed ? 0.5 : 1,
            },
          ]}
        >
          <View
            style={[
              styles.check,
              on.has(r)
                ? { backgroundColor: c.cta, borderColor: c.cta }
                : { borderColor: c.borderStrong },
            ]}
          >
            {on.has(r) && <Icon name="check" size={13} color={c.ctaText} />}
          </View>
          <Text style={[styles.name, styles.words, { color: c.text }]}>
            <Found name={r} q={q} />
          </Text>
        </Pressable>
      ))}
      {rows.length === 0 && (
        <Text style={[styles.about, styles.none, { color: c.textTertiary }]}>
          没有找到叫「{q.trim()}」的
        </Text>
      )}
    </Sheet>
  );
}

const styles = StyleSheet.create({
  // Four, and part of the next to show that there are more.
  list: { maxHeight: 264, flexGrow: 0 },
  row: { flexDirection: 'row', alignItems: 'center', gap: space.sm },
  one: {
    flex: 1,
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.md,
    minHeight: 60,
    paddingVertical: 6,
  },
  words: { flex: 1, minWidth: 0 },
  name: { fontSize: 16, lineHeight: 22, fontWeight: '500' },
  found: { fontWeight: '700' },
  about: { fontSize: 13, lineHeight: 18 },
  some: {
    justifyContent: 'center',
    minHeight: 36,
    paddingHorizontal: space.md,
    borderRadius: radius.control,
  },
  someText: { fontSize: 14, lineHeight: 20, fontWeight: '500' },
  none: { paddingVertical: space.sm },
  head: { flexDirection: 'row', alignItems: 'center', gap: space.md },
  count: { flex: 1, fontSize: 14, lineHeight: 20 },
  find: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.sm,
    marginVertical: space.sm,
    paddingHorizontal: space.md,
    borderRadius: radius.control,
  },
  input: { flex: 1, minHeight: 44, fontSize: 16 },
  repo: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.md,
    minHeight: 54,
    paddingVertical: 6,
  },
  check: {
    width: 20,
    height: 20,
    borderRadius: 6,
    borderWidth: 1.5,
    alignItems: 'center',
    justifyContent: 'center',
  },
  add: { alignSelf: 'stretch' },
});
