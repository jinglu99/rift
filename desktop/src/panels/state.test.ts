import { describe, expect, it } from 'vitest';
import {
  closePanel,
  closedPanels,
  loadPanels,
  panelsKey,
  type Panels,
  savePanels,
  showAdd,
  showPanel,
  togglePanels,
} from './state';

const store = (v: Record<string, string> = {}) => ({
  data: v,
  getItem: (k: string) => v[k] ?? null,
  setItem: (k: string, x: string) => {
    v[k] = x;
  },
});

describe('panelsKey', () => {
  it('is per device and task', () => {
    expect(panelsKey('', 't1')).toBe('rift.panels./t1');
    expect(panelsKey('mbp', 't1')).toBe('rift.panels.mbp/t1');
  });
});

describe('panel tabs', () => {
  it('opens the add page when nothing is open yet', () => {
    expect(togglePanels(closedPanels)).toEqual({
      open: true,
      tabs: [],
      active: null,
    });
    expect(
      togglePanels({ open: true, tabs: ['review'], active: 'review' }),
    ).toEqual({ open: false, tabs: ['review'], active: 'review' });
  });

  it('adds a panel once and switches to it', () => {
    const a = showPanel(closedPanels, 'review');
    expect(a).toEqual({ open: true, tabs: ['review'], active: 'review' });
    const b = showPanel(a, 'agents');
    expect(b).toEqual({
      open: true,
      tabs: ['review', 'agents'],
      active: 'agents',
    });
    expect(showPanel(b, 'review')).toEqual({ ...b, active: 'review' });
    expect(showAdd(b)).toEqual({ ...b, active: null });
  });

  it('closing a tab moves to its neighbour, then to the add page', () => {
    const p: Panels = {
      open: true,
      tabs: ['review', 'agents'],
      active: 'review',
    };
    expect(closePanel(p, 'review')).toEqual({
      open: true,
      tabs: ['agents'],
      active: 'agents',
    });
    expect(closePanel({ ...p, active: 'agents' }, 'agents').active).toBe(
      'review',
    );
    expect(closePanel({ ...p, active: 'agents' }, 'review').active).toBe(
      'agents',
    );
    expect(
      closePanel({ open: true, tabs: ['agents'], active: 'agents' }, 'agents'),
    ).toEqual({ open: true, tabs: [], active: null });
  });
});

describe('loadPanels / savePanels', () => {
  it('reads back what was saved for the task', () => {
    const s = store();
    const p: Panels = {
      open: true,
      tabs: ['agents', 'review', 'background', 'side', 'terminal'],
      active: 'terminal',
    };
    savePanels(s, panelsKey('', 't1'), p);
    expect(loadPanels(s, panelsKey('', 't1'))).toEqual(p);
    expect(loadPanels(s, panelsKey('', 't2'))).toEqual(closedPanels);
  });

  it.each([
    ['not JSON', '{'],
    ['not an object', '[1]'],
    ['open is not a boolean', '{"open":"yes","tabs":[],"active":null}'],
    ['tabs is not a list', '{"open":true,"tabs":"review","active":null}'],
  ])('falls back to nothing open when the value is %s', (_, raw) => {
    expect(loadPanels(store({ k: raw }), 'k')).toEqual(closedPanels);
  });

  it('drops unknown or repeated tabs and an active tab that is not open', () => {
    expect(
      loadPanels(
        store({
          k: '{"open":true,"tabs":["review","notes","review",3],"active":"agents"}',
        }),
        'k',
      ),
    ).toEqual({ open: true, tabs: ['review'], active: null });
  });

  it('keeps working when storage throws', () => {
    const broken = {
      getItem: () => {
        throw new Error('denied');
      },
      setItem: () => {
        throw new Error('full');
      },
    };
    expect(loadPanels(broken, 'k')).toEqual(closedPanels);
    expect(() => savePanels(broken, 'k', closedPanels)).not.toThrow();
  });
});

describe('detail tab', () => {
  it('opens like any panel but is not restored, since what it showed is not saved', () => {
    const p = showPanel(
      { open: true, tabs: ['review'], active: 'review' },
      'detail',
    );
    expect(p).toEqual({
      open: true,
      tabs: ['review', 'detail'],
      active: 'detail',
    });
    const s = store();
    savePanels(s, 'k', p);
    expect(loadPanels(s, 'k')).toEqual({
      open: true,
      tabs: ['review'],
      active: null,
    });
  });
});
