// Which right-hand panels a task has open, kept in localStorage per device and task.
export type PanelKind =
  // Only beside the conversation of a boss, where it is the first tab and stays (decision 0228).
  | 'boss'
  | 'files'
  | 'review'
  | 'agents'
  | 'background'
  | 'side'
  | 'browser'
  | 'terminal'
  | 'detail';
const kinds: readonly string[] = [
  'boss',
  'files',
  'review',
  'agents',
  'background',
  'side',
  'browser',
  'terminal',
  'detail',
] satisfies PanelKind[];

// active null shows the add-panel page.
export type Panels = {
  open: boolean;
  tabs: PanelKind[];
  active: PanelKind | null;
};

export const closedPanels: Panels = { open: false, tabs: [], active: null };

export const panelsKey = (device: string, id: string) =>
  `rift.panels.${device}/${id}`;

export const togglePanels = (p: Panels): Panels => ({ ...p, open: !p.open });

export const showPanel = (p: Panels, kind: PanelKind): Panels => ({
  open: true,
  tabs: p.tabs.includes(kind) ? p.tabs : [...p.tabs, kind],
  active: kind,
});

export const showAdd = (p: Panels): Panels => ({
  ...p,
  open: true,
  active: null,
});

export function closePanel(p: Panels, kind: PanelKind): Panels {
  const i = p.tabs.indexOf(kind);
  const tabs = p.tabs.filter((t) => t !== kind);
  const active =
    p.active === kind ? (tabs[i] ?? tabs[i - 1] ?? null) : p.active;
  return { ...p, tabs, active };
}

// withBoss has the page of the boss as the first tab, and shows it where nothing else was shown.
export const withBoss = (p: Panels): Panels => ({
  ...p,
  tabs: ['boss', ...p.tabs.filter((t) => t !== 'boss')],
  active: p.active ?? 'boss',
});

// How much room there is beside a conversation: enough for the panels and all of it, enough for both, or for one only.
export type Room = 'wide' | 'some' | 'none';

// bossOpen is whether the panels beside a boss show before anyone said: where they take nothing from the conversation.
// What the user chose holds for the boss and the talks with it, in windows with as much room.
type Choice = Partial<Record<Room, boolean>>;
export const bossOpen = (c: Choice, room: Room): boolean =>
  room !== 'none' && (c[room] ?? room === 'wide');

export const choiceKey = (of: string) => `rift.panels.boss/${of}`;

export function loadChoice(s: Pick<Storage, 'getItem'>, of: string): Choice {
  try {
    const v = JSON.parse(s.getItem(choiceKey(of)) ?? 'null') as Choice | null;
    return Object.fromEntries(
      Object.entries(v ?? {}).filter(
        ([k, on]) => ['wide', 'some'].includes(k) && typeof on === 'boolean',
      ),
    );
  } catch {
    return {};
  }
}

export function saveChoice(
  s: Pick<Storage, 'getItem' | 'setItem'>,
  of: string,
  room: Room,
  open: boolean,
): void {
  // Over the conversation it is for a moment.
  if (room === 'none') return;
  try {
    s.setItem(
      choiceKey(of),
      JSON.stringify({ ...loadChoice(s, of), [room]: open }),
    );
  } catch {
    // It still holds for this session when storage is full or unavailable.
  }
}

const isKind = (v: unknown): v is PanelKind =>
  typeof v === 'string' && kinds.includes(v);

export function loadPanels(s: Pick<Storage, 'getItem'>, key: string): Panels {
  try {
    const v: unknown = JSON.parse(s.getItem(key) ?? 'null');
    if (typeof v !== 'object' || v === null || Array.isArray(v))
      return closedPanels;
    const { open, tabs, active } = v as Record<string, unknown>;
    if (typeof open !== 'boolean' || !Array.isArray(tabs)) return closedPanels;
    // What the detail tab showed is not saved, so it does not come back.
    const known: PanelKind[] = [...new Set(tabs.filter(isKind))].filter(
      (t) => t !== 'detail',
    );
    return {
      open,
      tabs: known,
      active: isKind(active) && known.includes(active) ? active : null,
    };
  } catch {
    return closedPanels;
  }
}

export function savePanels(
  s: Pick<Storage, 'setItem'>,
  key: string,
  p: Panels,
): void {
  try {
    s.setItem(key, JSON.stringify(p));
  } catch {
    // Panels still work for this session when storage is full or unavailable.
  }
}
