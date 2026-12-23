import * as Clipboard from 'expo-clipboard';
import { useEffect, useState } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

const SHOWN = 1800;

let show: (words: string) => void = () => {};

// toast says for a moment that something was done.
export const toast = (words: string) => show(words);

export async function copy(text: string, what = '已复制') {
  try {
    await Clipboard.setStringAsync(text);
    toast(what);
  } catch {
    toast('没能复制');
  }
}

export function Toasts() {
  const c = usePalette();
  const { bottom } = useSafeAreaInsets();
  const [said, setSaid] = useState<{ words: string; n: number } | null>(null);
  useEffect(() => {
    let n = 0;
    show = (words) => setSaid({ words, n: ++n });
    return () => {
      show = () => {};
    };
  }, []);
  useEffect(() => {
    if (!said) return;
    const timer = setTimeout(() => setSaid(null), SHOWN);
    return () => clearTimeout(timer);
  }, [said]);
  if (!said) return null;
  return (
    <View pointerEvents="none" style={[styles.place, { bottom: bottom + 96 }]}>
      <Text
        accessibilityRole="alert"
        accessibilityLiveRegion="polite"
        style={[styles.said, { backgroundColor: c.cta, color: c.ctaText }]}
      >
        {said.words}
      </Text>
    </View>
  );
}

const styles = StyleSheet.create({
  place: { position: 'absolute', left: 0, right: 0, alignItems: 'center' },
  said: {
    overflow: 'hidden',
    maxWidth: '84%',
    borderRadius: radius.pill,
    paddingVertical: 10,
    paddingHorizontal: space.lg,
    fontSize: 14,
    lineHeight: 20,
    fontWeight: '600',
  },
});
