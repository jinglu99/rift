import { decodeAttachmentPreview } from '@shared/attachments';
import { sizeText } from '@shared/files';
import { cachedLoader, fileGeneration } from '@shared/mdimage';
import { existsLoader, type Kind, type PathRef } from '@shared/pathlinks';
import { routes } from '@shared/routes';
import { taskKey } from '@shared/state';
import type { AttachmentRef, DirListing } from '@shared/types';
import {
  createContext,
  type ReactNode,
  useContext,
  useMemo,
  useState,
} from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';

import { Icon } from '@/components/icon';
import { type Viewed, Viewer } from '@/components/viewer';
import {
  type Media,
  MediaContext,
  useFound,
  useMedia,
} from '@/markdown/context';
import { TaskImage } from '@/markdown/task-image';
import { useRiftClient } from '@/rift/context';
import { openPage } from '@/rift/pages';
import { useTaskStore } from '@/rift/tasks';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

const nobody = () => {};
const OpenAttachment = createContext<(a: AttachmentRef) => void>(nobody);

export const useOpenAttachment = () => useContext(OpenAttachment);

// TaskMedia lets what is inside it show and open the attachments, images and paths of a task.
export function TaskMedia(props: {
  device: string;
  id: string;
  onOpenPath?(ref: PathRef & { kind: Kind }): void;
  children: ReactNode;
}) {
  const { device, id, onOpenPath } = props;
  const client = useRiftClient();
  const { state, deviceOnline } = useTaskStore();
  const online = deviceOnline(device);
  const key = taskKey(device, id);
  const workdir = state.tasks[key]?.workdir ?? '';
  const events = state.events[key];
  const [viewed, setViewed] = useState<Viewed | null>(null);
  const gen = useMemo(() => fileGeneration(events ?? []), [events]);
  // What a device that was away did not answer is asked for again once it is back.
  const loaders = useMemo(() => {
    const ask = online ? client : null;
    return {
      images: cachedLoader(async (rel) => {
        const f = await ask?.readFile(device, id, rel);
        return f?.kind === 'image' && f.mime && f.data
          ? `data:${f.mime};base64,${f.data}`
          : null;
      }),
      attached: cachedLoader(async (aid) => {
        if (!ask) throw new Error('设备不在线');
        const f = await ask.readAttachment(device, id, aid);
        const got = decodeAttachmentPreview('', f.mime, f.bytes);
        return got.kind === 'image' ? got.src : null;
      }),
      exists: existsLoader(
        async (rel) =>
          (await ask?.run<DirListing>(routes.listFiles(device, id, rel))) ??
          null,
      ),
    };
  }, [client, online, device, id]);
  const media = useMemo(
    (): Media => ({
      workdir,
      ...loaders,
      gen,
      attachment: (aid) => client?.attachment(device, id, aid),
      openImage: (name, source) => setViewed({ kind: 'image', name, source }),
      openPath: onOpenPath,
      openUrl: (url) => void openPage(client, device, url, id),
    }),
    [workdir, loaders, gen, client, device, id, onOpenPath],
  );
  const open = useMemo(
    () => (a: AttachmentRef) => {
      if (!client) return;
      const { name, size } = a;
      setViewed(
        a.kind === 'image' && !isSvg(a)
          ? {
              kind: 'image',
              name,
              size,
              source: client.attachment(device, id, a.id),
            }
          : {
              kind: 'file',
              name,
              size,
              read: () => client.readAttachment(device, id, a.id),
            },
      );
    },
    [client, device, id],
  );
  return (
    <MediaContext.Provider value={media}>
      <OpenAttachment.Provider value={open}>
        {props.children}
        {viewed && <Viewer of={viewed} onClose={() => setViewed(null)} />}
      </OpenAttachment.Provider>
    </MediaContext.Provider>
  );
}

const isSvg = (a: AttachmentRef) => a.mime.startsWith('image/svg+xml');

function Thumb(props: { of: AttachmentRef; alone: boolean }) {
  const c = usePalette();
  const media = useMedia();
  const { of: a, alone } = props;
  const svg = useFound<string | null>(
    isSvg(a) ? a.id : '',
    0,
    media?.attached.peek,
    media?.attached.load,
  );
  return (
    <TaskImage
      source={svg ? { uri: svg } : media?.attachment(a.id)}
      contentFit="cover"
      style={[alone ? styles.only : styles.image, { backgroundColor: c.fill }]}
    />
  );
}

// Attached is what came with a message, or what a tool gave back; own is for what the user sent.
export function Attached(props: { list: AttachmentRef[]; own?: boolean }) {
  const c = usePalette();
  const open = useContext(OpenAttachment);
  const images = props.list.filter((a) => a.kind === 'image');
  const files = props.list.filter((a) => a.kind !== 'image');
  const side = props.own && styles.own;
  return (
    <View accessibilityLabel="附件" style={styles.all}>
      {images.length > 0 && (
        <View style={[styles.images, side]}>
          {images.map((a) => (
            <Pressable
              key={a.id}
              accessibilityRole="imagebutton"
              accessibilityLabel={`查看 ${a.name}`}
              onPress={() => open(a)}
              style={({ pressed }) => [{ opacity: pressed ? 0.7 : 1 }]}
            >
              <Thumb of={a} alone={images.length === 1} />
            </Pressable>
          ))}
        </View>
      )}
      {files.map((a) => (
        <Pressable
          key={a.id}
          accessibilityRole="button"
          accessibilityLabel={`查看 ${a.name}`}
          onPress={() => open(a)}
          style={({ pressed }) => [
            styles.file,
            side,
            { backgroundColor: c.fill, opacity: pressed ? 0.7 : 1 },
          ]}
        >
          <Icon name="file" size={18} color={c.textSecondary} />
          <Text numberOfLines={1} style={[styles.name, { color: c.text }]}>
            {a.name}
          </Text>
          <Text style={[styles.size, { color: c.textTertiary }]}>
            {sizeText(a.size)}
          </Text>
        </Pressable>
      ))}
    </View>
  );
}

const styles = StyleSheet.create({
  all: { gap: space.sm },
  images: { flexDirection: 'row', flexWrap: 'wrap', gap: space.sm },
  own: { alignSelf: 'flex-end', justifyContent: 'flex-end' },
  image: { width: 104, height: 104, borderRadius: radius.control },
  only: { width: 200, height: 200, borderRadius: radius.container },
  file: {
    flexDirection: 'row',
    alignItems: 'center',
    alignSelf: 'flex-start',
    gap: 10,
    maxWidth: '84%',
    minHeight: 44,
    paddingHorizontal: 14,
    borderRadius: radius.control,
  },
  name: { flexShrink: 1, fontSize: 15, lineHeight: 21 },
  size: { fontSize: 13, lineHeight: 18 },
});
