// Width of the right-hand panel (sub-agent drawer and changes share it), kept in localStorage.
export const WIDTH_KEY = 'rift.side.width';
export const DEFAULT_WIDTH = 360;
export const MIN_WIDTH = 280;
const MIN_MAIN = 420;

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
