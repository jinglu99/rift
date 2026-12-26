import { describe, expect, it } from 'vitest';
import { toolLines, withoutTool, withTool } from '../../shared/devicetools';
import { routes } from '../../shared/routes';
import { taskOf } from '../../shared/state';
import type { DeviceTask } from '../../shared/state';
import type { DeviceTool } from '../../shared/types';

describe('what a device has', () => {
  it('is one line for each kind there is', () => {
    expect(
      toolLines([
        { kind: 'command', name: 'git' },
        { kind: 'system', name: 'macos', note: 'arm64' },
        { kind: 'mcp', name: 'docs', off: true },
        { kind: 'command', name: 'go' },
        { kind: 'other', name: '公司内网' },
      ]),
    ).toEqual([
      { label: '系统', text: 'macOS' },
      { label: 'MCP', text: 'docs（没打开）' },
      { label: '命令', text: 'git、go' },
    ]);
  });

  it('reads the commands by name, whatever order they come in and whatever the case', () => {
    // As Rift lists them, by what they are for; Zig is not on its list, and sorts the same as the rest.
    const commands = [
      'git',
      'Docker',
      'go',
      'node',
      'npm',
      'python3',
      'uv',
      'make',
      'psql',
      'redis-cli',
      'sqlite3',
      'aws',
      'Zig',
      'agy',
    ];
    const tools: DeviceTool[] = [
      { kind: 'mcp', name: 'zeta' },
      ...commands.map((name) => ({ kind: 'command' as const, name })),
      { kind: 'mcp', name: 'alpha' },
    ];
    expect(toolLines(tools)).toEqual([
      { label: 'MCP', text: 'zeta、alpha' },
      {
        label: '命令',
        text: 'agy、aws、Docker、git、go、make、node、npm、psql、python3、redis-cli、sqlite3、uv、Zig',
      },
    ]);
    // What Rift told of the device is left as it came.
    expect(tools.map((t) => t.name)).toEqual(['zeta', ...commands, 'alpha']);
  });

  it('takes what the user says of it', () => {
    const one = withTool([], { name: ' 公司内网 ', note: ' ' });
    expect(one).toEqual([{ name: '公司内网' }]);
    const two = withTool(one, { name: '真机', note: '安卓 16' });
    expect(withoutTool(two, '公司内网')).toEqual([
      { name: '真机', note: '安卓 16' },
    ]);
    expect(routes.setDeviceSettings('d1', { tools: two }).body).toEqual({
      tools: two,
    });
    expect(routes.setDeviceSettings('d1', { tools: [] }).body).toEqual({
      tools: [],
    });
  });

  it('finds a task that was given to another device', () => {
    const at = (device: string, id: string) => ({ device, id }) as DeviceTask;
    const tasks = { t_1: at('', 't_1'), 'd1/t_2': at('d1', 't_2') };
    expect(taskOf(tasks, '', 't_1')?.device).toBe('');
    expect(taskOf(tasks, '', 't_2')?.device).toBe('d1');
    expect(taskOf(tasks, '', 't_3')).toBeUndefined();
  });
});
