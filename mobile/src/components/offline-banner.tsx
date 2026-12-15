import { useEffect, useState } from 'react';
import { StyleSheet, Text, View } from 'react-native';

import { banner } from '@/rift/account';
import { useAccount } from '@/rift/session';
import { colors, radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

export function OfflineBanner() {
  const c = usePalette();
  const account = useAccount();
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    const t = setInterval(() => setNow(new Date()), 60_000);
    return () => clearInterval(t);
  }, []);
  const b = banner(account, now);
  if (!b) return null;
  return (
    <View
      accessibilityLabel={
        b.level === 'warn' ? '服务端连不上（警告）' : '服务端连不上'
      }
      style={[
        styles.box,
        {
          backgroundColor: c.code,
          borderColor:
            b.level === 'warn' ? colors.status.attention : c.separator,
        },
      ]}
    >
      <Text
        style={[
          styles.text,
          {
            color:
              b.level === 'warn' ? colors.status.attention : c.textSecondary,
          },
        ]}
      >
        {b.text}
      </Text>
    </View>
  );
}

const styles = StyleSheet.create({
  box: {
    marginTop: space.md,
    padding: space.md,
    borderRadius: radius.control,
    borderWidth: StyleSheet.hairlineWidth,
  },
  text: { fontSize: 13, lineHeight: 18 },
});
