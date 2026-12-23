import { useState } from 'react';
import { StyleSheet, Text, View } from 'react-native';

import { Button } from '@/components/button';
import { Fact, SettingPage } from '@/components/setting-page';
import { Sheet, SheetError } from '@/components/sheet';
import { TextButton } from '@/components/text-button';
import { useSession } from '@/rift/session';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

export function AccountPage() {
  const c = usePalette();
  const session = useSession();
  const [leaving, setLeaving] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const me = session.account?.account;
  const logout = async () => {
    setBusy(true);
    setError('');
    try {
      await session.logout();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
      setBusy(false);
    }
  };
  return (
    <SettingPage title="账号">
      <Fact name="名字" value={me?.display_name || me?.login || '—'} />
      <Fact name="登录名" value={me?.login ?? '—'} />
      <Fact name="服务端" value={session.account?.server_url ?? '—'} />
      <View style={styles.out}>
        <TextButton label="退出登录" danger onPress={() => setLeaving(true)} />
      </View>
      {leaving && (
        <Sheet
          label="退出登录"
          title="退出登录？"
          onClose={() => setLeaving(false)}
        >
          <Text style={[styles.p, { color: c.textSecondary }]}>
            退出后，这部手机就用不了你的设备了，需要重新登录。
          </Text>
          <SheetError>{error}</SheetError>
          <View style={styles.pair}>
            <Button
              label="取消"
              onPress={() => setLeaving(false)}
              style={styles.half}
            />
            <Button
              label="确定退出"
              danger
              busy={busy}
              onPress={() => void logout()}
              style={styles.half}
            />
          </View>
        </Sheet>
      )}
    </SettingPage>
  );
}

const styles = StyleSheet.create({
  out: { flexDirection: 'row', marginTop: space.lg, marginLeft: -space.md },
  p: { fontSize: 15, lineHeight: 22, paddingBottom: space.md },
  pair: { flexDirection: 'row', gap: space.sm, paddingTop: space.sm },
  half: { flex: 1 },
});
