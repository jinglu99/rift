// The backgrounds the user can choose, and the colours of the rest that go with one.
export const presets: Record<'light' | 'dark', [string, string][]> = {
  light: [
    ['纯白', '#ffffff'],
    ['米黄', '#f7f0e1'],
    ['浅绿', '#eef4ee'],
    ['浅蓝', '#edf3f9'],
    ['浅粉', '#faf0f1'],
  ],
  dark: [
    ['纯黑', '#000000'],
    ['深棕', '#1b1713'],
    ['墨绿', '#101813'],
    ['深蓝', '#10161f'],
    ['深紫', '#17131d'],
  ],
};

// asColor is a stored background, or '' for the built-in one.
export const asColor = (v: unknown) =>
  typeof v === 'string' && /^#[0-9a-f]{6}$/i.test(v) ? v.toLowerCase() : '';

type Rgb = [number, number, number];
const WHITE: Rgb = [255, 255, 255];
const BLACK: Rgb = [0, 0, 0];
const rgb = (hex: string): Rgb => [
  parseInt(hex.slice(1, 3), 16),
  parseInt(hex.slice(3, 5), 16),
  parseInt(hex.slice(5, 7), 16),
];
const hex = (c: Rgb) =>
  `#${c.map((v) => Math.round(v).toString(16).padStart(2, '0')).join('')}`;
const mix = (a: Rgb, b: Rgb, t: number): Rgb => [
  a[0] + (b[0] - a[0]) * t,
  a[1] + (b[1] - a[1]) * t,
  a[2] + (b[2] - a[2]) * t,
];
const luminance = (c: Rgb) => {
  const [r, g, b] = c.map((v) => {
    const s = v / 255;
    return s <= 0.04045 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
};

export function contrast(a: string, b: string): number {
  const [x, y] = [luminance(rgb(a)), luminance(rgb(b))].sort((p, q) => q - p);
  return (x + 0.05) / (y + 0.05);
}

// How far each colour is from the background, toward black in light and toward white in dark, taken from the
// built-in themes in index.css.
export const steps = {
  light: {
    fill: 0.06,
    code: 0.032,
    separator: 0.18,
    'border-strong': 0.465,
    'ink-2': 0.7,
    'ink-3': 0.6,
  },
  dark: {
    surface: 0.05,
    fill: 0.1,
    code: 0.034,
    separator: 0.16,
    'border-strong': 0.51,
    'ink-2': 0.72,
    'ink-3': 0.6,
  },
};

// readable moves a background that is too dark (or too light, in dark) to a shade text can be read on.
function readable(background: string, light: boolean): Rgb {
  let bg = rgb(background);
  for (
    let i = 0;
    i < 50 && (light ? luminance(bg) < 0.72 : luminance(bg) > 0.03);
    i++
  )
    bg = mix(bg, light ? WHITE : BLACK, 0.06);
  return bg;
}

// shader gives the shades of a background: how far each is from it, toward black in light and toward white in dark.
export function shader(background: string, mode: 'light' | 'dark') {
  const light = mode === 'light';
  const bg = readable(background, light);
  return {
    bg: hex(bg),
    // Lighter than the background, for what lies on it.
    raised: hex(mix(bg, WHITE, light ? 0.7 : steps.dark.surface)),
    at: (t: number) => hex(mix(bg, light ? BLACK : WHITE, t)),
  };
}

// palette derives the theme from a background, as CSS variables.
export function palette(
  background: string,
  mode: 'light' | 'dark',
): Record<string, string> {
  const { bg, raised, at } = shader(background, mode);
  const out: Record<string, string> = { '--color-bg': bg };
  if (mode === 'light') out['--color-surface'] = raised;
  for (const [k, t] of Object.entries(steps[mode])) out[`--color-${k}`] = at(t);
  return out;
}
