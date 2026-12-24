import { requireNativeView, requireOptionalNativeModule } from 'expo';
import type { ComponentType, ReactNode } from 'react';
import {
  Platform,
  ScrollView,
  type StyleProp,
  View,
  type ViewStyle,
} from 'react-native';

// iOS sorts out by itself which way a drag goes.
const Native: ComponentType<{ children: ReactNode }> =
  Platform.OS === 'android' && requireOptionalNativeModule('RiftNode')
    ? requireNativeView('RiftNode', 'SideScrollView')
    : View;

// SideScroll scrolls sideways what is wider than the page, also under a finger that goes a little up or down.
export function SideScroll(props: {
  contentContainerStyle?: StyleProp<ViewStyle>;
  children: ReactNode;
}) {
  return (
    <Native>
      <ScrollView horizontal {...props} />
    </Native>
  );
}
