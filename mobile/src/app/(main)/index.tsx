import { StyleSheet, Text, View } from 'react-native';

import { Home } from '@/components/home';
import { Page } from '@/layout/page';
import { usePanes } from '@/layout/panes';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

export default function HomeScreen() {
  const c = usePalette();
  const { split } = usePanes();
  if (!split) return <Home />;
  return (
    <Page>
      <View style={styles.middle}>
        <Text style={[styles.title, { color: c.text }]}>选一个任务</Text>
        <Text style={[styles.p, { color: c.textTertiary }]}>
          或者在左下角让 Agent 做点新的
        </Text>
      </View>
    </Page>
  );
}

const styles = StyleSheet.create({
  middle: {
    flex: 1,
    alignItems: 'center',
    justifyContent: 'center',
    gap: space.xs,
  },
  title: { fontSize: 18, lineHeight: 26, fontWeight: '600' },
  p: { fontSize: 15, lineHeight: 22 },
});
