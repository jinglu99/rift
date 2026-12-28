import { createContext, useContext } from 'react';

import type { Size } from './size';

// What the pages need to know about the columns around them.
export type Panes = {
  size: Size;
  split: boolean;
  // The list on the left is on screen.
  list: boolean;
  // Something other than what is on screen waits for the user.
  waiting: boolean;
  // What is open beside the list: a task by its key, a device by its id, a settings page by its name.
  task?: string;
  device?: string;
  setting?: string;
  showList(): void;
  hideList(): void;
};

export const PanesContext = createContext<Panes>({
  size: 'narrow',
  split: false,
  list: false,
  waiting: false,
  showList: () => {},
  hideList: () => {},
});

// Whether what asks is in a list beside a page that is too narrow for its text to share a line with much else. Never on a
// phone, where the list is the page.
export const TightContext = createContext(false);
export const useTight = () => useContext(TightContext);

export const usePanes = () => useContext(PanesContext);
