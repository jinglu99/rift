import { useColorScheme } from 'react-native';

import { paletteOf, useLook } from './look';
import type { Palette } from './tokens';

export function usePalette(): Palette {
  const mode = useColorScheme() === 'dark' ? 'dark' : 'light';
  return paletteOf(useLook()[mode], mode);
}
