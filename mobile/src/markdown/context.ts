import type { ImageLoader } from '@shared/mdimage';
import type { ExistsLoader, Kind, PathRef } from '@shared/pathlinks';
import type { ImageSource } from 'expo-image';
import { createContext, useContext } from 'react';

// Where what a task's conversation shows and points at is found.
export type Media = {
  workdir: string;
  // An attachment of the task, by its id.
  attachment(id: string): ImageSource | undefined;
  // Images and paths of the project, by their path in it.
  images: ImageLoader;
  exists: ExistsLoader;
  // Grows as the agent may have changed files, so what was missing or read is looked at again.
  gen: number;
  openImage(name: string, source: ImageSource): void;
  // Absent where there is nothing to open a path with.
  openPath?(ref: PathRef & { kind: Kind }): void;
};

export const MediaContext = createContext<Media | null>(null);
export const useMedia = () => useContext(MediaContext);
