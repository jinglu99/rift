import { routes } from '@shared/routes';
import type { FolderList } from '@shared/types';
import { useState } from 'react';
import { StyleSheet, Text, View } from 'react-native';

import { Button } from '@/components/button';
import { IconButton } from '@/components/icon-button';
import { Problem } from '@/components/setting-page';
import { Sheet, SheetItem } from '@/components/sheet';
import { useRead } from '@/rift/use-ask';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// FolderPicker walks through the folders of one of the user's devices to pick one there (decision 0105).
export function FolderPicker(props: {
  device: string;
  title: string;
  body: string;
  action: string;
  // Resolves with an error to show, or null once it is taken.
  onPick(path: string): Promise<string | null>;
  onClose(): void;
}) {
  const c = usePalette();
  const [path, setPath] = useState('');
  // Stays while the next is read, so that the sheet does not jump.
  const [shown, setShown] = useState<FolderList>();
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const list = useRead<FolderList>(routes.folders(props.device, path));
  if (list.data && list.data !== shown) setShown(list.data);
  const to = (p: string) => {
    setError('');
    setPath(p);
  };
  const pick = async () => {
    if (!shown) return;
    setBusy(true);
    setError((await props.onPick(shown.path)) ?? '');
    setBusy(false);
  };
  return (
    <Sheet label={props.title} title={props.title} onClose={props.onClose}>
      <Text style={[styles.p, { color: c.textSecondary }]}>{props.body}</Text>
      <View style={styles.where}>
        <IconButton
          icon="up"
          label="上一级"
          disabled={!shown?.parent}
          onPress={() => shown?.parent && to(shown.parent)}
        />
        <Text
          numberOfLines={2}
          accessibilityLabel={`现在的位置：${shown?.path ?? ''}`}
          style={[styles.path, { color: c.text }]}
        >
          {shown?.path ?? '正在读取…'}
        </Text>
      </View>
      {shown?.dirs.map((d) => (
        <SheetItem
          key={d.path}
          icon="folder"
          label={d.name}
          onPress={() => to(d.path)}
        />
      ))}
      {shown && !shown.dirs.length && (
        <Text style={[styles.p, { color: c.textTertiary }]}>
          这里没有子文件夹
        </Text>
      )}
      <Problem>{error || list.error}</Problem>
      <View style={styles.pair}>
        <Button label="取消" onPress={props.onClose} style={styles.half} />
        <Button
          label={props.action}
          primary
          busy={busy}
          disabled={!shown || list.loading}
          onPress={() => void pick()}
          style={styles.half}
        />
      </View>
    </Sheet>
  );
}

const styles = StyleSheet.create({
  p: { fontSize: 15, lineHeight: 22, paddingVertical: space.xs },
  where: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.xs,
    marginLeft: -space.sm,
  },
  path: { flex: 1, fontFamily: 'monospace', fontSize: 14, lineHeight: 20 },
  pair: { flexDirection: 'row', gap: space.sm, paddingTop: space.md },
  half: { flex: 1 },
});
