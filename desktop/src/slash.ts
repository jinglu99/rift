import type { SlashCommand } from '../../shared/types';

// Commands matching what is typed, or undefined when the text is not a bare "/name" at the start.
// Name prefixes come first, then names or descriptions that merely contain the query; Claude's order is kept within each.
export function matchCommands(
  list: SlashCommand[],
  text: string,
): SlashCommand[] | undefined {
  const m = /^\/(\S*)$/.exec(text);
  if (!m) return undefined;
  const q = m[1].toLowerCase();
  const prefix: SlashCommand[] = [];
  const rest: SlashCommand[] = [];
  for (const c of list) {
    const name = c.name.toLowerCase();
    if (name.startsWith(q)) prefix.push(c);
    else if (name.includes(q) || c.description.toLowerCase().includes(q))
      rest.push(c);
  }
  return [...prefix, ...rest];
}

export function complete(c: SlashCommand): string {
  return `/${c.name} `;
}

export type SlashAction =
  | { kind: 'move'; index: number }
  | { kind: 'pick' }
  | { kind: 'close' };

// What a key does while the list is open; null leaves the key to the input.
export function slashKey(
  key: string,
  index: number,
  count: number,
): SlashAction | null {
  if (key === 'Escape') return { kind: 'close' };
  if (count === 0) return null;
  switch (key) {
    case 'ArrowDown':
      return { kind: 'move', index: (index + 1) % count };
    case 'ArrowUp':
      return { kind: 'move', index: (index - 1 + count) % count };
    case 'Enter':
    case 'Tab':
      return { kind: 'pick' };
  }
  return null;
}

// shouldFetchCommands decides when the composer asks riftd for the menu: ahead of the first "/", once per agent and
// folder; after a failure only when "/" is typed again.
export function shouldFetchCommands(s: {
  ready: boolean;
  key: string;
  typing: boolean;
  have?: string;
  loading?: string;
  failed?: string;
}): boolean {
  if (!s.ready || s.have === s.key || s.loading === s.key) return false;
  return s.failed !== s.key || s.typing;
}
