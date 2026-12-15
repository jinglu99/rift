import { CameraView, useCameraPermissions } from 'expo-camera';
import { router } from 'expo-router';
import { useRef, useState } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { SafeAreaView } from 'react-native-safe-area-context';

import { PrimaryButton } from '@/components/primary-button';
import { parseJoinLink } from '@/rift/join-link';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

export default function ScanScreen() {
  const c = usePalette();
  const [permission, requestPermission] = useCameraPermissions();
  const [hint, setHint] = useState('对准电脑 Rift「添加手机」里的二维码');
  const done = useRef(false);

  let body;
  if (!permission) {
    body = null;
  } else if (!permission.granted) {
    body = (
      <View style={styles.body}>
        <Text style={[styles.p, { color: c.textSecondary }]}>
          {permission.canAskAgain
            ? '扫码需要使用相机，只用来读取二维码。'
            : '相机权限被关掉了，请到系统设置里允许 Rift 使用相机，或者回到上一页粘贴加入链接。'}
        </Text>
        {permission.canAskAgain && (
          <PrimaryButton label="允许使用相机" onPress={requestPermission} />
        )}
      </View>
    );
  } else {
    body = (
      <View style={styles.body}>
        <CameraView
          style={styles.camera}
          facing="back"
          barcodeScannerSettings={{ barcodeTypes: ['qr'] }}
          onBarcodeScanned={({ data }) => {
            if (done.current) return;
            const link = parseJoinLink(data);
            if (!link) {
              setHint(
                '这不是 Rift 的加入二维码，请扫电脑上「添加手机」里的二维码',
              );
              return;
            }
            done.current = true;
            router.replace({ pathname: '/join', params: link });
          }}
        />
        <Text style={[styles.p, { color: c.textSecondary }]}>{hint}</Text>
      </View>
    );
  }

  return (
    <SafeAreaView style={[styles.root, { backgroundColor: c.bg }]}>
      <Text style={[styles.title, { color: c.text }]}>扫码加入</Text>
      {body}
    </SafeAreaView>
  );
}

const styles = StyleSheet.create({
  root: { flex: 1, paddingHorizontal: space.lg },
  title: {
    fontSize: 30,
    lineHeight: 36,
    fontWeight: '700',
    marginTop: space.xxl,
  },
  body: { marginTop: space.xl, gap: space.lg },
  camera: {
    aspectRatio: 1,
    borderRadius: radius.container,
    overflow: 'hidden',
  },
  p: { fontSize: 15, lineHeight: 21 },
});
