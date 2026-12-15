import fs from 'node:fs';
import type { Note } from './notify';

// Shows one system notification; onClick runs when the user clicks it.
export type Notifier = (note: Note, onClick: () => void) => void;

const clip = (v: unknown, max: number) =>
  typeof v === 'string' ? v.slice(0, max) : '';

// checkNote accepts only what the renderer may put in a notification, so a bad call shows nothing.
export function checkNote(v: unknown): Note | null {
  if (!v || typeof v !== 'object') return null;
  const o = v as Record<string, unknown>;
  const key = clip(o.key, 300);
  const title = clip(o.title, 200);
  const body = clip(o.body, 300);
  if (!key || !title || !body) return null;
  return { key, title, body };
}

type Shown = { on(event: 'click', fn: () => void): void; show(): void };

// electronNotifier keeps each notification referenced until clicked or closed, or its click is lost to GC.
export function electronNotifier(
  make: (o: { title: string; body: string }) => Shown & {
    on(event: 'close', fn: () => void): void;
  },
): Notifier {
  const live = new Set<unknown>();
  return (note, onClick) => {
    const n = make({ title: note.title, body: note.body });
    live.add(n);
    n.on('click', () => {
      live.delete(n);
      onClick();
    });
    n.on('close', () => live.delete(n));
    n.show();
  };
}

// fileNotifier appends each notification as a JSON line instead of showing it, for e2e.
export function fileNotifier(file: string): Notifier {
  return (note) => {
    fs.appendFileSync(file, `${JSON.stringify(note)}\n`);
  };
}
