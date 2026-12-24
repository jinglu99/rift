import { variantNamed } from '@shared/variant';
import Constants from 'expo-constants';

// plugins/variant.js puts the edition into the app config when building.
export const variant = variantNamed(Constants.expoConfig?.extra?.variant);
