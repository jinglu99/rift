import { router, useLocalSearchParams } from 'expo-router';
import { useState } from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';

import { TaskList } from '@/components/task-list';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

const back = () => (router.canGoBack() ? router.back() : router.replace('/'));

export default function ArchivedScreen() {
  const c = usePalette();
  const { device } = useLocalSearchParams<{ device?: string }>();
  const [only, setOnly] = useState(device);
  return (
    <SafeAreaView style={[styles.root, { backgroundColor: c.bg }]}>
      <View style={styles.nav}>
        <Pressable
          accessibilityRole="button"
          accessibilityLabel="返回"
          onPress={back}
          style={styles.back}
        >
          <Text style={[styles.backText, { color: c.text }]}>‹</Text>
        </Pressable>
        <Text style={[styles.title, { color: c.text }]}>已归档</Text>
      </View>
      <TaskList archived only={only} onOnly={setOnly} />
    </SafeAreaView>
  );
}

const styles = StyleSheet.create({
  root: { flex: 1, paddingHorizontal: space.lg },
  nav: { flexDirection: 'row', alignItems: 'center', marginTop: space.sm },
  back: {
    width: 44,
    height: 44,
    marginLeft: -space.md,
    alignItems: 'center',
    justifyContent: 'center',
  },
  backText: { fontSize: 30, lineHeight: 34 },
  title: { fontSize: 30, lineHeight: 36, fontWeight: '700' },
});
