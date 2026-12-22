import { renderHook } from '@testing-library/react-native';
import * as ReactNative from 'react-native';
import { colors } from './tokens';
import { usePalette } from './use-palette';

describe('usePalette', () => {
  afterEach(() => jest.restoreAllMocks());

  it.each([
    ['dark', colors.dark],
    ['light', colors.light],
    [null, colors.light],
  ] as const)('scheme %s', async (scheme, expected) => {
    jest.spyOn(ReactNative, 'useColorScheme').mockReturnValue(scheme);
    const { result } = await renderHook(usePalette);
    expect(result.current).toBe(expected);
  });
});
