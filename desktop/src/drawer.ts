import type { AgentCard, Block, Step } from '../../shared/state';

// Side is what the right-hand panel shows; the changes list and a sub-agent share one spot.
// A sub-agent is kept as the path of card keys, so it is looked up again in every new conversation.
export type Side =
  | { kind: 'changes' }
  | { kind: 'agent'; path: string[] }
  | null;

export function findAgent(items: Block[], path: string[]): AgentCard | null {
  let found: AgentCard | null = null;
  let list = items;
  for (const key of path) {
    const next = list.find(
      (b): b is AgentCard => b.kind === 'agent' && b.key === key,
    );
    if (!next) return null;
    found = next;
    list = next.items;
  }
  return found;
}

export const toggleChanges = (s: Side): Side =>
  s?.kind === 'changes' ? null : { kind: 'changes' };

export const openAgent = (key: string): Side => ({
  kind: 'agent',
  path: [key],
});

export const enterAgent = (s: Side, key: string): Side => ({
  kind: 'agent',
  path: s?.kind === 'agent' ? [...s.path, key] : [key],
});

export const back = (s: Side): Side =>
  s?.kind === 'agent' && s.path.length > 1
    ? { kind: 'agent', path: s.path.slice(0, -1) }
    : null;

// currentStep is the step a running sub-agent is on, if its last block is an unfinished step.
export function currentStep(items: Block[]): Step | null {
  const last = items[items.length - 1];
  if (last?.kind !== 'steps') return null;
  const step = last.steps[last.steps.length - 1];
  return step.state === 'running' ? step : null;
}
