import { describe, expect, it } from 'vitest';
import { type Asking, line } from './taskactions';
import { aTask } from './testtask';

const about = (id: string, what: Asking['about']): Asking =>
  ({ about: what, task: { ...aTask({ id }), key: id }, opt: {} }) as Asking;

describe('the line of questions', () => {
  it('shows one at a time, and never swaps the one on screen for another', () => {
    const a = about('a', 'delete');
    const b = about('b', 'delete');
    const running = about('a', 'running');
    let q = line([], a);
    q = line(q, 'answered');
    // While a is being deleted the user asks to delete b, and then it turns out something of a still runs.
    q = line(q, b);
    q = line(q, running);
    expect(q[0]).toBe(b);
    q = line(q, 'answered');
    expect(q).toEqual([running]);
    expect(line(q, 'answered')).toEqual([]);
  });
});
