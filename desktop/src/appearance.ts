// How the app looks on this computer: fonts, sizes, background and conversation width, kept in localStorage.
export type ChatWidth = 'normal' | 'wide' | 'wider' | 'full';
export type Appearance = {
  // '' is the built-in font.
  font: string;
  mono: string;
  // Text of messages and of the message box, in px.
  size: number;
  // The whole interface, in percent; the web app leaves that to the browser.
  zoom: number;
  // Background for each system appearance; '' is the built-in one.
  light: string;
  dark: string;
  width: ChatWidth;
};

export const APPEARANCE_KEY = 'rift.appearance';
export const defaults: Appearance = {
  font: '',
  mono: '',
  size: 14,
  zoom: 100,
  light: '',
  dark: '',
  width: 'normal',
};
export const SIZE = { min: 12, max: 20, step: 1 };
export const ZOOM = { min: 80, max: 150, step: 10 };
export const widths: [ChatWidth, string][] = [
  ['normal', '标准'],
  ['wide', '宽'],
  ['wider', '更宽'],
  ['full', '铺满'],
];
const columns: Record<ChatWidth, string> = {
  normal: '720px',
  wide: '960px',
  wider: '1200px',
  full: 'none',
};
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

const within = (v: unknown, r: { min: number; max: number }, or: number) =>
  typeof v === 'number' && Number.isFinite(v)
    ? Math.min(r.max, Math.max(r.min, Math.round(v)))
    : or;
const name = (v: unknown) =>
  typeof v === 'string' ? v.replace(/["\\\n]/g, '').slice(0, 100) : '';
const color = (v: unknown) =>
  typeof v === 'string' && /^#[0-9a-f]{6}$/i.test(v) ? v.toLowerCase() : '';

export function loadAppearance(s: Pick<Storage, 'getItem'>): Appearance {
  try {
    const v = JSON.parse(s.getItem(APPEARANCE_KEY) ?? '{}') as Record<
      string,
      unknown
    > | null;
    return {
      font: name(v?.font),
      mono: name(v?.mono),
      size: within(v?.size, SIZE, defaults.size),
      zoom: within(v?.zoom, ZOOM, defaults.zoom),
      light: color(v?.light),
      dark: color(v?.dark),
      width: widths.find(([w]) => w === v?.width)?.[0] ?? defaults.width,
    };
  } catch {
    return defaults;
  }
}

export function saveAppearance(
  s: Pick<Storage, 'setItem'>,
  a: Appearance,
): void {
  try {
    s.setItem(APPEARANCE_KEY, JSON.stringify(a));
  } catch {
    // The choice still holds for this session when storage is full or unavailable.
  }
}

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
const steps = {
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

// palette derives the theme from a background, first moving one that is too dark (or too light, in dark) to a shade
// text can be read on.
export function palette(
  background: string,
  mode: 'light' | 'dark',
): Record<string, string> {
  const light = mode === 'light';
  let bg = rgb(background);
  for (
    let i = 0;
    i < 50 && (light ? luminance(bg) < 0.72 : luminance(bg) > 0.03);
    i++
  )
    bg = mix(bg, light ? WHITE : BLACK, 0.06);
  const out: Record<string, string> = { '--color-bg': hex(bg) };
  if (light) out['--color-surface'] = hex(mix(bg, WHITE, 0.7));
  for (const [k, t] of Object.entries(steps[mode]))
    out[`--color-${k}`] = hex(mix(bg, light ? BLACK : WHITE, t));
  return out;
}

const colorVars = Object.keys({
  ...palette('#ffffff', 'light'),
  ...palette('#000000', 'dark'),
});

// applyAppearance puts the settings on the page; built-in values are left to index.css.
export function applyAppearance(
  a: Appearance,
  dark: boolean,
  root: HTMLElement,
): void {
  const chosen = dark ? a.dark : a.light;
  const colors = chosen ? palette(chosen, dark ? 'dark' : 'light') : {};
  for (const k of colorVars) {
    if (colors[k]) root.style.setProperty(k, colors[k]);
    else root.style.removeProperty(k);
  }
  for (const [k, font] of [
    ['--font-sans', a.font],
    ['--font-mono', a.mono],
  ]) {
    root.style.removeProperty(k);
    if (font)
      root.style.setProperty(
        k,
        `"${font}", ${getComputedStyle(root).getPropertyValue(k)}`,
      );
  }
  root.style.setProperty('--chat-size', `${a.size}px`);
  root.style.setProperty('--chat-width', columns[a.width]);
  root.style.setProperty('--zoom', String(a.zoom / 100));
}

// What terminals listen to, as they draw with colours and fonts of their own.
export const APPEARANCE_EVENT = 'rift:appearance';

// startAppearance applies the saved settings before anything is drawn and keeps up with the system's dark mode.
// The result applies them again after a change.
export function startAppearance(zoom?: (factor: number) => void): () => void {
  const dark = window.matchMedia('(prefers-color-scheme: dark)');
  const apply = () => {
    const a = loadAppearance(window.localStorage);
    applyAppearance(a, dark.matches, document.documentElement);
    zoom?.(a.zoom / 100);
    window.dispatchEvent(new Event(APPEARANCE_EVENT));
  };
  dark.addEventListener('change', apply);
  apply();
  return apply;
}
