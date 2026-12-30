import {
  type AttachmentData,
  decodeAttachmentPreview,
} from '@shared/attachments';
import { sizeText } from '@shared/files';
import type { ImageSource } from 'expo-image';
import { type ReactNode, useEffect, useState } from 'react';
import {
  Modal,
  ScrollView,
  StyleSheet,
  Text,
  useWindowDimensions,
  View,
} from 'react-native';
import {
  Gesture,
  GestureDetector,
  GestureHandlerRootView,
} from 'react-native-gesture-handler';
import Animated, {
  useAnimatedStyle,
  useSharedValue,
  withTiming,
} from 'react-native-reanimated';
import { SafeAreaView } from 'react-native-safe-area-context';

import { LINE } from '@/components/dock';
import { useCovers } from '@/components/sheet';
import { IconButton } from '@/components/icon-button';
import { Spinner } from '@/components/spinner';
import { Markdown } from '@/markdown/markdown';
import { TaskImage } from '@/markdown/task-image';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

export type Viewed = {
  name: string;
  size?: number;
} & (
  | { kind: 'image'; source: ImageSource }
  | { kind: 'text'; text: string }
  | {
      kind: 'file';
      // Reads all of it.
      read(): Promise<{ mime: string; bytes: Uint8Array }>;
    }
);

// Viewer shows one file or text over everything else; children are what can be done with it.
export function Viewer({
  of,
  onClose,
  children,
}: {
  of: Viewed;
  onClose(): void;
  children?: ReactNode;
}) {
  const c = usePalette();
  useCovers();
  return (
    <Modal
      animationType="fade"
      supportedOrientations={['portrait', 'landscape']}
      onRequestClose={onClose}
    >
      <GestureHandlerRootView style={styles.root}>
        <SafeAreaView
          accessibilityLabel="附件内容"
          style={[styles.root, { backgroundColor: c.bg }]}
        >
          <View style={styles.head}>
            <IconButton icon="close" label="关闭" onPress={onClose} />
            <Text
              numberOfLines={1}
              accessibilityRole="header"
              style={[styles.title, { color: c.text }]}
            >
              {of.name}
            </Text>
            {!!of.size && (
              <Text style={[styles.note, { color: c.textTertiary }]}>
                {sizeText(of.size)}
              </Text>
            )}
            {children}
          </View>
          {of.kind === 'image' ? (
            <Zoom source={of.source} name={of.name} />
          ) : of.kind === 'text' ? (
            <Plain text={of.text} />
          ) : (
            <Read {...of} />
          )}
        </SafeAreaView>
      </GestureHandlerRootView>
    </Modal>
  );
}

const MOST = 6;

// Zoom is an image that two fingers make larger and one moves about; a double tap goes there and back.
function Zoom({ source, name }: { source: ImageSource; name: string }) {
  const c = usePalette();
  const [failed, setFailed] = useState(false);
  const { width, height } = useWindowDimensions();
  const scale = useSharedValue(1);
  const x = useSharedValue(0);
  const y = useSharedValue(0);
  const from = useSharedValue({ scale: 1, x: 0, y: 0 });
  const start = () => {
    'worklet';
    from.set({ scale: scale.get(), x: x.get(), y: y.get() });
  };
  const place = (s: number, dx: number, dy: number) => {
    'worklet';
    const mx = ((s - 1) * width) / 2;
    const my = ((s - 1) * height) / 2;
    x.set(Math.min(mx, Math.max(-mx, dx)));
    y.set(Math.min(my, Math.max(-my, dy)));
  };
  const pinch = Gesture.Pinch()
    .onStart(start)
    .onUpdate((e) => {
      const was = from.get();
      const s = Math.min(MOST, Math.max(1, was.scale * e.scale));
      scale.set(s);
      place(s, was.x, was.y);
    });
  const pan = Gesture.Pan()
    .averageTouches(true)
    .onStart(start)
    .onUpdate((e) => {
      const was = from.get();
      place(scale.get(), was.x + e.translationX, was.y + e.translationY);
    });
  const twice = Gesture.Tap()
    .numberOfTaps(2)
    .onEnd(() => {
      const to = scale.get() > 1.05 ? 1 : 2.5;
      scale.set(withTiming(to));
      if (to === 1) {
        x.set(withTiming(0));
        y.set(withTiming(0));
      }
    });
  const style = useAnimatedStyle(() => ({
    transform: [
      { translateX: x.get() },
      { translateY: y.get() },
      { scale: scale.get() },
    ],
  }));
  if (failed)
    return (
      <Text
        accessibilityRole="alert"
        style={[styles.alone, { color: c.textError }]}
      >
        读不到这张图片，它可能已经不在那台设备上。
      </Text>
    );
  return (
    <GestureDetector gesture={Gesture.Simultaneous(pinch, pan, twice)}>
      <Animated.View style={[styles.root, style]}>
        <TaskImage
          accessibilityLabel={name}
          source={source}
          contentFit="contain"
          onError={() => setFailed(true)}
          style={styles.root}
        />
      </Animated.View>
    </GestureDetector>
  );
}

function Plain({ text }: { text: string }) {
  const c = usePalette();
  return (
    <ScrollView contentContainerStyle={styles.text}>
      <Text selectable style={[styles.mono, { color: c.text }]}>
        {text}
      </Text>
    </ScrollView>
  );
}

function Read(props: Extract<Viewed, { kind: 'file' }>) {
  const c = usePalette();
  const { name, read } = props;
  const [got, setGot] = useState<AttachmentData | { error: string } | null>(
    null,
  );
  // Only ever for the file it was opened with.
  const [start] = useState(() => read);
  useEffect(() => {
    let live = true;
    start().then(
      (r) => live && setGot(decodeAttachmentPreview(name, r.mime, r.bytes)),
      (e: unknown) =>
        live && setGot({ error: e instanceof Error ? e.message : String(e) }),
    );
    return () => {
      live = false;
    };
  }, [start, name]);
  const say = (words: string) => (
    <Text style={[styles.alone, { color: c.textTertiary }]}>{words}</Text>
  );
  if (!got)
    return (
      <View accessibilityLabel="正在读取" style={styles.wait}>
        <Spinner />
      </View>
    );
  if ('error' in got)
    return (
      <Text
        accessibilityRole="alert"
        style={[styles.alone, { color: c.textError }]}
      >
        读不到附件：{got.error}
      </Text>
    );
  switch (got.kind) {
    case 'image':
      return <Zoom source={{ uri: got.src }} name={name} />;
    case 'text':
      if (!got.markdown) return <Plain text={got.text} />;
      return (
        <ScrollView contentContainerStyle={styles.text}>
          <Markdown text={got.text} />
        </ScrollView>
      );
    case 'binary':
      return say(`这是二进制文件（${sizeText(got.size)}），不能预览。`);
    case 'too_large':
      return say(`文件太大（${sizeText(got.size)}），超过 1 MB 的文本不预览。`);
  }
}

const styles = StyleSheet.create({
  root: { flex: 1 },
  head: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.xs,
    paddingRight: space.lg,
    zIndex: 1,
  },
  title: { flex: 1, fontSize: 16, lineHeight: 22, fontWeight: '600' },
  note: { fontSize: 13, lineHeight: 18 },
  alone: { fontSize: 15, lineHeight: 22, padding: 20 },
  wait: { padding: 20, alignItems: 'center' },
  text: {
    width: '100%',
    maxWidth: LINE + 40,
    alignSelf: 'center',
    padding: 20,
  },
  mono: { fontFamily: 'monospace', fontSize: 13, lineHeight: 20 },
});
