import type { Project } from './types';

// A project as lists show it. What a client remembers of a device it cannot reach is only this: without the script and
// the environment it must not be shown, or saved, as the project itself.
export type ListedProject = Omit<Project, 'init_script' | 'agent_startup_env'>;

// How many theme colors letter icons cycle through; clients map 0..TONES-1 to their palette.
export const TONES = 5;

// The first character of the name (Latin letters upper-cased) and a color fixed by the name.
export function letterIcon(name: string): { letter: string; tone: number } {
  const first = [...name.trim()][0];
  let sum = 0;
  for (const ch of name) sum += ch.codePointAt(0) ?? 0;
  return { letter: first ? first.toUpperCase() : '?', tone: sum % TONES };
}

// The last two folders of a path, enough to tell projects of one name apart.
export const pathTail = (path: string) =>
  path
    .replace(/[\\/]+$/, '')
    .split(/[\\/]/)
    .slice(-2)
    .join('/');

// Display label per path: names repeated on the same device get "名称 · 路径最后两段".
export function projectLabels(projects: ListedProject[]): Map<string, string> {
  const count = new Map<string, number>();
  for (const p of projects) count.set(p.name, (count.get(p.name) ?? 0) + 1);
  return new Map(
    projects.map((p) => [
      p.path,
      (count.get(p.name) ?? 0) > 1 ? `${p.name} · ${pathTail(p.path)}` : p.name,
    ]),
  );
}

// Recently used projects first (by their last new task), then the others by name.
export function sortProjects(projects: Project[]): Project[] {
  const used = (p: Project) =>
    p.last_used_at ? Date.parse(p.last_used_at) : 0;
  return [...projects].sort(
    (a, b) => used(b) - used(a) || a.name.localeCompare(b.name),
  );
}

// Looks up the label of a task directory among the projects of its device ('' is this device).
export function projectNamer(
  byDevice: Record<string, ListedProject[] | undefined>,
): (device: string, workdir: string) => string | undefined {
  const labels = new Map<string, Map<string, string>>();
  return (device, workdir) => {
    let l = labels.get(device);
    if (!l) labels.set(device, (l = projectLabels(byDevice[device] ?? [])));
    return l.get(workdir);
  };
}
