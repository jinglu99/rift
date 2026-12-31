export const colors = {
  light: {
    bg: '#F9F9F6',
    side: '#F2F2ED',
    surface: '#FFFFFF',
    fill: '#EDEDE8',
    selected: '#E6E6E0',
    code: '#F3F3EE',
    separator: '#E3E3DD',
    borderStrong: '#858581',
    text: '#0F0F0F',
    textSecondary: '#4D4D4A',
    textTertiary: '#686864',
    textAwaiting: '#0B7269',
    textError: '#C01B31',
    textDone: '#1B7A40',
    textAttention: '#A84A0B',
    cta: '#0F0F0F',
    ctaText: '#FFFFFF',
    ring: '#CFF3EF',
    ref: '#D2DEF3',
    refText: '#274B85',
    diffAdd: '#E3F3E7',
    diffDel: '#FBE7E9',
    onTone: '#FFFFFF',
    veil: '#000000',
  },
  dark: {
    bg: '#121212',
    side: '#181818',
    surface: '#1F1F1F',
    fill: '#2B2B2B',
    selected: '#2B2B2B',
    code: '#161616',
    separator: '#303030',
    borderStrong: '#6E6E6E',
    text: '#EDEDED',
    textSecondary: '#C2C2C2',
    textTertiary: '#9A9A9A',
    textAwaiting: '#3FDCCD',
    textError: '#FF7D8B',
    textDone: '#6BD594',
    textAttention: '#F59B5B',
    cta: '#EDEDED',
    ctaText: '#121212',
    ring: '#15403C',
    ref: '#263A57',
    refText: '#BCD0F3',
    diffAdd: '#12291D',
    diffDel: '#351820',
    onTone: '#FFFFFF',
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

// Behind what a boss has for a face, by the color the user picked; 'ink' and 'gray' are the theme's own.
export const avatarTones = {
  light: {
    green: '#DDE9D5',
    blue: '#D9E4F5',
    orange: '#F6DFD0',
    yellow: '#F3E3A8',
    purple: '#E6DDF0',
    teal: '#CFE9E6',
  },
  dark: {
    green: '#2F4429',
    blue: '#263A57',
    orange: '#553422',
    yellow: '#4D4117',
    purple: '#3E3150',
    teal: '#1D4541',
  },
} as const;

// Behind the white letter of a project, by the tone its name gives it.
export const projectTones = [
  '#3565B5',
  '#1F8A48',
  '#0F8F84',
  '#B4530F',
  '#6B6B66',
] as const;

export const space = { xs: 4, sm: 8, md: 12, lg: 16, xl: 24, xxl: 32 } as const;
export const radius = {
  micro: 5,
  small: 8,
  control: 12,
  button: 15,
  container: 16,
  card: 22,
  sheet: 26,
  pill: 9999,
} as const;

// Lifts what floats over the page; in the dark its lighter surface does that.
export const shadow = {
  token: '0px 1px 2px rgba(15, 15, 15, 0.1)',
  card: '0px 1px 2px rgba(15, 15, 15, 0.05), 0px 10px 28px rgba(15, 15, 15, 0.07)',
  dock: '0px 1px 2px rgba(15, 15, 15, 0.06), 0px -4px 32px rgba(15, 15, 15, 0.09)',
} as const;

export type Palette = (typeof colors)['light'] | (typeof colors)['dark'];
