import { projectLabels } from '@shared/projects';
import {
  searchSettings,
  type SettingsAt,
  type SettingsCategory,
  visibleCategories,
} from '@shared/settingsnav';
import Constants from 'expo-constants';
import { router } from 'expo-router';
import { useState } from 'react';
import {
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  TextInput,
  View,
} from 'react-native';

import { shownDevices } from '@/components/device-list';
import { Icon, type IconName } from '@/components/icon';
import { OfflineBanner } from '@/components/offline-banner';
import { settingsHref, under } from '@/components/settings/at';
import { goBack, open } from '@/layout/go';
import { Page, PageHead } from '@/layout/page';
import { usePanes } from '@/layout/panes';
import { useAccount } from '@/rift/session';
import { useTaskStore } from '@/rift/tasks';
import { radius, shadow, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

export const appVersion = Constants.expoConfig?.version ?? '';

const icons: Record<SettingsCategory, IconName> = {
  general: 'settings',
  appearance: 'font',
  projects: 'folder',
  sessions: 'messages',
  devices: 'monitor',
  agents: 'tool',
  bosses: 'plan',
  providers: 'cloud',
  envvars: 'key',
  memory: 'bookmark',
  account: 'user',
  users: 'users',
  about: 'info',
};

// SettingsList is what can be set, as on the desktop: a page of its own, or the list beside one.
export function SettingsList() {
  const c = usePalette();
  const { split, setting } = usePanes();
  const { devices, projects, deviceName } = useTaskStore();
  const me = useAccount()?.account;
  const admin = !!me?.is_admin;
  const [query, setQuery] = useState('');
  // Beside the list there is always one open, the account when none was chosen.
  const at = split
    ? setting
      ? (under[setting] ?? setting)
      : 'account'
    : undefined;
  const name = me?.display_name || me?.login || '';
  const go = (to: SettingsAt) => {
    // One that a setting led to lies on top of that.
    if (split && setting && under[setting]) router.back();
    open(settingsHref(to), split);
  };
  const found = searchSettings(query, {
    client: 'phone',
    admin,
    projects: Object.entries(projects).flatMap(([device, list]) => {
      const labels = projectLabels(list ?? []);
      return (list ?? []).map((p) => ({
        device,
        path: p.path,
        name: labels.get(p.path) ?? p.name,
        where: deviceName(device),
      }));
    }),
    devices: shownDevices(devices).map((d) => ({
      id: d.info.device_id,
      name: d.info.name || d.info.device_id,
    })),
  });
  return (
    <Page as="list">
      <PageHead title="设置" back={{ go: goBack }} />
      <ScrollView
        keyboardShouldPersistTaps="handled"
        contentContainerStyle={styles.body}
      >
        <OfflineBanner />
        <View style={[styles.search, { backgroundColor: c.fill }]}>
          <Icon name="search" size={18} color={c.textTertiary} />
          <TextInput
            accessibilityLabel="搜索设置"
            placeholder="搜索设置、项目和设备"
            placeholderTextColor={c.textTertiary}
            autoCapitalize="none"
            autoCorrect={false}
            value={query}
            onChangeText={setQuery}
            style={[styles.input, { color: c.text }]}
          />
          {query !== '' && (
            <Pressable
              accessibilityRole="button"
              accessibilityLabel="清除"
              hitSlop={10}
              onPress={() => setQuery('')}
            >
              <Icon name="close" size={17} color={c.textTertiary} />
            </Pressable>
          )}
        </View>
        {query.trim() !== '' ? (
          <>
            {found.length === 0 && (
              <Text style={[styles.none, { color: c.textTertiary }]}>
                没有找到。换个说法试试，比如“密码”“代理”“模型”。
              </Text>
            )}
            {found.map((r) => (
              <Pressable
                key={`${r.label} ${JSON.stringify(r.at)}`}
                accessibilityRole="link"
                accessibilityLabel={`${r.label}，${r.detail}`}
                onPress={() => go(r.at)}
                style={({ pressed }) => [
                  styles.row,
                  pressed && { backgroundColor: c.selected },
                ]}
              >
                <View style={styles.words}>
                  <Text style={[styles.label, { color: c.text }]}>
                    {r.label}
                  </Text>
                  <Text style={[styles.value, { color: c.textTertiary }]}>
                    {r.detail}
                  </Text>
                </View>
                <Icon name="chevron" size={17} color={c.textTertiary} />
              </Pressable>
            ))}
          </>
        ) : (
          <>
            <Pressable
              accessibilityRole="link"
              accessibilityLabel={`账号，${name}`}
              accessibilityState={{ selected: at === 'account' }}
              onPress={() => at !== 'account' && go({ cat: 'account' })}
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
                <Text
                  numberOfLines={1}
                  style={[styles.name, { color: c.text }]}
                >
                  {name || '—'}
                </Text>
                <Text style={[styles.value, { color: c.textTertiary }]}>
                  {admin ? '管理员' : '账号'}
                </Text>
              </View>
              {!split && (
                <Icon name="chevron" size={17} color={c.textTertiary} />
              )}
            </Pressable>
            {visibleCategories(admin, 'phone')
              .filter((s) => s.id !== 'account')
              .map((s, i, all) => (
                <Pressable
                  key={s.id}
                  accessibilityRole="link"
                  accessibilityLabel={s.label}
                  accessibilityState={{ selected: at === s.id }}
                  onPress={() => at !== s.id && go({ cat: s.id })}
                  style={({ pressed }) => [
                    styles.row,
                    i > 0 && s.group !== all[i - 1].group && styles.apart,
                    (pressed || at === s.id) && {
                      backgroundColor: c.selected,
                    },
                  ]}
                >
                  <Icon name={icons[s.id]} size={21} color={c.textSecondary} />
                  <Text style={[styles.label, styles.fill, { color: c.text }]}>
                    {s.label}
                  </Text>
                  {s.id === 'about' && (
                    <Text style={[styles.value, { color: c.textTertiary }]}>
                      {appVersion}
                    </Text>
                  )}
                  {(!split || s.id === 'devices') && (
                    <Icon name="chevron" size={17} color={c.textTertiary} />
                  )}
                </Pressable>
              ))}
          </>
        )}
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
  search: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
    minHeight: 46,
    marginBottom: 14,
    paddingHorizontal: 14,
    borderRadius: radius.container,
  },
  input: { flex: 1, fontSize: 16, paddingVertical: space.sm },
  none: { fontSize: 15, lineHeight: 22, paddingVertical: space.md },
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
  fill: { flex: 1 },
  name: { fontSize: 17, lineHeight: 24, fontWeight: '600' },
  row: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 14,
    minHeight: 54,
    paddingVertical: space.xs,
    paddingHorizontal: space.md,
    marginHorizontal: -space.md,
    borderRadius: 14,
  },
  apart: { marginTop: 14 },
  label: { fontSize: 16, lineHeight: 22, fontWeight: '500' },
  value: { fontSize: 14, lineHeight: 20 },
});
