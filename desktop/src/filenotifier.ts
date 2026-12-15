import fs from 'node:fs';
import type { Notifier } from './notifier';

// fileNotifier appends each notification as a JSON line instead of showing it, for e2e.
export function fileNotifier(file: string): Notifier {
  return (note) => {
    fs.appendFileSync(file, `${JSON.stringify(note)}\n`);
  };
}
