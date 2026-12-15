import type { AgentCard, Block, Step } from './state';

// A sub-agent is opened by the path of card keys, so it is looked up again in every new conversation.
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

// currentStep is the step a running sub-agent is on, if its last block is an unfinished step.
export function currentStep(items: Block[]): Step | null {
  const last = items[items.length - 1];
  if (last?.kind !== 'steps') return null;
  const step = last.steps[last.steps.length - 1];
  return step.state === 'running' ? step : null;
}
