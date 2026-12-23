import { describe, expect, it } from 'vitest';
import type { AgentCard, Block, Step } from '../../../shared/state';
import { agentList, currentStep, findAgent } from './agents';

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

describe('agentList', () => {
  it('lists every sub-agent depth first with the path to open it', () => {
    const deep = card('3');
    const inner = card('2', [deep]);
    const items: Block[] = [
      { kind: 'user', key: '0', text: 'hi' },
      card('1', [
        { kind: 'say', key: '9', text: 'x', streaming: false },
        inner,
      ]),
      { kind: 'say', key: '4', text: 'y', streaming: false },
      card('5'),
    ];
    expect(
      agentList(items).map((a) => [a.card.key, a.path.join('/'), a.depth]),
    ).toEqual([
      ['1', '1', 0],
      ['2', '1/2', 1],
      ['3', '1/2/3', 2],
      ['5', '5', 0],
    ]);
    expect(agentList(items)[2].card).toBe(deep);
  });

  it('is empty when the task started no sub-agent', () => {
    expect(agentList([{ kind: 'user', key: '0', text: 'hi' }])).toEqual([]);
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

  const group = (key: string, steps: Step[]): Block => ({
    kind: 'steps',
    key,
    steps,
    rows: steps,
  });

  it('is the unfinished last step', () => {
    expect(
      currentStep([group('1', [step('a', true), step('b', false)])])?.key,
    ).toBe('b');
  });

  it('is null when the last step finished or the sub-agent is talking', () => {
    expect(currentStep([group('1', [step('a', true)])])).toBeNull();
    expect(
      currentStep([
        group('1', [step('a', false)]),
        { kind: 'say', key: '2', text: '…', streaming: true },
      ]),
    ).toBeNull();
    expect(currentStep([])).toBeNull();
  });
});
