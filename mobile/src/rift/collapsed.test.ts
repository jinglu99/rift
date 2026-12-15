import { act, renderHook, waitFor } from '@testing-library/react-native';

import { COLLAPSED_KEY, type KeyStore, useCollapsed } from './collapsed';

function store(initial: string | null): KeyStore & { saved: string[] } {
  const saved: string[] = [];
  return {
    saved,
    getItem: jest.fn(async () => initial),
    setItem: jest.fn(async (_k: string, v: string) => {
      saved.push(v);
    }),
  };
}

it('reads back folded groups and saves each change', async () => {
  const s = store('["dev:nA","dir:nA:/w"]');
  const { result } = await renderHook(() => useCollapsed(s));
  await waitFor(() => expect(result.current.folded.has('dev:nA')).toBe(true));
  expect(s.getItem).toHaveBeenCalledWith(COLLAPSED_KEY);
  await act(async () => result.current.toggle('dev:nA'));
  expect(result.current.folded.has('dev:nA')).toBe(false);
  await act(async () => result.current.toggle('dir:nB:/x'));
  expect(s.saved.map((v) => JSON.parse(v))).toEqual([
    ['dir:nA:/w'],
    ['dir:nA:/w', 'dir:nB:/x'],
  ]);
});

it.each([
  ['broken JSON', '[oops'],
  ['not a list', '{"a":1}'],
  ['nothing saved', null],
])('starts unfolded when storage holds %s', async (_name, raw) => {
  const s = store(raw);
  const { result } = await renderHook(() => useCollapsed(s));
  await waitFor(() => expect(s.getItem).toHaveBeenCalled());
  expect(result.current.folded.size).toBe(0);
});

it('keeps only string keys from a mixed list', async () => {
  const s = store('["dev:nA",3,null]');
  const { result } = await renderHook(() => useCollapsed(s));
  await waitFor(() => expect(result.current.folded.size).toBe(1));
});

it('still folds when storage cannot be read or written', async () => {
  const s: KeyStore = {
    getItem: jest.fn(async () => {
      throw new Error('disk');
    }),
    setItem: jest.fn(async () => {
      throw new Error('full');
    }),
  };
  const { result } = await renderHook(() => useCollapsed(s));
  await waitFor(() => expect(s.getItem).toHaveBeenCalled());
  await act(async () => result.current.toggle('dev:nA'));
  expect(result.current.folded.has('dev:nA')).toBe(true);
});

it('does not let a late read undo what the user just folded', async () => {
  let finish: (v: string) => void = () => {};
  const s: KeyStore = {
    getItem: jest.fn(() => new Promise<string>((r) => (finish = r))),
    setItem: jest.fn(async () => {}),
  };
  const { result } = await renderHook(() => useCollapsed(s));
  await act(async () => result.current.toggle('dev:nB'));
  await act(async () => finish('["dev:nA"]'));
  expect([...result.current.folded]).toEqual(['dev:nB']);
});
