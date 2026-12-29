import { act } from 'expo-router/testing-library';
import { DeviceEventEmitter, Dimensions, Platform } from 'react-native';

const frame = (height: number) => {
  const window = Dimensions.get('window');
  return {
    duration: 0,
    easing: 'keyboard',
    endCoordinates: {
      screenX: 0,
      screenY: window.height - height,
      width: window.width,
      height,
    },
  };
};

const tell = (what: 'Show' | 'Hide', height: number) => {
  // Android only tells once it is done.
  if (Platform.OS === 'ios')
    DeviceEventEmitter.emit(`keyboardWill${what}`, frame(height));
  DeviceEventEmitter.emit(`keyboardDid${what}`, frame(height));
};

// showKeyboard is the keyboard of the system coming up over so much of the screen.
export const showKeyboard = (height = 309) =>
  act(async () => tell('Show', height));
export const hideKeyboard = () => act(async () => tell('Hide', 0));
