import { describe, expect, it } from 'vitest';
import type { AgentCard, Block } from '../../shared/state';
import {
  back,
  currentStep,
  enterAgent,
  findAgent,
  openAgent,
  toggleChanges,
} from './drawer';

const card = (key: string, items: Block[] = []): AgentCard => ({
  kind: 'agent',
  key,
  id: `toolu_${key}`,
  tool: 'Agent',
  description: key,
  prompt: '',
  state: 'running',
  steps: 0,
  items,
});

describe('findAgent', () => {
  const inner = card('2');
  const outer = card('1', [
    { kind: 'say', key: '9', text: 'x', streaming: false },
    inner,
  ]);
  const items: Block[] = [{ kind: 'user', key: '0', text: 'hi' }, outer];

  it('follows the path through nested cards', () => {
    expect(findAgent(items, ['1'])).toBe(outer);
    expect(findAgent(items, ['1', '2'])).toBe(inner);
  });

  it('returns null when a card on the path is missing', () => {
    expect(findAgent(items, [])).toBeNull();
    expect(findAgent(items, ['2'])).toBeNull();
    expect(findAgent(items, ['1', '3'])).toBeNull();
    expect(findAgent(items, ['0'])).toBeNull();
  });

  it('finds the card again in a newer conversation', () => {
    const newer: Block[] = [...items, card('5')];
    const updated = card('1', [
      card('2', [{ kind: 'say', key: '7', text: '新', streaming: true }]),
    ]);
    newer[1] = updated;
    expect(findAgent(newer, ['1', '2'])?.items).toHaveLength(1);
  });
});

describe('side panel', () => {
  it('shows either the changes or one sub-agent', () => {
    const a = openAgent('1');
    expect(a).toEqual({ kind: 'agent', path: ['1'] });
    expect(toggleChanges(a)).toEqual({ kind: 'changes' });
    expect(toggleChanges({ kind: 'changes' })).toBeNull();
    expect(toggleChanges(null)).toEqual({ kind: 'changes' });
  });

  it('goes into nested sub-agents and back out', () => {
    const a = enterAgent(openAgent('1'), '2');
    expect(a).toEqual({ kind: 'agent', path: ['1', '2'] });
    expect(back(a)).toEqual({ kind: 'agent', path: ['1'] });
    expect(back(openAgent('1'))).toBeNull();
    expect(enterAgent({ kind: 'changes' }, '2')).toEqual({
      kind: 'agent',
      path: ['2'],
    });
  });
});

describe('currentStep', () => {
  const step = (key: string, done: boolean) => ({
    kind: 'tool' as const,
    key,
    id: key,
    tool: 'Bash',
    input: { command: `run ${key}` },
    state: done ? ('done' as const) : ('running' as const),
  });

  it('is the unfinished last step', () => {
    expect(
      currentStep([
        { kind: 'steps', key: '1', steps: [step('a', true), step('b', false)] },
      ])?.key,
    ).toBe('b');
  });

  it('is null when the last step finished or the sub-agent is talking', () => {
    expect(
      currentStep([{ kind: 'steps', key: '1', steps: [step('a', true)] }]),
    ).toBeNull();
    expect(
      currentStep([
        { kind: 'steps', key: '1', steps: [step('a', false)] },
        { kind: 'say', key: '2', text: '…', streaming: true },
      ]),
    ).toBeNull();
    expect(currentStep([])).toBeNull();
  });
});
