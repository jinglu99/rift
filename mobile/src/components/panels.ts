import { createContext, useContext } from 'react';

// What can be beside a task, or over it where there is no room.
export type PanelKind =
  | 'background'
  | 'review'
  | 'files'
  | 'terminal'
  | 'aside';

// The panel that shows is part of the task's address. One lies over the other in this order, the last on top.
export type PanelParams = {
  panel?: PanelKind;
  // The folder of the project that is looked through, a file of it over that, and a line of the file.
  dir?: string;
  file?: string;
  line?: string;
  // The chain of sub-agent card keys from the task's conversation down to the one shown.
  agent?: string;
  // The key of a thought or a command shown in full.
  think?: string;
};

// All of them, for the address to be kept and cleared as a whole.
export const panelParams = [
  'panel',
  'dir',
  'file',
  'line',
  'agent',
  'think',
] as const satisfies (keyof PanelParams)[];
export const noPanel = Object.fromEntries(
  panelParams.map((p) => [p, undefined]),
) as PanelParams;

// open shows a panel in place of what was there, or over it.
export type OpenPanel = (to: PanelParams, over?: boolean) => void;

export const PanelsContext = createContext<OpenPanel>(() => {});
export const useOpenPanel = () => useContext(PanelsContext);
