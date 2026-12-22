export const colors = {
  light: {
    bg: '#F9F9F6',
    surface: '#FFFFFC',
    fill: '#EAEAE6',
    code: '#F1F1EC',
    separator: '#CCCCC8',
    borderStrong: '#858581',
    text: '#0F0F0F',
    textSecondary: '#4D4D4A',
    textTertiary: '#686864',
    cta: '#0F0F0F',
    ctaText: '#FFFFFF',
    diffAdd: '#E0F0E3',
    diffDel: '#F6E3E3',
    onTone: '#FFFFFF',
    veil: '#000000',
  },
  dark: {
    bg: '#121212',
    surface: '#1E1E1E',
    fill: '#2A2A2A',
    code: '#1A1A1A',
    separator: '#383838',
    borderStrong: '#6E6E6E',
    text: '#EDEDED',
    textSecondary: '#BDBDBD',
    textTertiary: '#999999',
    cta: '#EDEDED',
    ctaText: '#121212',
    diffAdd: '#162E1F',
    diffDel: '#361419',
    onTone: '#121212',
    veil: '#000000',
  },
  status: {
    awaiting: '#19D2C1',
    attention: '#EA6B17',
    done: '#2AAE5B',
    error: '#D91F37',
    auto: '#417CDD',
  },
} as const;

export const space = { xs: 4, sm: 8, md: 12, lg: 16, xl: 24, xxl: 32 } as const;
export const radius = {
  micro: 4,
  control: 8,
  container: 12,
  pill: 9999,
} as const;

export type Palette = (typeof colors)['light'] | (typeof colors)['dark'];
