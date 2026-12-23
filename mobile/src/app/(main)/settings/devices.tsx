import { ago } from '@shared/devices';
import type { AccountDevice } from '@shared/types';
import { useCallback, useEffect, useState } from 'react';
import { StyleSheet, Text, View } from 'react-native';

import { Button } from '@/components/button';
import { SettingPage } from '@/components/setting-page';
import { Sheet, SheetError } from '@/components/sheet';
import { TextButton } from '@/components/text-button';
import { kindLabel } from '@/rift/account';
import { useSession } from '@/rift/session';
import { useNow } from '@/rift/use-now';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

const errText = (e: unknown) => (e instanceof Error ? e.message : String(e));

export default function AccountDevicesScreen() {
  const c = usePalette();
  const session = useSession();
  const client = session.status === 'ready' ? session.client : null;
  const [list, setList] = useState<AccountDevice[] | null>(null);
  const [online, setOnline] = useState<Set<string>>(new Set());
  const [error, setError] = useState('');
  const [removing, setRemoving] = useState<AccountDevice | null>(null);
  const [failed, setFailed] = useState('');
  const [busy, setBusy] = useState(false);
  const now = useNow();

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

  const remove = async (id: string) => {
    if (!client) return;
    setBusy(true);
    setFailed('');
    try {
      await client.removeDevice(id);
      setRemoving(null);
      await load();
    } catch (e) {
      setFailed(errText(e));
    } finally {
      setBusy(false);
    }
  };
  const status = (d: AccountDevice) =>
    d.current
      ? '这部手机'
      : online.has(d.node_id)
        ? '在线'
        : d.last_seen_at
          ? `${ago(d.last_seen_at, now)}在线`
          : '离线';

  return (
    <SettingPage title="登录过的设备">
      {error !== '' && (
        <Text
          accessibilityRole="alert"
          style={[styles.p, { color: c.textError }]}
        >
          {error}
        </Text>
      )}
      {list === null && !error && (
        <Text style={[styles.p, { color: c.textTertiary }]}>正在读取…</Text>
      )}
      {list?.map((d) => (
        <View
          key={d.device_id}
          accessibilityLabel={d.name}
          style={[styles.row, { borderBottomColor: c.separator }]}
        >
          <View style={styles.words}>
            <Text numberOfLines={1} style={[styles.name, { color: c.text }]}>
              {d.name}
            </Text>
            <Text style={[styles.meta, { color: c.textTertiary }]}>
              {kindLabel(d.kind)}，{status(d)}
            </Text>
          </View>
          {!d.current && (
            <TextButton
              label="移除"
              danger
              onPress={() => {
                setFailed('');
                setRemoving(d);
              }}
            />
          )}
        </View>
      ))}
      {removing && (
        <Sheet
          label={`移除 ${removing.name}`}
          title={`移除 ${removing.name}？`}
          onClose={() => setRemoving(null)}
        >
          <Text style={[styles.p, { color: c.textSecondary }]}>
            移除后，{removing.name}{' '}
            马上和你的其他设备断开，需要重新登录才能再用。
          </Text>
          <SheetError>{failed}</SheetError>
          <View style={styles.pair}>
            <Button
              label="取消"
              onPress={() => setRemoving(null)}
              style={styles.half}
            />
            <Button
              label="确定移除"
              danger
              busy={busy}
              onPress={() => void remove(removing.device_id)}
              style={styles.half}
            />
          </View>
        </Sheet>
      )}
    </SettingPage>
  );
}

const styles = StyleSheet.create({
  p: { fontSize: 15, lineHeight: 22, paddingBottom: space.md },
  row: {
    flexDirection: 'row',
    alignItems: 'center',
    minHeight: 64,
    borderBottomWidth: StyleSheet.hairlineWidth,
  },
  words: { flex: 1, minWidth: 0 },
  name: { fontSize: 16, lineHeight: 23, fontWeight: '500' },
  meta: { fontSize: 13, lineHeight: 18 },
  pair: { flexDirection: 'row', gap: space.sm, paddingTop: space.sm },
  half: { flex: 1 },
});
