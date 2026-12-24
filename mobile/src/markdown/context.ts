import type { ImageLoader } from '@shared/mdimage';
import type { ExistsLoader, Kind, PathRef } from '@shared/pathlinks';
import type { ImageSource } from 'expo-image';
import { createContext, useContext, useEffect, useState } from 'react';

// Where what a task's conversation shows and points at is found.
export type Media = {
  workdir: string;
  // Where an image view finds an attachment of the task, by its id.
  attachment(id: string): ImageSource | undefined;
  // Attached images as data URLs, by their id: only what is in one tells an SVG.
  attached: ImageLoader;
  // Images and paths of the project, by their path in it.
  images: ImageLoader;
  exists: ExistsLoader;
  // Grows as the agent may have changed files, so what was missing or read is looked at again.
  gen: number;
  openImage(name: string, source: ImageSource): void;
  // Absent where there is nothing to open a path with.
  openPath?(ref: PathRef & { kind: Kind }): void;
  // Opens an address in the phone's browser, wherever the page is served.
  openUrl(url: string): void;
};

export const MediaContext = createContext<Media | null>(null);
export const useMedia = () => useContext(MediaContext);

// useFound looks something up now and whenever the agent may have changed it.
export function useFound<T>(
  key: string,
  gen: number,
  peek: ((key: string) => T | undefined) | undefined,
  look: ((key: string, gen: number) => Promise<T>) | undefined,
): T | undefined {
  const [got, setGot] = useState(() => (key ? peek?.(key) : undefined));
  useEffect(() => {
    if (!key || !look) return;
    let live = true;
    setGot(peek?.(key));
    void look(key, gen).then((v) => {
      if (live) setGot(v);
    });
    return () => {
      live = false;
    };
  }, [key, gen, peek, look]);
  return got;
}
