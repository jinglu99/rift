import AsyncStorage from '@react-native-async-storage/async-storage';
import { Dimensions } from 'react-native';

import { forgetKept } from '@/rift/kept';

// The native storage module is absent under jest; this is the library's own in-memory stand-in.
jest.mock('@react-native-async-storage/async-storage', () =>
  require('@react-native-async-storage/async-storage/jest/async-storage-mock'),
);

// A phone, unless a test says otherwise.
const phone = { width: 390, height: 844, scale: 1, fontScale: 1 };

beforeEach(() => {
  Dimensions.set({ window: phone, screen: phone });
  forgetKept();
  return AsyncStorage.clear();
});
