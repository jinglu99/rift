import { letterIcon } from '@shared/projects';
import { StyleSheet, Text, View } from 'react-native';

import { colors, radius } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// The project's first letter on a color fixed by its name, as on the desktop.
export function ProjectIcon({
  name,
  size = 18,
}: {
  name: string;
  size?: number;
}) {
  const c = usePalette();
  const { letter, tone } = letterIcon(name);
  const tones = [
    colors.status.auto,
    colors.status.done,
    colors.status.awaiting,
    colors.status.attention,
    c.textSecondary,
  ];
  return (
    <View
      accessible={false}
      importantForAccessibility="no-hide-descendants"
      style={[
        styles.box,
        { width: size, height: size, backgroundColor: tones[tone] },
      ]}
    >
      <Text
        style={{
          color: c.onTone,
          fontSize: Math.round(size * 0.6),
          lineHeight: size,
          fontWeight: '600',
        }}
      >
        {letter}
      </Text>
    </View>
  );
}

const styles = StyleSheet.create({
  box: {
    borderRadius: radius.micro,
    alignItems: 'center',
    justifyContent: 'center',
  },
});
