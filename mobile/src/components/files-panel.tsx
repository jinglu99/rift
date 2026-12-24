import { childPath, preview, sizeText } from '@shared/files';
import { routes } from '@shared/routes';
import { dirName, taskKey } from '@shared/state';
import type { DirListing } from '@shared/types';
import { useCallback, useEffect, useRef, useState } from 'react';
import {
  FlatList,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  View,
} from 'react-native';

import { LINE } from '@/components/dock';
import { Icon } from '@/components/icon';
import { IconButton } from '@/components/icon-button';
import { PanelPage } from '@/components/panel-page';
import { useOpenPanel } from '@/components/panels';
import { TextButton } from '@/components/text-button';
import { copy } from '@/components/toast';
import { useMedia } from '@/markdown/context';
import { Markdown } from '@/markdown/markdown';
import { TaskImage } from '@/markdown/task-image';
import { useRiftClient } from '@/rift/context';
import { useTaskStore } from '@/rift/tasks';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

type Where = {
  device: string;
  id: string;
  onBack?(): void;
  onClose(): void;
};

// useRead reads something once, and again when the user asks.
function useRead<T>(read: () => Promise<T>) {
  const [got, setGot] = useState<{
    of: typeof read;
    data?: T;
    error?: string;
  }>();
  const load = useCallback(() => {
    let live = true;
    setGot(undefined);
    read().then(
      (data) => live && setGot({ of: read, data }),
      (e: unknown) =>
        live &&
        setGot({ of: read, error: e instanceof Error ? e.message : String(e) }),
    );
    return () => {
      live = false;
    };
  }, [read]);
  useEffect(load, [load]);
  return {
    data: got?.of === read ? got.data : undefined,
    error: got?.of === read ? got.error : undefined,
    again: () => void load(),
  };
}

// FilesPanel looks through the project of a task, a folder at a time; nothing can be changed.
export function FilesPanel(
  props: Where & {
    // The folder that is open, '' for the project itself, and the file over it.
    dir: string;
    file?: string;
    line?: number;
  },
) {
  const { file, ...rest } = props;
  if (file)
    return <FilePage key={file} {...rest} path={file} line={props.line} />;
  return <FolderPage {...rest} />;
}

function FolderPage(props: Where & { dir: string }) {
  const c = usePalette();
  const { device, id, dir } = props;
  const client = useRiftClient();
  const { state } = useTaskStore();
  const open = useOpenPanel();
  const workdir = state.tasks[taskKey(device, id)]?.workdir ?? '';
  const { data, error, again } = useRead(
    useCallback(
      () =>
        client
          ? client.run<DirListing>(routes.listFiles(device, id, dir))
          : Promise.reject(new Error('还没有连上 Rift')),
      [client, device, id, dir],
    ),
  );
  return (
    <PanelPage
      title={dir ? dirName(dir) : dirName(workdir)}
      sub={dir || '项目文件，只能看不能改'}
      onBack={props.onBack}
      onClose={props.onClose}
    >
      <FlatList
        data={data?.entries ?? []}
        keyExtractor={(e) => e.name}
        contentContainerStyle={styles.list}
        ListEmptyComponent={
          error ? (
            <View>
              <Text
                accessibilityRole="alert"
                style={[styles.p, { color: c.textError }]}
              >
                读不到这个文件夹：{error}
              </Text>
              <TextButton label="重试" onPress={again} />
            </View>
          ) : (
            <Text style={[styles.p, { color: c.textTertiary }]}>
              {data ? '空文件夹。' : '正在读取…'}
            </Text>
          )
        }
        ListFooterComponent={
          data?.truncated ? (
            <Text style={[styles.p, { color: c.textTertiary }]}>
              文件太多，只显示前 {data.entries.length} 项。
            </Text>
          ) : undefined
        }
        renderItem={({ item: e }) => {
          const path = childPath(dir, e.name);
          const folder = e.kind === 'dir';
          const other = e.kind === 'other';
          return (
            <Pressable
              accessibilityRole="button"
              accessibilityLabel={`${folder ? '文件夹' : '文件'} ${e.name}`}
              accessibilityHint={
                other ? '不能打开：链接指向项目外或已失效' : undefined
              }
              accessibilityState={{ disabled: other }}
              disabled={other}
              onPress={() =>
                open(folder ? { dir: path } : { file: path }, true)
              }
              style={({ pressed }) => [
                styles.row,
                { opacity: other ? 0.45 : pressed ? 0.5 : 1 },
              ]}
            >
              <Icon
                name={folder ? 'folder' : 'file'}
                size={20}
                color={c.textTertiary}
              />
              <Text numberOfLines={1} style={[styles.name, { color: c.text }]}>
                {e.name}
              </Text>
              {folder ? (
                <Icon name="chevron" size={16} color={c.textTertiary} />
              ) : (
                !other && (
                  <Text style={[styles.size, { color: c.textTertiary }]}>
                    {sizeText(e.size)}
                  </Text>
                )
              )}
            </Pressable>
          );
        }}
      />
    </PanelPage>
  );
}

const ROW = 20;
const CHAR = 7.9;

// FilePage shows one file: code by lines, which a long one needs to be quick, Markdown and images as they look.
function FilePage(props: Where & { path: string; line?: number }) {
  const c = usePalette();
  const { device, id, path, line } = props;
  const client = useRiftClient();
  const media = useMedia();
  const [source, setSource] = useState(!!line);
  const { data, error, again } = useRead(
    useCallback(
      () =>
        client
          ? client.readFile(device, id, path)
          : Promise.reject(new Error('还没有连上 Rift')),
      [client, device, id, path],
    ),
  );
  const seen = data && preview(data);
  const image = seen?.as === 'image' ? seen.src : undefined;
  const text =
    seen?.as === 'code' || seen?.as === 'markdown' ? seen.text : undefined;
  const say = (words: string) => (
    <Text style={[styles.p, styles.pad, { color: c.textTertiary }]}>
      {words}
    </Text>
  );
  return (
    <PanelPage
      title={path.slice(path.lastIndexOf('/') + 1)}
      sub={path}
      onBack={props.onBack}
      onClose={props.onClose}
      right={
        <>
          {seen?.as === 'markdown' && (
            <TextButton
              label={source ? '看排版' : '看原文'}
              quiet
              onPress={() => setSource(!source)}
            />
          )}
          {text !== undefined && (
            <IconButton
              icon="copy"
              label="复制全部"
              onPress={() => void copy(text)}
            />
          )}
        </>
      }
    >
      {error !== undefined ? (
        <View style={styles.pad}>
          <Text
            accessibilityRole="alert"
            style={[styles.p, { color: c.textError }]}
          >
            读不到文件：{error}
          </Text>
          <TextButton label="重试" onPress={again} />
        </View>
      ) : !data || !seen ? (
        say('正在读取…')
      ) : image ? (
        <Pressable
          accessibilityRole="imagebutton"
          accessibilityLabel={`查看 ${path}`}
          onPress={() => media?.openImage(path, { uri: image })}
          style={styles.fill}
        >
          <Picture uri={image} />
        </Pressable>
      ) : seen.as === 'binary' ? (
        say(`这是二进制文件（${sizeText(data.size)}），不能预览。`)
      ) : seen.as === 'too_large' ? (
        say(
          `文件太大（${sizeText(data.size)}），不预览：文本超过 1 MB、图片超过 5 MB 不显示。`,
        )
      ) : seen.as === 'markdown' && !source ? (
        <ScrollView contentContainerStyle={styles.md}>
          <Markdown text={text ?? ''} />
        </ScrollView>
      ) : (
        <Code text={text ?? ''} line={line} />
      )}
    </PanelPage>
  );
}

function Picture({ uri }: { uri: string }) {
  return (
    <TaskImage source={{ uri }} contentFit="contain" style={styles.fill} />
  );
}

// Code is a text with its lines numbered, wider than the page where it has to be, with line in sight and marked.
export function Code({ text, line }: { text: string; line?: number }) {
  const c = usePalette();
  const [room, setRoom] = useState({ width: 0, height: 0 });
  const list = useRef<FlatList<string>>(null);
  const lines = text.replace(/\n$/, '').split('\n');
  const longest = lines.reduce((n, l) => Math.max(n, l.length), 0);
  const gutter = String(lines.length).length * CHAR + 24;
  const target = line && line <= lines.length ? line - 1 : undefined;
  const { height } = room;
  useEffect(() => {
    if (target === undefined || !height) return;
    list.current?.scrollToOffset({
      offset: Math.max(0, target * ROW - height / 3),
      animated: false,
    });
  }, [target, height]);
  return (
    <ScrollView
      horizontal
      onLayout={(e) => setRoom(e.nativeEvent.layout)}
      style={[styles.fill, { backgroundColor: c.code }]}
    >
      <FlatList
        ref={list}
        accessibilityLabel="代码"
        data={lines}
        keyExtractor={(_, i) => String(i)}
        getItemLayout={(_, index) => ({
          length: ROW,
          offset: ROW * index,
          index,
        })}
        initialNumToRender={60}
        style={{ width: Math.max(room.width, gutter + longest * CHAR + 24) }}
        renderItem={({ item, index }) => (
          <View
            accessibilityLabel={
              index === target ? `第 ${index + 1} 行` : undefined
            }
            style={[
              styles.line,
              index === target && { backgroundColor: c.ring },
            ]}
          >
            <Text style={[styles.no, { width: gutter, color: c.textTertiary }]}>
              {index + 1}
            </Text>
            <Text numberOfLines={1} style={[styles.code, { color: c.text }]}>
              {item}
            </Text>
          </View>
        )}
      />
    </ScrollView>
  );
}

const styles = StyleSheet.create({
  fill: { flex: 1 },
  list: { paddingHorizontal: 20, paddingBottom: space.xl },
  pad: { paddingHorizontal: 20 },
  p: { fontSize: 15, lineHeight: 22, paddingVertical: space.sm },
  row: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.md,
    minHeight: 48,
  },
  name: { flex: 1, fontSize: 16, lineHeight: 22 },
  size: { fontSize: 13, lineHeight: 18 },
  md: {
    width: '100%',
    maxWidth: LINE + 40,
    alignSelf: 'center',
    paddingHorizontal: 20,
    paddingBottom: space.xl,
  },
  line: { flexDirection: 'row', height: ROW },
  no: {
    fontFamily: 'monospace',
    fontSize: 13,
    lineHeight: ROW,
    textAlign: 'right',
    paddingRight: space.md,
  },
  code: { fontFamily: 'monospace', fontSize: 13, lineHeight: ROW },
});
