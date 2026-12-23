import AsyncStorage from '@react-native-async-storage/async-storage';

import { forgetLocal, loadLocal, local, resetLocal } from './local';

it('is there again after a restart', async () => {
  local.setItem('a', '1');
  local.setItem('b', '2');
  local.removeItem('b');
  resetLocal();
  expect(local.getItem('a')).toBeNull();
  await loadLocal();
  expect([local.getItem('a'), local.getItem('b')]).toEqual(['1', null]);
});

it('does not put back what was changed before it was read', async () => {
  jest
    .spyOn(AsyncStorage, 'getAllKeys')
    .mockResolvedValueOnce(['rift.local:a']);
  jest
    .spyOn(AsyncStorage, 'multiGet')
    .mockResolvedValueOnce([['rift.local:a', 'old']]);
  const loaded = loadLocal();
  local.setItem('a', 'new');
  await loaded;
  expect(local.getItem('a')).toBe('new');
});

it('forgets on logging out what names the devices and folders of that account', async () => {
  local.setItem('rift.newTask.pick', '{}');
  local.setItem('rift.permission_mode', 'ask');
  forgetLocal();
  resetLocal();
  await loadLocal();
  expect(local.getItem('rift.newTask.pick')).toBeNull();
  expect(local.getItem('rift.permission_mode')).toBe('ask');
});

it('starts over when nothing can be read', async () => {
  jest.spyOn(AsyncStorage, 'getAllKeys').mockRejectedValueOnce(new Error('x'));
  await expect(loadLocal()).resolves.toBeUndefined();
});
