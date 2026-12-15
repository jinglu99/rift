import type { AgentCard, Block, Step } from '../../../shared/state';

// A step or sub-agent that ran in the background; sub-agents carry the path that opens them.
export type BackgroundEntry =
  | { kind: 'step'; key: string; label: string; step: Step }
  | {
      kind: 'agent';
      key: string;
      label: string;
      card: AgentCard;
      path: string[];
    };

// backgroundList is everything of the task that ran in the background, in conversation order,
// including what nested sub-agents started.
export function backgroundList(
  items: Block[],
  parent: string[] = [],
): BackgroundEntry[] {
  return items.flatMap((b): BackgroundEntry[] => {
    if (b.kind === 'steps')
      return b.steps
        .filter((s) => s.background)
        .map((s) => ({
          kind: 'step',
          key: s.key,
          label: stepLabel(s),
          step: s,
        }));
    if (b.kind !== 'agent') return [];
    const path = [...parent, b.key];
    const inner = backgroundList(b.items, path);
    if (!b.background) return inner;
    return [
      {
        kind: 'agent',
        key: b.key,
        label: b.description || '子 agent',
        card: b,
        path,
      },
      ...inner,
    ];
  });
}

function stepLabel(s: Step): string {
  const text = (v: unknown) => (typeof v === 'string' ? v.trim() : '');
  return text(s.input.description) || text(s.input.command) || s.tool;
}

// startTime is the local hour and minute a background run started, or '' when unknown.
export function startTime(ts: string | undefined): string {
  if (!ts) return '';
  const d = new Date(ts);
  if (Number.isNaN(d.getTime())) return '';
  const two = (n: number) => String(n).padStart(2, '0');
  return `${two(d.getHours())}:${two(d.getMinutes())}`;
}
