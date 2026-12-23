import { StyleSheet, Text, View } from 'react-native';

import { useAccount } from '@/rift/session';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// FirstDevice says how to begin when the account has no computer yet.
export function FirstDevice() {
  const c = usePalette();
  const login = useAccount()?.account?.login;
  const steps = [
    ['在电脑上装 Rift', 'Mac 用安装包，Linux 服务器用一条命令'],
    ['用同一个账号登录', login ? `登录名是 ${login}` : '和这部手机一样'],
    ['回到这里', '它会自动出现，不用刷新'],
  ];
  return (
    <View style={styles.box}>
      <Text
        accessibilityRole="header"
        style={[styles.title, { color: c.text }]}
      >
        先接上一台电脑
      </Text>
      {steps.map(([what, how], i) => (
        <View key={what} style={styles.step}>
          <View style={[styles.number, { backgroundColor: c.fill }]}>
            <Text style={[styles.digit, { color: c.text }]}>{i + 1}</Text>
          </View>
          <View style={styles.words}>
            <Text style={[styles.what, { color: c.text }]}>{what}</Text>
            <Text style={[styles.how, { color: c.textTertiary }]}>{how}</Text>
          </View>
        </View>
      ))}
    </View>
  );
}

const styles = StyleSheet.create({
  box: { gap: 22, paddingTop: space.xxl },
  title: { fontSize: 24, lineHeight: 33, fontWeight: '700' },
  step: { flexDirection: 'row', gap: 14 },
  number: {
    width: 28,
    height: 28,
    borderRadius: radius.pill,
    alignItems: 'center',
    justifyContent: 'center',
  },
  digit: { fontSize: 14, lineHeight: 20, fontWeight: '600' },
  words: { flex: 1, gap: 2 },
  what: { fontSize: 16, lineHeight: 24, fontWeight: '600' },
  how: { fontSize: 14, lineHeight: 21 },
});
