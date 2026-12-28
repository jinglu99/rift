import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import { hunkSide, lineDiff } from '../../../shared/review';
import type { DiffView } from '../../../shared/diffblock';
import { DiffViews } from '../diffview';
import { ReviewPanel } from './ReviewPanel';

const file = {
  path: 'a.ts',
  added: 1,
  removed: 1,
  hunks: [{ key: '1', tool: 'Edit', lines: lineDiff('x\nold', 'x\nnew') }],
};

const html = (view: DiffView, open = ['a.ts']) =>
  renderToStaticMarkup(
    <DiffViews.Provider value={{ view, setView: () => {} }}>
      <ReviewPanel files={[file]} open={new Set(open)} onToggle={() => {}} />
    </DiffViews.Provider>,
  );

describe('the files a task changed', () => {
  it('are shown in one column or side by side, as chosen', () => {
    expect(html('one')).toContain('左右分开');
    expect(html('one')).toContain('<span>old</span></div>');
    expect(html('two')).toContain('合在一起');
    expect(html('two')).toContain(
      '<span>old</span></span><span class="half d-add"><i>+</i><span>new</span>',
    );
  });

  it('have what each edit found and what it left to copy', () => {
    expect(hunkSide(file.hunks[0], 'before')).toBe('x\nold');
    expect(hunkSide(file.hunks[0], 'after')).toBe('x\nnew');
    expect(html('one')).toContain('复制改前的');
    expect(html('one')).toContain('复制改后的');
  });

  it('offer no choice while none is open', () => {
    expect(html('one', [])).not.toContain('左右分开');
  });
});
