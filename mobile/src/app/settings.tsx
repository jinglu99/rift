import { ago } from '@shared/devices';
import type { AccountDevice } from '@shared/types';
import { Redirect } from 'expo-router';
import { useCallback, useEffect, useState } from 'react';
import { ScrollView, StyleSheet, Text, View } from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';

import { OfflineBanner } from '@/components/offline-banner';
import { TextButton } from '@/components/text-button';
import { kindLabel } from '@/rift/account';
import { useSession } from '@/rift/session';
import { colors, radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

export default function SettingsScreen() {
  const c = usePalette();
  const session = useSession();
  const client = session.status === 'ready' ? session.client : null;
  const [list, setList] = useState<AccountDevice[] | null>(null);
  const [online, setOnline] = useState<Set<string>>(new Set());
  const [error, setError] = useState('');
  const [removing, setRemoving] = useState('');
  const [leaving, setLeaving] = useState(false);
  const [busy, setBusy] = useState(false);
  const [now] = useState(() => new Date());

  const load = useCallback(async () => {
    if (!client) return;
    const [mine, seen] = await Promise.allSettled([
      client.myDevices(),
      client.devices(),
    ]);
    if (mine.status === 'fulfilled') setList(mine.value);
    else setError(errText(mine.reason));
    if (seen.status === 'fulfilled')
      setOnline(
        new Set(
          seen.value.filter((d) => d.online).map((d) => d.info.device_id),
        ),
      );
  }, [client]);

  useEffect(() => {
    void load();
  }, [load]);

  if (session.status === 'needs-login') return <Redirect href="/login" />;

  const remove = async (id: string) => {
    if (!client) return;
    setBusy(true);
    setError('');
    try {
      await client.removeDevice(id);
      setRemoving('');
      await load();
    } catch (e) {
      setError(errText(e));
    } finally {
      setBusy(false);
    }
  };

  const logout = async () => {
    setBusy(true);
    setError('');
    try {
      await session.logout();
    } catch (e) {
      setError(errText(e));
      setBusy(false);
    }
  };

  const me = session.account?.account;
  const status = (d: AccountDevice) =>
    d.current
      ? '这部手机'
      : online.has(d.node_id)
        ? '在线'
        : d.last_seen_at
          ? `${ago(d.last_seen_at, now)}在线`
          : '离线';

  return (
    <SafeAreaView style={[styles.root, { backgroundColor: c.bg }]}>
      <Text style={[styles.title, { color: c.text }]}>设置</Text>
      <OfflineBanner />
      <ScrollView contentContainerStyle={styles.scroll}>
        <Text style={[styles.section, { color: c.textSecondary }]}>账号</Text>
        <View
          style={[
            styles.group,
            { backgroundColor: c.surface, borderColor: c.separator },
          ]}
        >
          <View style={styles.row}>
            <Text style={[styles.name, { color: c.text }]}>
              {me?.display_name || me?.login || '—'}
            </Text>
            <Text style={[styles.meta, { color: c.textTertiary }]}>
              登录名 {me?.login ?? '—'}
            </Text>
          </View>
        </View>

        <Text style={[styles.section, { color: c.textSecondary }]}>
          我的设备
        </Text>
        <View
          style={[
            styles.group,
            { backgroundColor: c.surface, borderColor: c.separator },
          ]}
        >
          {list === null && !error && (
            <Text style={[styles.row, styles.meta, { color: c.textTertiary }]}>
              正在读取…
            </Text>
          )}
          {list?.map((d, i) => (
            <View key={d.device_id} accessibilityLabel={d.name}>
              {i > 0 && (
                <View style={[styles.sep, { backgroundColor: c.separator }]} />
              )}
              <View style={[styles.row, styles.deviceRow]}>
                <View style={styles.grow}>
                  <Text style={[styles.name, { color: c.text }]}>{d.name}</Text>
                  <Text style={[styles.meta, { color: c.textTertiary }]}>
                    {kindLabel(d.kind)} · {status(d)}
                  </Text>
                </View>
                {!d.current && removing !== d.device_id && (
                  <TextButton
                    label="移除"
                    danger
                    onPress={() => setRemoving(d.device_id)}
                  />
                )}
              </View>
              {removing === d.device_id && (
                <View style={[styles.row, styles.confirm]}>
                  <Text style={[styles.meta, { color: c.text }]}>
                    移除后，{d.name}{' '}
                    马上和你的其他设备断开，需要重新登录才能再用。
                  </Text>
                  <View style={styles.actions}>
                    <TextButton label="取消" onPress={() => setRemoving('')} />
                    <TextButton
                      label="确定移除"
                      danger
                      disabled={busy}
                      onPress={() => void remove(d.device_id)}
                    />
                  </View>
                </View>
              )}
            </View>
          ))}
        </View>

        {error !== '' && (
          <Text
            accessibilityRole="alert"
            style={[styles.error, { color: colors.status.error }]}
          >
            {error}
          </Text>
        )}

        <View
          style={[
            styles.group,
            { backgroundColor: c.surface, borderColor: c.separator },
          ]}
        >
          {leaving ? (
            <View style={[styles.row, styles.confirm]}>
              <Text style={[styles.meta, { color: c.text }]}>
                退出后，这部手机就用不了你的设备了，需要重新登录。
              </Text>
              <View style={styles.actions}>
                <TextButton label="取消" onPress={() => setLeaving(false)} />
                <TextButton
                  label="确定退出"
                  danger
                  disabled={busy}
                  onPress={() => void logout()}
                />
              </View>
            </View>
          ) : (
            <TextButton
              label="退出登录"
              danger
              onPress={() => setLeaving(true)}
            />
          )}
        </View>
      </ScrollView>
    </SafeAreaView>
  );
}

function errText(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}

const styles = StyleSheet.create({
  root: { flex: 1, paddingHorizontal: space.lg },
  title: {
    fontSize: 30,
    lineHeight: 36,
    fontWeight: '700',
    marginTop: space.sm,
  },
  scroll: { paddingBottom: space.xxl },
  section: {
    fontSize: 13,
    lineHeight: 18,
    fontWeight: '600',
    marginTop: space.xl,
    marginBottom: space.sm,
  },
  group: {
    marginTop: space.sm,
    borderRadius: radius.container,
    borderWidth: StyleSheet.hairlineWidth,
  },
  row: { padding: space.lg },
  deviceRow: { flexDirection: 'row', alignItems: 'center', gap: space.md },
  grow: { flex: 1 },
  sep: { height: StyleSheet.hairlineWidth, marginLeft: space.lg },
  name: { fontSize: 16, lineHeight: 22, fontWeight: '600' },
  meta: { fontSize: 13, lineHeight: 18 },
  confirm: { paddingTop: 0, gap: space.sm },
  actions: { flexDirection: 'row', justifyContent: 'flex-end', gap: space.sm },
  error: { fontSize: 13, lineHeight: 18, marginTop: space.md },
});
