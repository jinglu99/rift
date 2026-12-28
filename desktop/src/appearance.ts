import { asColor as color, palette } from '../../shared/palette';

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
// chatPixels is how wide the columns of a conversation are at most.
export const chatPixels = (w: ChatWidth): number =>
  w === 'full' ? Infinity : parseInt(columns[w], 10);

const within = (v: unknown, r: { min: number; max: number }, or: number) =>
  typeof v === 'number' && Number.isFinite(v)
    ? Math.min(r.max, Math.max(r.min, Math.round(v)))
    : or;
const name = (v: unknown) =>
  typeof v === 'string' ? v.replace(/["\\\n]/g, '').slice(0, 100) : '';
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
