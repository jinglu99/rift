import { Stack } from 'expo-router';

import { Toasts } from '@/components/toast';

import { useSplit } from './size';

const clear = { backgroundColor: 'transparent' };

// The pages in their columns, and what covers all of them.
export function RootStack() {
  const split = useSplit();
  return (
    <>
      <Stack screenOptions={{ headerShown: false }}>
        <Stack.Screen name="(main)" />
        <Stack.Screen
          name="new"
          options={{
            // Always one that lets the page below show, so that unfolding the device does not start it over.
            presentation: 'transparentModal',
            animation: split ? 'fade' : 'slide_from_bottom',
            contentStyle: clear,
          }}
        />
        <Stack.Screen name="login" options={{ animation: 'fade' }} />
      </Stack>
      <Toasts />
    </>
  );
}
