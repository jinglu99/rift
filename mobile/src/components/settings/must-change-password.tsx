import {
  KeyboardAvoidingView,
  ScrollView,
  StyleSheet,
  Text,
} from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';

import { TextButton } from '@/components/text-button';
import { PasswordForm } from '@/components/settings/password-form';
import { useSession } from '@/rift/session';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// MustChangePassword comes before anything else after an admin reset the password.
export function MustChangePassword() {
  const c = usePalette();
  const { refresh, logout } = useSession();
  return (
    <SafeAreaView style={[styles.page, { backgroundColor: c.bg }]}>
      <KeyboardAvoidingView behavior="padding" style={styles.page}>
        <ScrollView
          keyboardShouldPersistTaps="handled"
          contentContainerStyle={styles.body}
        >
          <Text
            accessibilityRole="header"
            style={[styles.title, { color: c.text }]}
          >
            设置新密码
          </Text>
          <Text style={[styles.p, { color: c.textSecondary }]}>
            管理员重置了你的密码。先设一个只有你知道的新密码，再继续使用。
          </Text>
          <PasswordForm onDone={() => void refresh()} />
          <TextButton
            label="退出登录"
            quiet
            onPress={() => void logout().catch(() => {})}
          />
        </ScrollView>
      </KeyboardAvoidingView>
    </SafeAreaView>
  );
}

const styles = StyleSheet.create({
  page: { flex: 1 },
  body: {
    flexGrow: 1,
    justifyContent: 'center',
    width: '100%',
    maxWidth: 480,
    alignSelf: 'center',
    padding: space.xl,
    gap: space.xs,
  },
  title: { fontSize: 26, lineHeight: 34, fontWeight: '700' },
  p: { fontSize: 15, lineHeight: 22 },
});
