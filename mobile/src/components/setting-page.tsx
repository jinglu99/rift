import type { ReactNode } from 'react';
import { ScrollView, StyleSheet, Text, View } from 'react-native';

import { goBack } from '@/layout/go';
import { Page, PageHead } from '@/layout/page';
import { usePanes } from '@/layout/panes';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

export function SettingPage(props: { title: string; children: ReactNode }) {
  const { split } = usePanes();
  return (
    <Page>
      <PageHead title={props.title} back={split ? false : { go: goBack }} />
      <ScrollView contentContainerStyle={styles.body}>
        {props.children}
      </ScrollView>
    </Page>
  );
}

// Fact is something to know that cannot be changed here.
export function Fact(props: { name: string; value: string }) {
  const c = usePalette();
  return (
    <View style={[styles.fact, { borderBottomColor: c.separator }]}>
      <Text style={[styles.name, { color: c.text }]}>{props.name}</Text>
      <Text selectable style={[styles.value, { color: c.textSecondary }]}>
        {props.value}
      </Text>
    </View>
  );
}

const styles = StyleSheet.create({
  body: {
    width: '100%',
    maxWidth: 600,
    paddingHorizontal: 20,
    paddingBottom: space.xl,
  },
  fact: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.lg,
    minHeight: 54,
    paddingVertical: space.sm,
    borderBottomWidth: StyleSheet.hairlineWidth,
  },
  name: { fontSize: 16, lineHeight: 22 },
  value: { flex: 1, fontSize: 15, lineHeight: 21, textAlign: 'right' },
});
