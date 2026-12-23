import { useState } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { usePanels } from './usePanels';

afterEach(() => vi.unstubAllGlobals());

describe('usePanels', () => {
  // What a task page builds from the update function (its link loader) must survive every new event.
  it('returns the same update function on every render', () => {
    vi.stubGlobal('window', {
      localStorage: { getItem: () => null, setItem: () => {} },
    });
    const seen: unknown[] = [];
    function Probe() {
      const [n, setN] = useState(0);
      seen.push(usePanels('d1', 't1')[1]);
      if (n < 2) setN(n + 1);
      return null;
    }
    renderToStaticMarkup(<Probe />);
    expect(seen).toHaveLength(3);
    expect(new Set(seen).size).toBe(1);
  });
});
