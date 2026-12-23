import { Redirect } from 'expo-router';
import { useState } from 'react';
import {
  KeyboardAvoidingView,
  ScrollView,
  StyleSheet,
  Text,
  TextInput,
  type TextInputProps,
  View,
} from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';

import { Button } from '@/components/button';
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
import { space } from '@/theme/tokens';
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

  const input = (
    label: string,
    field: 'server' | 'link' | 'login' | 'password',
    more?: TextInputProps,
  ) => (
    <View style={styles.field}>
      <Text style={[styles.label, { color: c.textSecondary }]}>{label}</Text>
      <TextInput
        accessibilityLabel={label}
        autoCapitalize="none"
        autoCorrect={false}
        placeholderTextColor={c.textTertiary}
        value={form[field]}
        onChangeText={(text) => set({ [field]: text })}
        {...more}
        style={[
          styles.input,
          {
            color: c.text,
            backgroundColor: c.surface,
            borderColor: c.separator,
          },
        ]}
      />
    </View>
  );

  return (
    <SafeAreaView style={[styles.root, { backgroundColor: c.bg }]}>
      <KeyboardAvoidingView style={styles.root} behavior="padding">
        <ScrollView
          contentContainerStyle={styles.scroll}
          keyboardShouldPersistTaps="handled"
        >
          <Text style={[styles.h1, { color: c.text }]}>Rift</Text>
          <Text style={[styles.p, { color: c.textSecondary }]}>
            {form.invite
              ? '用管理员发给你的邀请链接，给自己设一个登录名和密码。'
              : '登录后，这里能用你所有的电脑和它们上面的 Agent。'}
          </Text>
          {session.status === 'error' ? (
            <View style={styles.form}>
              <Text
                accessibilityRole="alert"
                style={[styles.error, { color: c.textError }]}
              >
                {session.error}
              </Text>
              <Button label="重试" primary onPress={session.retry} />
            </View>
          ) : switching ? (
            <View style={styles.form}>
              <Text style={[styles.p, { color: c.text }]}>
                这台设备之前登录的是 {switching.from}
                。换账号会清空这台设备上的任务记录，确定要换吗？
              </Text>
              <Button
                label="换账号"
                primary
                busy={busy}
                onPress={() => void send(switching.form, true)}
              />
              <Button label="取消" onPress={() => setSwitching(null)} />
            </View>
          ) : (
            <View style={styles.form}>
              {form.invite
                ? input('邀请链接', 'link', {
                    keyboardType: 'url',
                    placeholder: 'https://…/invite/…',
                  })
                : input('服务端地址', 'server', {
                    keyboardType: 'url',
                    placeholder: 'https://…',
                  })}
              {input(form.invite ? '新的登录名' : '登录名', 'login')}
              {input('密码', 'password', {
                secureTextEntry: true,
                placeholder: form.invite ? '设一个密码' : undefined,
              })}
              {error !== '' && (
                <Text
                  accessibilityRole="alert"
                  style={[styles.error, { color: c.textError }]}
                >
                  {error}
                </Text>
              )}
              <Button
                label={form.invite ? '注册并登录' : '登录'}
                primary
                busy={busy || session.status === 'starting'}
                onPress={submit}
                style={styles.go}
              />
              <TextButton
                label={form.invite ? '我已经有账号' : '我有邀请链接'}
                quiet
                onPress={() => {
                  setError('');
                  set({ invite: !form.invite });
                }}
              />
            </View>
          )}
        </ScrollView>
      </KeyboardAvoidingView>
    </SafeAreaView>
  );
}

const styles = StyleSheet.create({
  root: { flex: 1 },
  // A little above the middle.
  scroll: {
    flexGrow: 1,
    justifyContent: 'center',
    width: '100%',
    maxWidth: 440,
    alignSelf: 'center',
    paddingHorizontal: space.xl,
    paddingTop: space.xl,
    paddingBottom: 72,
  },
  h1: {
    fontSize: 38,
    lineHeight: 46,
    fontWeight: '800',
    marginBottom: 6,
  },
  p: { fontSize: 17, lineHeight: 25 },
  form: { marginTop: 30, gap: 14 },
  field: { gap: 6 },
  label: { fontSize: 14, lineHeight: 20, fontWeight: '500' },
  input: {
    minHeight: 54,
    borderRadius: 17,
    borderWidth: 1,
    paddingHorizontal: space.lg,
    fontSize: 16,
  },
  go: { minHeight: 54, marginTop: space.sm },
  error: { fontSize: 15, lineHeight: 21 },
});
