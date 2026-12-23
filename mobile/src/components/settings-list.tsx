import Constants from 'expo-constants';
import type { Href } from 'expo-router';
import { Pressable, ScrollView, StyleSheet, Text, View } from 'react-native';

import { Icon, type IconName } from '@/components/icon';
import { OfflineBanner } from '@/components/offline-banner';
import { goBack, open } from '@/layout/go';
import { Page, PageHead } from '@/layout/page';
import { usePanes } from '@/layout/panes';
import { useAccount } from '@/rift/session';
import { radius, shadow, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

export const appVersion = Constants.expoConfig?.version ?? '';

type Setting = { id: string; name: string; icon: IconName; value?: string };

const settings: Setting[] = [
  { id: 'devices', name: '登录过的设备', icon: 'monitor' },
  { id: 'about', name: '关于', icon: 'info', value: appVersion },
];

// SettingsList is what can be set: a page of its own, or the list beside one.
export function SettingsList() {
  const c = usePalette();
  const { split, setting } = usePanes();
  const me = useAccount()?.account;
  // Beside the list there is always one open, the account when none was chosen.
  const at = split ? (setting ?? 'account') : undefined;
  const name = me?.display_name || me?.login || '';
  const go = (id: string) => {
    if (id !== setting) open(`/settings/${id}` as Href, split);
  };
  return (
    <Page as="list">
      <PageHead title="设置" back={{ go: goBack }} />
      <ScrollView contentContainerStyle={styles.body}>
        <OfflineBanner />
        <Pressable
          accessibilityRole="link"
          accessibilityLabel={`账号，${name}`}
          accessibilityState={{ selected: at === 'account' }}
          onPress={() => go('account')}
          style={({ pressed }) => [
            styles.card,
            {
              backgroundColor:
                pressed || at === 'account' ? c.selected : c.surface,
              boxShadow: at === 'account' ? undefined : shadow.card,
            },
          ]}
        >
          <View style={[styles.face, { backgroundColor: c.cta }]}>
            <Text style={[styles.letter, { color: c.ctaText }]}>
              {[...name][0]?.toUpperCase() ?? ''}
            </Text>
          </View>
          <View style={styles.words}>
            <Text numberOfLines={1} style={[styles.name, { color: c.text }]}>
              {name || '—'}
            </Text>
            <Text style={[styles.value, { color: c.textTertiary }]}>
              {me?.is_admin ? '管理员' : '账号'}
            </Text>
          </View>
          {!split && <Icon name="chevron" size={17} color={c.textTertiary} />}
        </Pressable>
        {settings.map((s) => (
          <Pressable
            key={s.id}
            accessibilityRole="link"
            accessibilityState={{ selected: at === s.id }}
            onPress={() => go(s.id)}
            style={({ pressed }) => [
              styles.row,
              (pressed || at === s.id) && { backgroundColor: c.selected },
            ]}
          >
            <Icon name={s.icon} size={21} color={c.textSecondary} />
            <Text style={[styles.label, { color: c.text }]}>{s.name}</Text>
            {!!s.value && (
              <Text style={[styles.value, { color: c.textTertiary }]}>
                {s.value}
              </Text>
            )}
            {!split && <Icon name="chevron" size={17} color={c.textTertiary} />}
          </Pressable>
        ))}
      </ScrollView>
    </Page>
  );
}

const styles = StyleSheet.create({
  body: {
    paddingHorizontal: 20,
    paddingTop: space.sm,
    paddingBottom: space.xl,
  },
  card: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 14,
    padding: 14,
    marginBottom: 14,
    borderRadius: 20,
  },
  face: {
    width: 44,
    height: 44,
    borderRadius: radius.pill,
    alignItems: 'center',
    justifyContent: 'center',
  },
  letter: { fontSize: 20, lineHeight: 26, fontWeight: '700' },
  words: { flex: 1, minWidth: 0 },
  name: { fontSize: 17, lineHeight: 24, fontWeight: '600' },
  row: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 14,
    minHeight: 54,
    paddingHorizontal: space.md,
    marginHorizontal: -space.md,
    borderRadius: 14,
  },
  label: { flex: 1, fontSize: 16, lineHeight: 22, fontWeight: '500' },
  value: { fontSize: 14, lineHeight: 20 },
});
