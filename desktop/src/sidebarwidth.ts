// The left sidebar's width and whether it is folded away, kept in localStorage.
export type SidebarState = { width: number; folded: boolean };

const KEY = 'rift.sidebar';
export const SIDEBAR = { min: 200, max: 420, usual: 264 };
// Dragged narrower than this it folds.
const FOLD_AT = 140;
const MIN_MAIN = 420;

// sidebarWidth is how wide it is in a window this wide, which keeps MIN_MAIN for the conversation.
export function sidebarWidth(s: SidebarState, windowWidth: number): number {
  if (s.folded) return 0;
  const max = Math.min(SIDEBAR.max, windowWidth - MIN_MAIN);
  return Math.max(SIDEBAR.min, Math.min(Math.round(s.width), max));
}

// dragged is what a drag that began at s makes of it with the edge at x; folding keeps the width from before.
export function dragged(s: SidebarState, x: number): SidebarState {
  if (x < FOLD_AT) return { ...s, folded: true };
  const width = Math.max(SIDEBAR.min, Math.min(SIDEBAR.max, Math.round(x)));
  return { width, folded: false };
}

export function loadSidebar(s: Pick<Storage, 'getItem'>): SidebarState {
  try {
    const v = JSON.parse(s.getItem(KEY) ?? '{}') as Record<
      string,
      unknown
    > | null;
    const w = v?.width;
    return {
      width:
        typeof w === 'number' && w >= SIDEBAR.min && w <= SIDEBAR.max
          ? w
          : SIDEBAR.usual,
      folded: v?.folded === true,
    };
  } catch {
    return { width: SIDEBAR.usual, folded: false };
  }
}

export function saveSidebar(
  s: Pick<Storage, 'setItem'>,
  v: SidebarState,
): void {
  try {
    s.setItem(KEY, JSON.stringify(v));
  } catch {
    // It still works for this session when storage is full or unavailable.
  }
}
