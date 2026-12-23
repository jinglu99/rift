import { letterIcon } from '@shared/projects';
import { StyleSheet, Text, View } from 'react-native';

import { projectTones } from '@/theme/tokens';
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
  return (
    <View
      accessible={false}
      importantForAccessibility="no-hide-descendants"
      style={[
        styles.box,
        {
          width: size,
          height: size,
          borderRadius: Math.round(size * 0.3),
          backgroundColor: projectTones[tone],
        },
      ]}
    >
      <Text
        style={{
          color: c.onTone,
          fontSize: Math.round(size * 0.55),
          lineHeight: size,
          fontWeight: '700',
        }}
      >
        {letter}
      </Text>
    </View>
  );
}

const styles = StyleSheet.create({
  box: {
    alignItems: 'center',
    justifyContent: 'center',
  },
});
