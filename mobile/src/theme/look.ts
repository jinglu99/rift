import { asColor, shader } from '@shared/palette';
import { useSyncExternalStore } from 'react';

import { local } from '@/rift/local';

import { colors, type Palette } from './tokens';

// How the app looks on this phone.
export type Look = {
  // Text of messages and of the message box, before the system's own font size.
  size: number;
  // Background for each system appearance; '' is the built-in one.
  light: string;
  dark: string;
};

const KEY = 'rift.look';
export const defaultLook: Look = { size: 16, light: '', dark: '' };
export const SIZE = { min: 13, max: 22 };

function asLook(kept: string | null): Look {
  try {
    const v = JSON.parse(kept ?? 'null') as Partial<Look> | null;
    const size = Number(v?.size);
    return {
      size:
        size >= SIZE.min && size <= SIZE.max
          ? Math.round(size)
          : defaultLook.size,
      light: asColor(v?.light),
      dark: asColor(v?.dark),
    };
  } catch {
    return defaultLook;
  }
}

let look = defaultLook;
// What it was read from, which is there only after the start of the app.
let from: string | null = null;
const current = () => {
  const kept = local.getItem(KEY);
  if (kept !== from) {
    from = kept;
    look = asLook(kept);
  }
  return look;
};

const listeners = new Set<() => void>();
export function setLook(part: Partial<Look>) {
  local.setItem(KEY, JSON.stringify({ ...current(), ...part }));
  for (const l of listeners) l();
}

const subscribe = (l: () => void) => {
  listeners.add(l);
  return () => {
    listeners.delete(l);
  };
};
export const useLook = (): Look => useSyncExternalStore(subscribe, current);

// useSized gives text of messages the size the user reads them in, from the one built in.
export function useSized() {
  const k = useLook().size / defaultLook.size;
  return (fontSize: number, lineHeight: number) => ({
    fontSize: Math.round(fontSize * k * 10) / 10,
    lineHeight: Math.round(lineHeight * k),
  });
}

// How far the colours of tokens.ts are from the background there.
const steps = {
  light: {
    side: 0.028,
    fill: 0.05,
    selected: 0.08,
    code: 0.025,
    separator: 0.09,
    borderStrong: 0.465,
    textSecondary: 0.7,
    textTertiary: 0.6,
  },
  dark: {
    side: 0.025,
    fill: 0.105,
    selected: 0.105,
    code: 0.017,
    separator: 0.127,
    borderStrong: 0.39,
    textSecondary: 0.74,
    textTertiary: 0.6,
  },
};

const made = new Map<string, Palette>();

// paletteOf is the colours that go with a background, '' being the built-in one.
export function paletteOf(background: string, mode: 'light' | 'dark'): Palette {
  if (!background) return colors[mode];
  const key = `${mode} ${background}`;
  const known = made.get(key);
  if (known) return known;
  const { bg, raised, at } = shader(background, mode);
  const shades = Object.fromEntries(
    Object.entries(steps[mode]).map(([k, t]) => [k, at(t)]),
  );
  const p = { ...colors[mode], ...shades, bg, surface: raised } as Palette;
  made.set(key, p);
  return p;
}
