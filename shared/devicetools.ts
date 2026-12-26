import type { DeviceTool, OwnTool, ToolKind } from './types';

// What a device has that a task may need, as the settings show it (decision 0208).

const systems: Record<string, string> = {
  macos: 'macOS',
  linux: 'Linux',
  windows: 'Windows',
};

const groups: [string, ToolKind[]][] = [
  ['系统', ['system']],
  ['技能', ['skill']],
  ['MCP', ['mcp']],
  ['命令', ['command']],
];

export type ToolLine = { label: string; text: string };

// toolLines are what Rift found on the device, a line for each kind there is; what the user wrote is shown apart.
export const toolLines = (tools: DeviceTool[]): ToolLine[] =>
  groups
    .map(([label, kinds]) => ({
      label,
      text: tools
        .filter((t) => kinds.includes(t.kind))
        .map((t) => {
          const name =
            t.kind === 'system' ? (systems[t.name] ?? t.name) : t.name;
          return t.off ? `${name}（没打开）` : name;
        })
        .join('、'),
    }))
    .filter((l) => l.text);

export const withTool = (list: OwnTool[], t: OwnTool): OwnTool[] => [
  ...list,
  { name: t.name.trim(), ...(t.note?.trim() ? { note: t.note.trim() } : {}) },
];

export const withoutTool = (list: OwnTool[], name: string): OwnTool[] =>
  list.filter((t) => t.name !== name);

export const toolsText = {
  title: '有什么工具',
  hint: 'Agent 派活时，需要什么就去有它的设备。Rift 看不出来的写在这里，例如“公司内网”“安卓真机”。',
  name: '名字，例如：公司内网',
  note: '说明（可不填）',
};
