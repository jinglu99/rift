import type { AgentCard, Block } from '../../../shared/state';

export { currentStep, findAgent } from '../../../shared/agents';

export type AgentEntry = { card: AgentCard; path: string[]; depth: number };

// agentList is every sub-agent of the task, nested ones right after their parent.
export function agentList(items: Block[], parent: string[] = []): AgentEntry[] {
  return items.flatMap((b) => {
    if (b.kind !== 'agent') return [];
    const path = [...parent, b.key];
    return [
      { card: b, path, depth: parent.length },
      ...agentList(b.items, path),
    ];
  });
}
