import { requireNativeView, requireOptionalNativeModule } from 'expo';
import type { ComponentType, ReactNode } from 'react';
import { type StyleProp, View, type ViewStyle } from 'react-native';

type Props = {
  takesEnter?: boolean;
  takesSecondary?: boolean;
  onEnter?(): void;
  onSecondary?(): void;
  testID?: string;
  style?: StyleProp<ViewStyle>;
  children: ReactNode;
};

// Where there is no phone node, as in tests, it only holds what is in it.
const Native: ComponentType<Props> = requireOptionalNativeModule('RiftNode')
  ? requireNativeView<Props>('RiftNode')
  : (View as ComponentType<Props>);

// EnterSends lets Enter on a keyboard send what is written inside it; ⇧Enter starts a new line.
export function EnterSends(props: {
  // undefined while there is nothing to send.
  onSend: (() => void) | undefined;
  style?: StyleProp<ViewStyle>;
  children: ReactNode;
}) {
  return (
    <Native
      testID="enter-sends"
      takesEnter
      onEnter={props.onSend}
      style={props.style}
    >
      {props.children}
    </Native>
  );
}

// RightClick does for the other mouse button what a long press does.
export function RightClick(props: {
  onMenu: (() => void) | undefined;
  style?: StyleProp<ViewStyle>;
  children: ReactNode;
}) {
  return (
    <Native
      testID="right-click"
      takesSecondary={!!props.onMenu}
      onSecondary={props.onMenu}
      style={props.style}
    >
      {props.children}
    </Native>
  );
}
