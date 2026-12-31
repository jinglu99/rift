// What the user took out of what is safe to clean stays out when they open the window again. By boss, then the key of the
// row.
const KEY = 'rift.clean.out';

type Store = Pick<Storage, 'getItem' | 'setItem'>;

function read(store: Store): Record<string, string[]> {
  try {
    const got: unknown = JSON.parse(store.getItem(KEY) ?? '{}');
    return got && typeof got === 'object'
      ? (got as Record<string, string[]>)
      : {};
  } catch {
    return {};
  }
}

export function loadOut(store: Store, boss: string): Set<string> {
  const list = read(store)[boss];
  return new Set(Array.isArray(list) ? list : []);
}

export function saveOut(store: Store, boss: string, out: Set<string>) {
  try {
    store.setItem(KEY, JSON.stringify({ ...read(store), [boss]: [...out] }));
  } catch {
    // Full or forbidden: it lasts as long as the window then.
  }
}
