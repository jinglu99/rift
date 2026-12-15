import { Redirect, router } from 'expo-router';
import { useState } from 'react';
import { Pressable, StyleSheet, Text, TextInput, View } from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';

import { PrimaryButton } from '@/components/primary-button';
import { parseJoinLink } from '@/rift/join-link';
import { useSession } from '@/rift/session';
import { colors, radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

export default function WelcomeScreen() {
  const c = usePalette();
  const session = useSession();
  const [pasting, setPasting] = useState(false);
  const [text, setText] = useState('');
  const [error, setError] = useState('');
  if (session.status === 'ready') return <Redirect href="/" />;

  const next = () => {
    const link = parseJoinLink(text);
    if (!link) {
      setError('这不是 Rift 的加入链接，它应该以 rift://join 开头');
      return;
    }
    setError('');
    router.push({ pathname: '/join', params: link });
  };

  return (
    <SafeAreaView style={[styles.root, { backgroundColor: c.bg }]}>
      <View style={styles.hero}>
        <Text style={[styles.h1, { color: c.text }]}>
          在任何地方，{'\n'}用你所有的设备
        </Text>
        <Text style={[styles.p, { color: c.textSecondary }]}>
          手机、电脑和服务器连成一片。在电脑上打开
          Rift，到「设备」页点「添加手机」，就能把这部手机加进来。
        </Text>
      </View>
      <View
        style={[
          styles.group,
          { backgroundColor: c.surface, borderColor: c.separator },
        ]}
      >
        <Way
          title="扫电脑上的二维码"
          detail="对着电脑 Rift「添加手机」里的二维码"
          onPress={() => router.push('/scan')}
        />
        <View style={[styles.sep, { backgroundColor: c.separator }]} />
        <Way
          title="粘贴加入链接"
          detail="复制二维码下方的链接，或从别处点开链接"
          onPress={() => setPasting(true)}
        />
      </View>
      {pasting && (
        <View style={styles.paste}>
          <TextInput
            accessibilityLabel="加入链接"
            autoCapitalize="none"
            autoCorrect={false}
            placeholder="rift://join?…"
            placeholderTextColor={c.textTertiary}
            value={text}
            onChangeText={setText}
            style={[
              styles.input,
              {
                color: c.text,
                backgroundColor: c.surface,
                borderColor: c.borderStrong,
              },
            ]}
          />
          {error !== '' && (
            <Text
              accessibilityRole="alert"
              style={[styles.error, { color: colors.status.error }]}
            >
              {error}
            </Text>
          )}
          <PrimaryButton label="下一步" onPress={next} />
        </View>
      )}
    </SafeAreaView>
  );
}

function Way({
  title,
  detail,
  onPress,
}: {
  title: string;
  detail: string;
  onPress(): void;
}) {
  const c = usePalette();
  return (
    <Pressable accessibilityRole="button" onPress={onPress} style={styles.way}>
      <Text style={[styles.wayTitle, { color: c.text }]}>{title}</Text>
      <Text style={[styles.wayDetail, { color: c.textTertiary }]}>
        {detail}
      </Text>
    </Pressable>
  );
}

const styles = StyleSheet.create({
  root: { flex: 1 },
  hero: { paddingTop: 72, paddingHorizontal: space.xl },
  h1: {
    fontSize: 34,
    lineHeight: 41,
    fontWeight: '700',
    letterSpacing: -0.4,
    marginBottom: space.sm,
  },
  p: { fontSize: 15, lineHeight: 21 },
  group: {
    marginTop: space.xxl,
    marginHorizontal: space.lg,
    borderRadius: radius.container,
    borderWidth: StyleSheet.hairlineWidth,
  },
  sep: { height: StyleSheet.hairlineWidth, marginLeft: space.lg },
  way: { padding: space.lg },
  wayTitle: { fontSize: 16, lineHeight: 22, fontWeight: '600' },
  wayDetail: { fontSize: 13, lineHeight: 18, marginTop: 2 },
  paste: { marginTop: space.xl, marginHorizontal: space.lg, gap: space.md },
  input: {
    minHeight: 48,
    borderRadius: radius.control,
    borderWidth: 1,
    paddingHorizontal: space.md,
    fontSize: 15,
  },
  error: { fontSize: 13, lineHeight: 18 },
});
