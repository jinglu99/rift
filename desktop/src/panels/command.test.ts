import { describe, expect, it } from 'vitest';
import { carried, commanded, panelHash, panelTask } from './command';
import { closedPanels, type PanelKind } from './state';

const at = { agentPath: ['a', 'b'], backgroundKey: 'k', detailKey: 'd' };
const on = (active: PanelKind | null) => ({
  open: true,
  tabs: active ? [active] : [],
  active,
});

describe('carried', () => {
  it.each([
    ['agents', { kind: 'agents', path: ['a', 'b'] }],
    ['background', { kind: 'background', key: 'k' }],
    ['detail', { kind: 'detail', key: 'd' }],
    ['review', null],
    [null, null],
  ] as const)('from %s', (active, want) => {
    expect(carried(on(active), at)).toEqual(want);
  });

  it('is nothing when the panel shows its list', () => {
    const none = { agentPath: [], backgroundKey: '', detailKey: null };
    for (const k of ['agents', 'background', 'detail'] as const)
      expect(carried(on(k), none)).toBeNull();
  });
});

describe('commanded', () => {
  it('opens the panel', () => {
    expect(
      commanded(closedPanels, { kind: 'browser', visit: 'http://127.0.0.1' }),
    ).toEqual({ open: true, tabs: ['browser'], active: 'browser' });
  });
});

describe('panelTask', () => {
  it('reads back the task of a panel window, on this device or another', () => {
    for (const key of ['t_1', 'dev 2/t_1'])
      expect(panelTask(panelHash(key))).toBe(key);
  });
  it.each(['', '#', '#panels=', '#other', '#panels=%'])(
    'is null for %j',
    (hash) => {
      expect(panelTask(hash)).toBeNull();
    },
  );
});
