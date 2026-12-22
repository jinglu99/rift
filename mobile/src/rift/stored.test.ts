import { act, renderHook, waitFor } from '@testing-library/react-native';

import { asKeys, type KeyStore, useStored } from './stored';

const KEY = 'rift.test';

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

const show = (s: KeyStore) => renderHook(() => useStored(KEY, asKeys, s));

it('reads back what was stored and stores each change', async () => {
  const s = store('["dev:nA","dir:nA:/w"]');
  const { result } = await show(s);
  await waitFor(() => expect(result.current[0]).toContain('dev:nA'));
  expect(s.getItem).toHaveBeenCalledWith(KEY);
  await act(async () => {
    result.current[1]((keys) => keys.filter((k) => k !== 'dev:nA'));
    result.current[1]((keys) => [...keys, 'dir:nB:/x']);
  });
  expect(result.current[0]).toEqual(['dir:nA:/w', 'dir:nB:/x']);
  expect(s.saved.map((v) => JSON.parse(v))).toEqual([
    ['dir:nA:/w'],
    ['dir:nA:/w', 'dir:nB:/x'],
  ]);
});

it.each([
  ['broken JSON', '[oops'],
  ['not a list', '{"a":1}'],
  ['nothing stored', null],
])('starts empty when storage holds %s', async (_name, raw) => {
  const s = store(raw);
  const { result } = await show(s);
  await waitFor(() => expect(s.getItem).toHaveBeenCalled());
  expect(result.current[0]).toEqual([]);
});

it('keeps only the text of a mixed list', async () => {
  const { result } = await show(store('["dev:nA",3,null]'));
  await waitFor(() => expect(result.current[0]).toEqual(['dev:nA']));
});

it('still changes when storage cannot be read or written', async () => {
  const s: KeyStore = {
    getItem: jest.fn(async () => {
      throw new Error('disk');
    }),
    setItem: jest.fn(async () => {
      throw new Error('full');
    }),
  };
  const { result } = await show(s);
  await waitFor(() => expect(s.getItem).toHaveBeenCalled());
  await act(async () => result.current[1](() => ['dev:nA']));
  expect(result.current[0]).toEqual(['dev:nA']);
});

it('does not let a late read undo what the user just changed', async () => {
  let finish: (v: string) => void = () => {};
  const s: KeyStore = {
    getItem: jest.fn(() => new Promise<string>((r) => (finish = r))),
    setItem: jest.fn(async () => {}),
  };
  const { result } = await show(s);
  await act(async () => result.current[1](() => ['dev:nB']));
  await act(async () => finish('["dev:nA"]'));
  expect(result.current[0]).toEqual(['dev:nB']);
});
