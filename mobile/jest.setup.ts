import AsyncStorage from '@react-native-async-storage/async-storage';

// The native storage module is absent under jest; this is the library's own in-memory stand-in.
jest.mock('@react-native-async-storage/async-storage', () =>
  require('@react-native-async-storage/async-storage/jest/async-storage-mock'),
);

beforeEach(() => AsyncStorage.clear());
