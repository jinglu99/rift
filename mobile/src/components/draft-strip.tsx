import { sizeText } from '@shared/files';
import { Image } from 'expo-image';
import { useState } from 'react';
import {
  Platform,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  View,
} from 'react-native';

import { Icon } from '@/components/icon';
import { Sheet, SheetItem } from '@/components/sheet';
import { Spinner } from '@/components/spinner';
import { useRiftClient } from '@/rift/context';
import { pickFiles, pickImages, takePhoto } from '@/rift/files';
import type { Attachments, Draft } from '@/rift/use-attachments';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

const state = (d: Draft) =>
  d.status === 'uploading'
    ? `正在上传 ${Math.round(d.progress * 100)}%`
    : d.status === 'error'
      ? `${d.error || '上传失败'}，点一下重试`
      : sizeText(d.size);

// DraftStrip is the files that go with the message being written.
export function DraftStrip(props: {
  files: Attachments;
  // The task they are for, whose own attachments may be among them.
  device: string;
  taskId: string;
}) {
  const c = usePalette();
  const client = useRiftClient();
  const { files } = props;
  if (!files.drafts.length) return null;
  return (
    <ScrollView
      horizontal
      accessibilityLabel="要发送的附件"
      showsHorizontalScrollIndicator={false}
      keyboardShouldPersistTaps="handled"
      style={styles.strip}
      contentContainerStyle={styles.in}
    >
      {files.drafts.map((d) => {
        const src = d.uri
          ? { uri: d.uri }
          : d.ref && client?.attachment(props.device, props.taskId, d.ref.id);
        const failed = d.status === 'error';
        return (
          <View key={d.localId} style={styles.one}>
            <Pressable
              accessibilityRole={failed ? 'button' : undefined}
              accessibilityLabel={`${d.name}，${state(d)}`}
              disabled={!failed}
              onPress={() => files.retry(d.localId)}
              style={[styles.chip, { backgroundColor: c.fill }]}
            >
              {d.kind === 'image' && src ? (
                <Image source={src} contentFit="cover" style={styles.thumb} />
              ) : (
                <View style={[styles.thumb, styles.center]}>
                  <Icon name="file" size={20} color={c.textSecondary} />
                </View>
              )}
              <View style={styles.words}>
                <Text
                  numberOfLines={1}
                  style={[styles.name, { color: c.text }]}
                >
                  {d.name}
                </Text>
                <Text
                  numberOfLines={failed ? 2 : 1}
                  style={[
                    styles.sub,
                    { color: failed ? c.textError : c.textTertiary },
                  ]}
                >
                  {state(d)}
                </Text>
              </View>
              {d.status === 'uploading' && <Spinner size={16} />}
            </Pressable>
            <Pressable
              accessibilityRole="button"
              accessibilityLabel={`移除 ${d.name}`}
              hitSlop={8}
              onPress={() => files.remove(d.localId)}
              style={styles.remove}
            >
              <Icon name="close" size={16} color={c.textSecondary} />
            </Pressable>
          </View>
        );
      })}
    </ScrollView>
  );
}

// A sheet has to be gone before iOS shows a picker over it.
export const after = (fn: () => void) =>
  Platform.OS === 'ios' ? void setTimeout(fn, 400) : fn();

// AttachItems are the ways to add a file.
export function AttachItems(props: { files: Attachments; onClose(): void }) {
  const { files } = props;
  const full = files.room === 0;
  const item = (
    label: string,
    icon: 'camera' | 'image' | 'file',
    from: Parameters<Attachments['pick']>[0],
  ) => (
    <SheetItem
      label={label}
      icon={icon}
      disabled={full}
      why={full ? '一条消息最多带 5 个附件' : undefined}
      onPress={() => {
        props.onClose();
        after(() => void files.pick(from));
      }}
    />
  );
  return (
    <>
      {item('拍照', 'camera', takePhoto)}
      {item('从相册选图片', 'image', () => pickImages(files.room))}
      {item('选文件', 'file', pickFiles)}
    </>
  );
}

// AttachButton opens them.
export function AttachButton(props: {
  files: Attachments;
  disabled?: boolean;
}) {
  const c = usePalette();
  const [open, setOpen] = useState(false);
  return (
    <>
      <Pressable
        accessibilityRole="button"
        accessibilityLabel="添加附件"
        disabled={props.disabled}
        onPress={() => setOpen(true)}
        style={({ pressed }) => [
          styles.add,
          { opacity: pressed || props.disabled ? 0.5 : 1 },
        ]}
      >
        <Icon name="plus" color={c.textSecondary} />
      </Pressable>
      {open && (
        <Sheet label="添加附件" onClose={() => setOpen(false)}>
          <AttachItems files={props.files} onClose={() => setOpen(false)} />
        </Sheet>
      )}
    </>
  );
}

const styles = StyleSheet.create({
  strip: { flexGrow: 0 },
  in: { gap: space.sm },
  one: { flexDirection: 'row' },
  chip: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: 10,
    width: 228,
    padding: 6,
    paddingRight: 38,
    borderRadius: radius.control,
  },
  thumb: { width: 44, height: 44, borderRadius: radius.small },
  center: { alignItems: 'center', justifyContent: 'center' },
  words: { flex: 1, minWidth: 0 },
  name: { fontSize: 14, lineHeight: 20, fontWeight: '500' },
  sub: { fontSize: 12, lineHeight: 16 },
  remove: {
    position: 'absolute',
    right: 0,
    top: 0,
    bottom: 0,
    width: 38,
    alignItems: 'center',
    justifyContent: 'center',
  },
  add: {
    width: 44,
    height: 44,
    alignItems: 'center',
    justifyContent: 'center',
  },
});
