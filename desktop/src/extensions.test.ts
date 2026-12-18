import { describe, expect, it } from 'vitest';
import {
  agentTags,
  copyWarning,
  extensionDetail,
  forAgent,
  hostSwitchTitleFor,
  onFor,
  otherOn,
  withAgent,
  hostSwitchDetail,
  importLabel,
  libraryGroups,
  scanGroups,
  selectable,
  toggle,
} from '../../shared/extensions';
import type { Extension, FoundExtension } from '../../shared/types';

const ext = (over: Partial<Extension>): Extension => ({
  id: 'x_1',
  kind: 'skill',
  name: 'feishu',
  origin: 'link',
  enabled: true,
  enabled_agents: ['claude-code', 'agy'],
  status: 'ok',
  agents: ['claude-code', 'agy'],
  ...over,
});

const found = (over: Partial<FoundExtension>): FoundExtension => ({
  id: 'claude-code:skill:/h/.claude/skills/a',
  agent: 'claude-code',
  kind: 'skill',
  name: 'a',
  path: '/h/.claude/skills/a',
  imported: false,
  status: 'ok',
  ...over,
});

describe('extensionDetail', () => {
  it('says where a linked skill comes from', () => {
    expect(
      extensionDetail(
        ext({
          description: '飞书文档',
          source: { agent: 'claude-code', path: '/h/.claude/skills/feishu' },
        }),
      ),
    ).toBe('飞书文档 · 链接 /h/.claude/skills/feishu');
  });

  it('names the plugin a skill was linked from', () => {
    expect(
      extensionDetail(
        ext({
          source: {
            agent: 'claude-code',
            path: '/p/skills/b',
            plugin: 'superpowers',
          },
        }),
      ),
    ).toBe('链接 Claude Code 插件 superpowers');
  });

  it('names the device a copy came from', () => {
    expect(extensionDetail(ext({ origin: 'copy', copied_from: 'mbp' }))).toBe(
      '复制自 mbp',
    );
  });

  it('describes an MCP server by type, command and how many variables it has', () => {
    expect(
      extensionDetail(
        ext({
          kind: 'mcp',
          mcp: { type: 'stdio', command: 'npx', env_keys: ['A', 'B'] },
          source: { agent: 'claude-code', path: '/h/.claude.json' },
        }),
      ),
    ).toBe('stdio · npx · 链接 /h/.claude.json · 2 个环境变量');
  });

  it('puts the problem first when the source is gone', () => {
    expect(
      extensionDetail(
        ext({ status: 'missing', status_text: '来源已不存在：/x' }),
      ),
    ).toBe('来源已不存在：/x · 任务开始时跳过');
  });
});

describe('agentTags', () => {
  it('lists the agents by their names', () => {
    expect(agentTags(ext({}))).toEqual(['Claude Code', 'Antigravity']);
  });
});

describe('libraryGroups', () => {
  it('splits skills from MCP servers, each by name', () => {
    const g = libraryGroups([
      ext({ id: '1', name: 'z' }),
      ext({ id: '2', kind: 'mcp', name: 'c7' }),
      ext({ id: '3', name: 'a' }),
    ]);
    expect(g.map((x) => [x.title, x.items.map((i) => i.id)])).toEqual([
      ['技能 · 2', ['3', '1']],
      ['MCP · 1', ['2']],
    ]);
  });
});

describe('scanGroups', () => {
  it('groups by agent and plugin, with the shared folder last', () => {
    const g = scanGroups([
      found({ id: 's', agent: undefined, path: '/h/.agents/skills/s' }),
      found({ id: 'p', plugin: 'superpowers' }),
      found({ id: 'm', kind: 'mcp' }),
      found({ id: 'k' }),
      found({ id: 'g', agent: 'agy' }),
    ]);
    expect(g.map((x) => [x.title, x.items.map((i) => i.id)])).toEqual([
      ['Claude Code · 技能', ['k']],
      ['Claude Code · 插件 superpowers', ['p']],
      ['Claude Code · MCP', ['m']],
      ['Antigravity · 技能', ['g']],
      ['多个 Agent 共用', ['s']],
    ]);
  });

  it('lets only what can be imported be picked', () => {
    expect(selectable(found({}))).toBe(true);
    expect(selectable(found({ imported: true }))).toBe(false);
    expect(selectable(found({ status: 'invalid' }))).toBe(false);
  });
});

describe('copyWarning', () => {
  it('says the secrets go along, and how', () => {
    const w = copyWarning(
      'ollama',
      { type: 'stdio', env_keys: ['HOST'], header_keys: ['Authorization'] },
      'mbp',
    );
    expect(w).toContain(
      'ollama 的配置里有 2 个环境变量或请求头（HOST、Authorization）',
    );
    expect(w).toContain('会一起复制到 mbp');
    expect(w).toContain('不经过服务端保存');
  });

  it('says nothing for a server without them', () => {
    expect(copyWarning('c7', { type: 'stdio' }, 'mbp')).toBe('');
    expect(copyWarning('c7', undefined, 'mbp')).toBe('');
  });
});

describe('selection', () => {
  it('toggles ids and counts them in the button', () => {
    const s = toggle(toggle(new Set<string>(), 'a'), 'b');
    expect([...toggle(s, 'a')]).toEqual(['b']);
    expect(importLabel('导入', 0)).toBe('导入');
    expect(importLabel('复制', 2)).toBe('复制 2 项');
  });
});

describe('hostSwitchDetail', () => {
  it('explains both positions', () => {
    expect(hostSwitchDetail(false)).toContain('只加载下面这些和项目里自带的');
    expect(hostSwitchDetail(true)).toContain('也会加载');
  });
});

describe('per agent', () => {
  it('shows only what the agent can load and whether the other one has it on', () => {
    const items = [
      ext({ id: 'a', name: 'a', enabled_agents: ['claude-code', 'agy'] }),
      ext({ id: 'b', name: 'b', enabled_agents: ['agy'] }),
      ext({ id: 'c', name: 'c', agents: ['agy'], enabled_agents: ['agy'] }),
    ];
    expect(forAgent(items, 'claude-code').map((e) => e.id)).toEqual(['a', 'b']);
    expect(onFor(items[0], 'claude-code')).toBe(true);
    expect(onFor(items[1], 'claude-code')).toBe(false);
    expect(otherOn(items[0], 'claude-code')).toBe('Antigravity 也启用');
    expect(otherOn(items[1], 'claude-code')).toBe('Antigravity 启用');
    expect(otherOn(ext({ enabled_agents: [] }), 'claude-code')).toBe('');
  });

  it('switches one agent and keeps the other', () => {
    expect(
      withAgent(ext({ enabled_agents: ['agy'] }), 'claude-code', true),
    ).toEqual(['claude-code', 'agy']);
    expect(
      withAgent(
        ext({ enabled_agents: ['claude-code', 'agy'] }),
        'claude-code',
        false,
      ),
    ).toEqual(['agy']);
  });

  it('names the host switch after the agent', () => {
    expect(hostSwitchTitleFor('claude-code')).toBe(
      '也加载这台设备上 Claude Code 自己装的技能和 MCP',
    );
  });
});
