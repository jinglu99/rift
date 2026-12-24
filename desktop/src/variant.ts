import { variantNamed } from '../../shared/variant';

// Filled in by Vite from RIFT_APP_VARIANT; tests run without it.
declare const __RIFT_VARIANT__: string;

export const variant = variantNamed(
  typeof __RIFT_VARIANT__ === 'undefined' ? '' : __RIFT_VARIANT__,
);
