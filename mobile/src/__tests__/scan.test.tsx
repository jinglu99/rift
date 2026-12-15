import { fireEvent } from '@testing-library/react-native';
import { renderRouter, screen } from 'expo-router/testing-library';

import ScanScreen from '@/app/scan';

jest.mock('react-native-safe-area-context', () => {
  const actual = jest.requireActual('react-native-safe-area-context');
  const { View } = require('react-native');
  return { ...actual, SafeAreaView: View };
});

const mockCamera = {
  permission: null as null | { granted: boolean; canAskAgain: boolean },
  request: jest.fn(),
};

// The fake camera offers one button per QR payload so tests can "scan" it.
jest.mock('expo-camera', () => ({
  useCameraPermissions: () => [mockCamera.permission, mockCamera.request],
  CameraView: ({
    onBarcodeScanned,
  }: {
    onBarcodeScanned(r: { data: string }): void;
  }) => {
    const { Pressable, Text } = require('react-native');
    return (
      <>
        {[
          'https://example.com',
          'rift://join?code=abc&server=https%3A%2F%2Fa.b',
        ].map((data) => (
          <Pressable key={data} onPress={() => onBarcodeScanned({ data })}>
            <Text>{`scan ${data}`}</Text>
          </Pressable>
        ))}
      </>
    );
  },
}));

async function open() {
  await renderRouter(
    { index: () => null, scan: ScanScreen, join: () => null },
    {
      initialUrl: '/scan',
    },
  );
}

beforeEach(() => mockCamera.request.mockClear());

it('asks for the camera before scanning', async () => {
  mockCamera.permission = { granted: false, canAskAgain: true };
  await open();
  await fireEvent.press(screen.getByText('允许使用相机'));
  expect(mockCamera.request).toHaveBeenCalled();
});

it('points to system settings once the camera is refused for good', async () => {
  mockCamera.permission = { granted: false, canAskAgain: false };
  await open();
  expect(screen.getByText(/系统设置/)).toBeOnTheScreen();
  expect(screen.queryByText('允许使用相机')).toBeNull();
});

it('ignores other QR codes and opens the join screen for a Rift one', async () => {
  mockCamera.permission = { granted: true, canAskAgain: true };
  await open();
  await fireEvent.press(screen.getByText('scan https://example.com'));
  expect(screen.getByText(/不是 Rift 的加入二维码/)).toBeOnTheScreen();
  expect(screen).toHavePathname('/scan');
  await fireEvent.press(screen.getByText(/^scan rift:/));
  expect(screen).toHavePathname('/join');
  expect(screen).toHaveSearchParams({ code: 'abc', server: 'https://a.b' });
});
