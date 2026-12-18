import { agentName } from './format';
import type {
  AgentKind,
  Extension,
  ExtensionKind,
  FoundExtension,
  MCPSummary,
} from './types';

// Words and grouping for a device's skill and MCP library (plan agent-extensions).

const byName = <T extends { name: string }>(a: T, b: T) =>
  a.name.localeCompare(b.name);

function mcpLine(m: MCPSummary | undefined): string {
  if (!m) return '';
  return [m.type, m.command || m.url].filter(Boolean).join(' · ');
}

function sourceText(e: Extension): string {
  if (e.origin === 'copy') return `复制自 ${e.copied_from || '其他设备'}`;
  const src = e.source;
  if (!src) return '链接';
  if (src.plugin) {
    const who = src.agent ? `${agentName[src.agent]} ` : '';
    return `链接 ${who}插件 ${src.plugin}`;
  }
  return `链接 ${src.path}`;
}

// extensionDetail is the second line of a library entry.
export function extensionDetail(e: Extension): string {
  if (e.status !== 'ok') {
    return [e.status_text || '读不到', '任务开始时跳过'].join(' · ');
  }
  const vars = e.mcp?.env_keys?.length ?? 0;
  return [
    e.kind === 'mcp' ? mcpLine(e.mcp) : (e.description ?? ''),
    sourceText(e),
    vars ? `${vars} 个环境变量` : '',
  ]
    .filter(Boolean)
    .join(' · ');
}

export function agentTags(e: { agents: AgentKind[] }): string[] {
  return e.agents.map((a) => agentName[a]);
}

export type Group<T> = { key: string; title: string; items: T[] };

// libraryGroups lists skills, then MCP servers, each by name.
export function libraryGroups(items: Extension[]): Group<Extension>[] {
  const kinds: [ExtensionKind, string][] = [
    ['skill', '技能'],
    ['mcp', 'MCP'],
  ];
  return kinds
    .map(([kind, word]) => {
      const list = items.filter((e) => e.kind === kind).sort(byName);
      return { key: kind, title: `${word} · ${list.length}`, items: list };
    })
    .filter((g) => g.items.length > 0);
}

function scanKey(f: FoundExtension): [number, string, string] {
  if (!f.agent) return [9, 'shared', '多个 Agent 共用'];
  const who = agentName[f.agent];
  const order = f.agent === 'claude-code' ? 0 : 3;
  if (f.plugin)
    return [
      order + 1,
      `${f.agent}:plugin:${f.plugin}`,
      `${who} · 插件 ${f.plugin}`,
    ];
  if (f.kind === 'mcp') return [order + 2, `${f.agent}:mcp`, `${who} · MCP`];
  return [order, `${f.agent}:skill`, `${who} · 技能`];
}

// scanGroups groups what a scan found the way the agents keep it: each agent's own skills, plugins and MCP, then the shared folder.
export function scanGroups(found: FoundExtension[]): Group<FoundExtension>[] {
  const groups = new Map<string, Group<FoundExtension> & { order: number }>();
  for (const f of found) {
    const [order, key, title] = scanKey(f);
    let g = groups.get(key);
    if (!g) {
      g = { key, title, items: [], order };
      groups.set(key, g);
    }
    g.items.push(f);
  }
  return [...groups.values()]
    .sort((a, b) => a.order - b.order || a.title.localeCompare(b.title))
    .map(({ key, title, items }) => ({
      key,
      title,
      items: items.sort(byName),
    }));
}

// selectable: what is already in the library, or cannot be read, cannot be picked.
export function selectable(f: FoundExtension): boolean {
  return !f.imported && f.status === 'ok';
}

// copyWarning tells the owner that copying an MCP server copies its secrets too; '' when it has none.
export function copyWarning(
  name: string,
  m: MCPSummary | undefined,
  toDevice: string,
): string {
  const keys = [...(m?.env_keys ?? []), ...(m?.header_keys ?? [])];
  if (!keys.length) return '';
  return `${name} 的配置里有 ${keys.length} 个环境变量或请求头（${keys.join('、')}），会一起复制到 ${toDevice}。只经两台设备之间的加密连接传输，不经过服务端保存。`;
}

export function toggle(s: Set<string>, id: string): Set<string> {
  const next = new Set(s);
  if (next.has(id)) next.delete(id);
  else next.add(id);
  return next;
}

export function importLabel(verb: string, n: number): string {
  return n ? `${verb} ${n} 项` : verb;
}

export const hostSwitchTitle = '也使用这台设备上 Agent 自己装的技能和 MCP';

export function hostSwitchDetail(on: boolean): string {
  return on
    ? '已打开：这台设备上的任务也会加载 Agent 自己装的插件、技能和 MCP'
    : '关闭时，Rift 的任务只加载下面这些和项目里自带的';
}

const allAgents: AgentKind[] = ['claude-code', 'agy'];

// forAgent is the library as one agent's settings page lists it: only what that agent can load (decision 0123).
export function forAgent(items: Extension[], agent: AgentKind): Extension[] {
  return items.filter((e) => e.agents.includes(agent));
}

export function onFor(e: Extension, agent: AgentKind): boolean {
  return (e.enabled_agents ?? []).includes(agent);
}

// otherOn tags an entry the other agent loads too, or only the other agent.
export function otherOn(e: Extension, agent: AgentKind): string {
  const other = allAgents.filter((a) => a !== agent && onFor(e, a));
  if (other.length === 0) return '';
  const names = other.map((a) => agentName[a]).join('、');
  return onFor(e, agent) ? `${names} 也启用` : `${names} 启用`;
}

// withAgent is the agents an entry loads for after switching agent on or off.
export function withAgent(
  e: Extension,
  agent: AgentKind,
  on: boolean,
): AgentKind[] {
  return allAgents.filter((a) => (a === agent ? on : onFor(e, a)));
}

export function hostSwitchTitleFor(agent: AgentKind): string {
  return `也加载这台设备上 ${agentName[agent]} 自己装的技能和 MCP`;
}
