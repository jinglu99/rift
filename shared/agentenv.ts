import type { AgentKind, Project } from './types';

export const AGENT_ENV_KINDS: { kind: AgentKind; label: string }[] = [
  { kind: 'claude-code', label: 'Claude Code' },
  { kind: 'agy', label: 'Antigravity' },
];

export function countScriptLines(script: string | undefined): number {
  const s = (script ?? '').trim();
  if (!s) return 0;
  return s.split('\n').length;
}

export function formatElapsed(ms: number | undefined): string {
  if (ms === undefined || ms < 0) return '';
  return `${(ms / 1000).toFixed(2)}s`;
}

// projectsOverriding lists the projects that set their own startup environment for agent.
export function projectsOverriding(
  projects: Project[],
  agent: AgentKind,
): Project[] {
  return projects.filter((p) => {
    const e = p.agent_startup_env?.[agent];
    return !!e && (!!e.script?.trim() || !!e.no_inherit);
  });
}
