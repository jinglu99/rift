import { Redirect } from 'expo-router';
import { useState } from 'react';
import {
  ScrollView,
  StyleSheet,
  Switch,
  Text,
  TextInput,
  View,
} from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';

import { PrimaryButton } from '@/components/primary-button';
import { TextButton } from '@/components/text-button';
import {
  checkLoginForm,
  emptyLoginForm,
  type LoginForm,
  loginRequest,
  switchFrom,
} from '@/rift/account';
import { nodeErrorMessage } from '@/rift/node';
import { useSession } from '@/rift/session';
import { colors, radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

export default function LoginScreen() {
  const c = usePalette();
  const session = useSession();
  const [form, setForm] = useState<LoginForm>(emptyLoginForm);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  // Set when the node asks before replacing another account's data on this phone.
  const [switching, setSwitching] = useState<{
    from: string;
    form: LoginForm;
  } | null>(null);
  if (session.status === 'ready') return <Redirect href="/" />;

  const set = (patch: Partial<LoginForm>) =>
    setForm((f) => ({ ...f, ...patch }));

  const send = async (f: LoginForm, confirm: boolean) => {
    setBusy(true);
    setError('');
    try {
      await session.login(loginRequest(f, confirm));
      setSwitching(null);
    } catch (e) {
      const from = confirm ? null : switchFrom(e);
      if (from) setSwitching({ from, form: f });
      else {
        setSwitching(null);
        setError(nodeErrorMessage(e));
      }
    } finally {
      setBusy(false);
    }
  };

  const submit = () => {
    const bad = checkLoginForm(form);
    if (bad) {
      setError(bad);
      return;
    }
    const f = form;
    // The password stays only as long as this request needs it.
    set({ password: '' });
    void send(f, false);
  };

  const input = [
    styles.input,
    { color: c.text, backgroundColor: c.surface, borderColor: c.borderStrong },
  ];

  return (
    <SafeAreaView style={[styles.root, { backgroundColor: c.bg }]}>
      <ScrollView
        contentContainerStyle={styles.scroll}
        keyboardShouldPersistTaps="handled"
      >
        <Text style={[styles.h1, { color: c.text }]}>登录 Rift</Text>
        <Text style={[styles.p, { color: c.textSecondary }]}>
          {form.invite
            ? '用管理员发给你的邀请链接，给自己设一个登录名和密码。'
            : '用你在电脑上登录 Rift 的同一个账号，登录后就能用你所有的设备。'}
        </Text>
        {session.status === 'error' ? (
          <View style={styles.form}>
            <Text
              accessibilityRole="alert"
              style={[styles.error, { color: colors.status.error }]}
            >
              {session.error}
            </Text>
            <PrimaryButton label="重试" onPress={session.retry} />
          </View>
        ) : switching ? (
          <View style={styles.form}>
            <Text style={[styles.p, { color: c.text }]}>
              这部手机之前登录的是 {switching.from}
              。换账号会清空这部手机上的任务记录，确定要换吗？
            </Text>
            <PrimaryButton
              label="换账号"
              busy={busy}
              onPress={() => void send(switching.form, true)}
            />
            <TextButton label="取消" onPress={() => setSwitching(null)} />
          </View>
        ) : (
          <View style={styles.form}>
            <View style={styles.switchRow}>
              <Text style={[styles.label, { color: c.text }]}>
                我有邀请链接
              </Text>
              <Switch
                accessibilityLabel="我有邀请链接"
                value={form.invite}
                onValueChange={(invite) => {
                  setError('');
                  set({ invite });
                }}
              />
            </View>
            {form.invite ? (
              <TextInput
                accessibilityLabel="邀请链接"
                autoCapitalize="none"
                autoCorrect={false}
                placeholder="https://…/invite/…"
                placeholderTextColor={c.textTertiary}
                value={form.link}
                onChangeText={(link) => set({ link })}
                style={input}
              />
            ) : (
              <TextInput
                accessibilityLabel="服务端地址"
                autoCapitalize="none"
                autoCorrect={false}
                keyboardType="url"
                placeholder="https://…"
                placeholderTextColor={c.textTertiary}
                value={form.server}
                onChangeText={(server) => set({ server })}
                style={input}
              />
            )}
            <TextInput
              accessibilityLabel={form.invite ? '新的登录名' : '登录名'}
              autoCapitalize="none"
              autoCorrect={false}
              placeholder={form.invite ? '新的登录名' : '登录名'}
              placeholderTextColor={c.textTertiary}
              value={form.login}
              onChangeText={(login) => set({ login })}
              style={input}
            />
            <TextInput
              accessibilityLabel="密码"
              secureTextEntry
              placeholder={form.invite ? '设一个密码' : '密码'}
              placeholderTextColor={c.textTertiary}
              value={form.password}
              onChangeText={(password) => set({ password })}
              style={input}
            />
            {error !== '' && (
              <Text
                accessibilityRole="alert"
                style={[styles.error, { color: colors.status.error }]}
              >
                {error}
              </Text>
            )}
            <PrimaryButton
              label={form.invite ? '注册并登录' : '登录'}
              busy={busy || session.status === 'starting'}
              onPress={submit}
            />
          </View>
        )}
      </ScrollView>
    </SafeAreaView>
  );
}

const styles = StyleSheet.create({
  root: { flex: 1 },
  scroll: {
    paddingTop: 72,
    paddingHorizontal: space.lg,
    paddingBottom: space.xxl,
  },
  h1: {
    fontSize: 34,
    lineHeight: 41,
    fontWeight: '700',
    letterSpacing: -0.4,
    marginBottom: space.sm,
  },
  p: { fontSize: 15, lineHeight: 21 },
  form: { marginTop: space.xl, gap: space.md },
  switchRow: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
  },
  label: { fontSize: 16, lineHeight: 22 },
  input: {
    minHeight: 48,
    borderRadius: radius.control,
    borderWidth: 1,
    paddingHorizontal: space.md,
    fontSize: 15,
  },
  error: { fontSize: 13, lineHeight: 18 },
});
