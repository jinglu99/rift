import { router, useLocalSearchParams } from 'expo-router';
import { useState } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';

import { PrimaryButton } from '@/components/primary-button';
import { checkJoinLink } from '@/rift/join-link';
import { useSession } from '@/rift/session';
import { colors, radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// Opened by rift://join links (scanned, pasted or tapped elsewhere); joining always waits for the user to confirm the server.
export default function JoinScreen() {
  const c = usePalette();
  const session = useSession();
  const params = useLocalSearchParams<{ server?: string; code?: string }>();
  const link = checkJoinLink(params.server, params.code);
  const [error, setError] = useState('');

  const back = () => (router.canGoBack() ? router.back() : router.replace('/'));

  let body;
  if (session.status === 'ready' || session.status === 'starting') {
    body = (
      <>
        <Text style={[styles.p, { color: c.textSecondary }]}>
          这部手机已经加入过 Rift，不需要再加入。
        </Text>
        <PrimaryButton label="返回" onPress={() => router.replace('/')} />
      </>
    );
  } else if (!link) {
    body = (
      <>
        <Text style={[styles.p, { color: c.textSecondary }]}>
          链接不完整，请重新扫描电脑上的二维码。
        </Text>
        <PrimaryButton label="返回" onPress={back} />
      </>
    );
  } else {
    const join = async () => {
      setError('');
      const err = await session.join(link);
      if (err) setError(err);
      else router.replace('/');
    };
    body = (
      <>
        <View
          style={[
            styles.card,
            { backgroundColor: c.surface, borderColor: c.separator },
          ]}
        >
          <Text style={[styles.label, { color: c.textTertiary }]}>服务端</Text>
          <Text selectable style={[styles.server, { color: c.text }]}>
            {link.server}
          </Text>
        </View>
        <Text style={[styles.p, { color: c.textSecondary }]}>
          加入后，这部手机能查看和操作你在这个服务端上的设备。只加入你自己搭建的服务端。
        </Text>
        {error !== '' && (
          <Text
            accessibilityRole="alert"
            style={[styles.error, { color: colors.status.error }]}
          >
            {error}
          </Text>
        )}
        <PrimaryButton
          label="加入"
          busy={session.status === 'joining'}
          onPress={join}
        />
      </>
    );
  }

  return (
    <SafeAreaView style={[styles.root, { backgroundColor: c.bg }]}>
      <Text style={[styles.title, { color: c.text }]}>加入 Rift</Text>
      <View style={styles.body}>{body}</View>
    </SafeAreaView>
  );
}

const styles = StyleSheet.create({
  root: { flex: 1, paddingHorizontal: space.lg },
  title: {
    fontSize: 30,
    lineHeight: 36,
    fontWeight: '700',
    marginTop: space.xxl,
  },
  body: { marginTop: space.xl, gap: space.lg },
  card: {
    padding: space.lg,
    borderRadius: radius.container,
    borderWidth: StyleSheet.hairlineWidth,
  },
  label: { fontSize: 13, lineHeight: 18 },
  server: { fontSize: 17, lineHeight: 22, fontWeight: '600', marginTop: 2 },
  p: { fontSize: 15, lineHeight: 21 },
  error: { fontSize: 13, lineHeight: 18 },
});
