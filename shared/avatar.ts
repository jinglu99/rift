import type { Avatar } from './types';

// What stands behind a character or an emoji; each client has its own shades for light and dark.
export const avatarColors = [
  { id: 'ink', name: '深色' },
  { id: 'gray', name: '灰色' },
  { id: 'green', name: '绿色' },
  { id: 'blue', name: '蓝色' },
  { id: 'orange', name: '橙色' },
  { id: 'yellow', name: '黄色' },
  { id: 'purple', name: '紫色' },
  { id: 'teal', name: '青色' },
] as const;
export type AvatarColor = (typeof avatarColors)[number]['id'];

export const avatarEmoji =
  '🌱 🐱 🦊 🐼 🐳 🦉 🍊 🍵 ☕️ ⛰️ 🌙 ⭐️ 🚀 🧭 🎧 📚'.split(' ');

// The side of the picture that is kept, in dots.
export const avatarSide = 160;

export type Face = {
  // A picture as an address, or '' for text on a color.
  image: string;
  text: string;
  color: AvatarColor;
};

const segments = (s: string): string[] =>
  typeof Intl.Segmenter === 'function'
    ? [...new Intl.Segmenter().segment(s)].map((x) => x.segment)
    : [...s];

// faceOf is how a boss looks: what the user picked, else the last character of its name.
export function faceOf(name: string, a: Avatar | undefined): Face {
  return {
    image: a?.image ? `data:image/jpeg;base64,${a.image}` : '',
    text: a?.text || (segments(name).at(-1) ?? ''),
    color: avatarColors.find((c) => c.id === a?.color)?.id ?? 'ink',
  };
}

// avatarText cuts what was typed to what fits: one emoji, or two characters.
export function avatarText(raw: string): string {
  const all = segments(raw.replace(/\s/g, ''));
  const emoji = all.find((s) => /\p{Extended_Pictographic}/u.test(s));
  return emoji ?? all.slice(0, 2).join('');
}

export type Crop = { zoom: number; x: number; y: number };
export const wholePicture: Crop = { zoom: 1, x: 0.5, y: 0.5 };

// cropped is the square to take out of a picture: zoom 1 is as much as fits, x and y are where its middle is, from 0 to
// 1, moved back in where it would leave the picture.
export function cropped(
  width: number,
  height: number,
  c: Crop,
): { side: number; left: number; top: number } {
  const side = Math.min(width, height) / Math.max(1, c.zoom);
  const at = (mid: number, all: number) =>
    Math.min(Math.max(mid * all - side / 2, 0), all - side);
  return { side, left: at(c.x, width), top: at(c.y, height) };
}

// dragged is c after the picture was moved by dx and dy on a preview that is shown dots wide.
export function dragged(
  width: number,
  height: number,
  c: Crop,
  dx: number,
  dy: number,
  shown: number,
): Crop {
  const { side, left, top } = cropped(width, height, c);
  const by = side / shown;
  const next = {
    ...c,
    x: (left + side / 2 - dx * by) / width,
    y: (top + side / 2 - dy * by) / height,
  };
  const n = cropped(width, height, next);
  return {
    zoom: c.zoom,
    x: (n.left + n.side / 2) / width,
    y: (n.top + n.side / 2) / height,
  };
}
