import { act } from '@testing-library/react-native';
import { AppState, type AppStateStatus } from 'react-native';

// Lets a test move the app between background and foreground. The React Native preset already
// mocks addEventListener, so restore() puts its implementation back instead of mockRestore().
export function fakeAppState() {
  const mock = AppState.addEventListener as unknown as jest.Mock;
  const before = mock.getMockImplementation();
  const listeners = new Set<(s: AppStateStatus) => void>();
  mock.mockImplementation((_type: string, l: (s: AppStateStatus) => void) => {
    listeners.add(l);
    return { remove: () => listeners.delete(l) };
  });
  return {
    set: (s: AppStateStatus) =>
      act(async () => [...listeners].forEach((l) => l(s))),
    restore: () => mock.mockImplementation(before),
  };
}
