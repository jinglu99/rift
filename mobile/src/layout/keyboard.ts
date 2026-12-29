import { useEffect, useState } from 'react';
import { Keyboard, type KeyboardMetrics, Platform } from 'react-native';

// A keyboard of its own brings only a bar with it, which is not what takes the room away.
const BAR = 120;

const topOf = (k: KeyboardMetrics | null | undefined) =>
  k && k.height > BAR ? k.screenY : null;

// useKeyboardTop is where the keyboard on the screen begins, null while there is none. It listens to what
// KeyboardAvoidingView does, so that both change the page at once.
export function useKeyboardTop(): number | null {
  const [top, setTop] = useState(() => topOf(Keyboard.metrics()));
  useEffect(() => {
    const [show, hide] =
      Platform.OS === 'ios'
        ? (['keyboardWillShow', 'keyboardWillHide'] as const)
        : (['keyboardDidShow', 'keyboardDidHide'] as const);
    const subs = [
      Keyboard.addListener(show, (e) => setTop(topOf(e.endCoordinates))),
      Keyboard.addListener(hide, () => setTop(null)),
    ];
    return () => subs.forEach((s) => s.remove());
  }, []);
  return top;
}
