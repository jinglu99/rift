import { describe, expect, it } from 'vitest';
import type { AgentCard, Block, Step } from '../../../shared/state';
import { backgroundList, startTime } from './background';

const step = (
  key: string,
  input: Record<string, unknown>,
  background?: boolean,
): Step => ({
  kind: 'tool',
  key,
  id: `toolu_${key}`,
  tool: 'Bash',
  input,
  state: 'background',
  background,
});

const card = (
  key: string,
  items: Block[],
  background?: boolean,
): AgentCard => ({
  kind: 'agent',
  key,
  id: `toolu_${key}`,
  tool: 'Agent',
  description: `agent ${key}`,
  prompt: '',
  state: 'background',
  background,
  steps: 0,
  items,
});

describe('backgroundList', () => {
  it('lists background steps and sub-agents in order, nested ones too', () => {
    const items: Block[] = [
      { kind: 'user', key: '0', text: 'hi' },
      {
        kind: 'steps',
        key: '1',
        steps: [
          step('1', { command: 'ls' }),
          step(
            '2',
            { command: 'npm run dev', description: '启动开发服务器' },
            true,
          ),
        ],
      },
      card('3', [
        {
          kind: 'steps',
          key: '4',
          steps: [step('4', { command: 'sleep 9' }, true)],
        },
      ]),
      card(
        '5',
        [
          {
            kind: 'steps',
            key: '6',
            steps: [step('6', { command: 'x' }, true)],
          },
        ],
        true,
      ),
    ];
    expect(backgroundList(items).map((e) => [e.kind, e.key, e.label])).toEqual([
      ['step', '2', '启动开发服务器'],
      ['step', '4', 'sleep 9'],
      ['agent', '5', 'agent 5'],
      ['step', '6', 'x'],
    ]);
    const agent = backgroundList(items).find((e) => e.kind === 'agent');
    expect(agent?.kind === 'agent' && agent.path).toEqual(['5']);
  });

  it('falls back to the tool name when a step has no description or command', () => {
    const items: Block[] = [
      {
        kind: 'steps',
        key: '1',
        steps: [{ ...step('1', { command: '  ' }, true), tool: 'Monitor' }],
      },
    ];
    expect(backgroundList(items)[0].label).toBe('Monitor');
  });

  it('is empty when nothing ran in the background', () => {
    expect(
      backgroundList([{ kind: 'steps', key: '1', steps: [step('1', {})] }]),
    ).toEqual([]);
  });
});

describe('startTime', () => {
  it('shows the local hour and minute', () => {
    const d = new Date(2026, 11, 15, 9, 5);
    expect(startTime(d.toISOString())).toBe('09:05');
  });
  it('is empty for a missing or broken time', () => {
    expect(startTime(undefined)).toBe('');
    expect(startTime('')).toBe('');
    expect(startTime('later')).toBe('');
  });
});
