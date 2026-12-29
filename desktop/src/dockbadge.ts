// Whether the icon in the Dock has the number of answers of bosses the user has not read, kept in localStorage.
export const DOCK_KEY = 'rift.dock.unread';

type Store = Pick<Storage, 'getItem' | 'setItem'>;

// loadDock: on unless the user turned it off.
export const loadDock = (s: Store): boolean => s.getItem(DOCK_KEY) !== 'off';

export function saveDock(s: Store, on: boolean): boolean {
  try {
    s.setItem(DOCK_KEY, on ? 'on' : 'off');
  } catch {
    // It still applies for this run when storage is full or unavailable.
  }
  return on;
}
