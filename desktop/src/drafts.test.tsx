import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it, vi } from 'vitest';
import { Drafts, DraftsHere, useDraft } from './drafts';

describe('Drafts', () => {
  it('keeps what was typed in each conversation apart', () => {
    const d = new Drafts();
    d.set('text a', '没写完的话');
    d.set('text b', '另一段');
    expect(d.get('text a')).toBe('没写完的话');
    expect(d.get('text b')).toBe('另一段');
    expect(d.get('text c')).toBeUndefined();
    d.set('text a', undefined);
    expect(d.get('text a')).toBeUndefined();
  });

  it('tells who shows it, until they no longer do', () => {
    const d = new Drafts();
    const told = vi.fn();
    const off = d.subscribe(told);
    d.set('text a', '一');
    d.set('text a', '一');
    expect(told).toHaveBeenCalledTimes(1);
    off();
    d.set('text a', '二');
    expect(told).toHaveBeenCalledTimes(1);
  });

  it('is there again when the page comes back', () => {
    const d = new Drafts();
    function Box({ on }: { on: string }) {
      return <p>{useDraft(`text ${on}`, '空的')[0]}</p>;
    }
    const show = (on: string) =>
      renderToStaticMarkup(
        <DraftsHere.Provider value={d}>
          <Box on={on} />
        </DraftsHere.Provider>,
      );
    expect(show('a')).toBe('<p>空的</p>');
    d.set('text a', '没写完的话');
    expect(show('a')).toBe('<p>没写完的话</p>');
    expect(show('b')).toBe('<p>空的</p>');
  });
});
