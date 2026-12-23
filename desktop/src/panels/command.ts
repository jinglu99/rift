import type { Reveal } from '../../../shared/files';
import { type PanelKind, type Panels, showPanel } from './state';

// PanelCommand opens a panel at something: it goes to the panels beside the conversation, or to the task's own panel
// window when they are there.
export type PanelCommand =
  | { kind: Exclude<PanelKind, 'detail'> }
  | { kind: 'files'; reveal: Reveal }
  | { kind: 'browser'; visit: string }
  | { kind: 'agents'; path: string[] }
  | { kind: 'background'; key: string }
  | { kind: 'review'; focus: string }
  | { kind: 'detail'; key: string };

export const commanded = (p: Panels, c: PanelCommand): Panels =>
  showPanel(p, c.kind);

// carried is what a panel window has to be told beyond the saved tabs, so that it opens where the panels were.
export function carried(
  p: Panels,
  at: { agentPath: string[]; backgroundKey: string; detailKey: string | null },
): PanelCommand | null {
  if (p.active === 'agents' && at.agentPath.length > 0)
    return { kind: 'agents', path: at.agentPath };
  if (p.active === 'background' && at.backgroundKey)
    return { kind: 'background', key: at.backgroundKey };
  if (p.active === 'detail' && at.detailKey !== null)
    return { kind: 'detail', key: at.detailKey };
  return null;
}

const HASH = '#panels=';
export const panelHash = (taskKey: string) =>
  HASH + encodeURIComponent(taskKey);

// panelTask is the task a window opened with panelHash is for; null in the main window.
export function panelTask(hash: string): string | null {
  if (!hash.startsWith(HASH)) return null;
  try {
    return decodeURIComponent(hash.slice(HASH.length)) || null;
  } catch {
    return null;
  }
}
