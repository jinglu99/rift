import { useWindowDimensions } from 'react-native';

// How much room the window has, whatever the device: a tablet's half of a split screen may be as narrow as a phone.
export type Size = 'narrow' | 'medium' | 'wide';

export const sizeOf = (width: number): Size =>
  width < 600 ? 'narrow' : width < 1024 ? 'medium' : 'wide';

export const useSize = (): Size => sizeOf(useWindowDimensions().width);

// Two or more columns.
export const useSplit = () => useSize() !== 'narrow';
