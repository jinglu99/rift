import type { Room } from './panels/state';

// Width of the right-hand panel (sub-agent drawer and changes share it), kept in localStorage.
export const WIDTH_KEY = 'rift.side.width';
export const DEFAULT_WIDTH = 360;
export const MIN_WIDTH = 280;
const MIN_MAIN = 420;
// What is kept free on both sides of the message box.
const CHAT_EDGES = 64;

// clampWidth keeps the panel at least MIN_WIDTH while leaving the conversation MIN_MAIN in a window this wide, with a
// left sidebar of the given width.
export function clampWidth(
  w: number,
  windowWidth: number,
  sidebar: number,
): number {
  if (!Number.isFinite(w)) return DEFAULT_WIDTH;
  const max = windowWidth - sidebar - MIN_MAIN;
  return Math.max(MIN_WIDTH, Math.min(Math.round(w), max));
}

// roomBeside says how much room a window has for panels of this width beside a conversation with columns this wide.
export function roomBeside(p: {
  window: number;
  sidebar: number;
  panel: number;
  chat: number;
}): Room {
  const beside = p.window - p.sidebar;
  if (beside - p.panel >= p.chat + CHAT_EDGES) return 'wide';
  return beside - MIN_WIDTH >= MIN_MAIN ? 'some' : 'none';
}

// tightHead is whether the head of a boss's conversation, this wide, has no room for its name beside all of its buttons;
// says is that the last of them is one with words.
export const tightHead = (width: number, says: boolean): boolean =>
  width < (says ? 536 : 434);

// overWidth is the width of panels over the conversation, of which some stays in sight to click on.
export const overWidth = (w: number, windowWidth: number): number =>
  Math.min(Math.max(w, MIN_WIDTH), windowWidth - 48);

export function loadWidth(s: Pick<Storage, 'getItem'>): number {
  try {
    const v = Number(s.getItem(WIDTH_KEY) ?? '');
    return Number.isFinite(v) && v > 0 ? v : DEFAULT_WIDTH;
  } catch {
    return DEFAULT_WIDTH;
  }
}

export function saveWidth(s: Pick<Storage, 'setItem'>, w: number): void {
  try {
    s.setItem(WIDTH_KEY, String(w));
  } catch {
    // Resizing still works for this session when storage is full or unavailable.
  }
}
