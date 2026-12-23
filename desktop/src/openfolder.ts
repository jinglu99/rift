import fs from 'node:fs';
import path from 'node:path';

// folderTarget is what to select in the file manager so that it shows the inside of dir, or '' when dir is gone. dir is
// never opened as such: one named like an application would start it.
export function folderTarget(dir: string): string {
  try {
    const inside = fs.readdirSync(dir).filter((n) => !n.startsWith('.'));
    return inside.length > 0 ? path.join(dir, inside.sort()[0]) : dir;
  } catch {
    return '';
  }
}
