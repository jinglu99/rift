import AsyncStorage from '@react-native-async-storage/async-storage';
import { Dimensions } from 'react-native';

import { forgetKept } from '@/rift/kept';
import { resetLocal } from '@/rift/local';

// The native storage module is absent under jest; this is the library's own in-memory stand-in.
jest.mock('@react-native-async-storage/async-storage', () =>
  require('@react-native-async-storage/async-storage/jest/async-storage-mock'),
);

// Reanimated's own mock starts the real module, which reports CSS events through a call its Jest version lacks.
jest.mock('react-native-reanimated/src/initializers', () => ({
  initializeReanimatedModule: () => {},
}));

// A phone, unless a test says otherwise.
const phone = { width: 390, height: 844, scale: 1, fontScale: 1 };

beforeEach(() => {
  Dimensions.set({ window: phone, screen: phone });
  forgetKept();
  resetLocal();
  return AsyncStorage.clear();
});
