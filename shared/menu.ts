import type { IconName } from './icons';

export type MenuItem = {
  label: string;
  icon?: IconName;
  onPick?: () => void;
  disabled?: boolean;
  hint?: string;
  // A path under the label.
  path?: string;
  // A project's name, for its letter icon.
  project?: string;
  danger?: boolean;
  // One of several choices, and whether it is the current one.
  checked?: boolean;
  // Opens another menu beside this one instead of doing something.
  sub?: MenuItem[];
  // A line sets it apart from what is above it.
  apart?: boolean;
};

export type MenuEntry = MenuItem | { heading: string } | { note: string };
