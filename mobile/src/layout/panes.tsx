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

export const usePanes = () => useContext(PanesContext);
