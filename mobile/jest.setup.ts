import AsyncStorage from '@react-native-async-storage/async-storage';
import { Dimensions } from 'react-native';

import { forgetKept } from '@/rift/kept';
import { resetLocal } from '@/rift/local';

declare global {
  // Set by a test that wants to hear what a web view is asked.
  var pageAsked: ((js: string) => void) | undefined;
}

// The native storage module is absent under jest; this is the library's own in-memory stand-in.
jest.mock('@react-native-async-storage/async-storage', () =>
  require('@react-native-async-storage/async-storage/jest/async-storage-mock'),
);

// The native web view is absent under jest: a view that keeps its props, and what the app asks of the page in it.
jest.mock('react-native-webview', () => {
  const { createElement, useImperativeHandle } = require('react');
  const { View } = require('react-native');
  return {
    WebView: ({ ref, ...props }: { ref: unknown }) => {
      useImperativeHandle(ref, () => ({
        injectJavaScript: (js: string) => globalThis.pageAsked?.(js),
      }));
      return createElement(View, props);
    },
  };
});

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
