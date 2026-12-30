import type { ReactElement, ReactNode } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { type Edge, SafeAreaView } from 'react-native-safe-area-context';

import { IconButton } from '@/components/icon-button';
import { goBack, openNew } from '@/layout/go';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

import { usePanes } from './panes';

// Page is one column; it keeps clear of the edges of the screen it touches.
export function Page(props: {
  // Which column it is: the list, the page, or a panel to the right of the page.
  as?: 'list' | 'page' | 'panel';
  // The page has a panel to its right.
  beside?: boolean;
  children: ReactNode;
}) {
  const c = usePalette();
  const { split, list } = usePanes();
  const as = props.as ?? 'page';
  const edges: Edge[] = ['top', 'bottom'];
  if (!split || as === 'list' || (as === 'page' && !list)) edges.push('left');
  if (!split || as === 'panel' || (as === 'page' && !props.beside))
    edges.push('right');
  return (
    <SafeAreaView
      edges={edges}
      style={[
        styles.page,
        { backgroundColor: split && as !== 'page' ? c.side : c.bg },
      ]}
    >
      {props.children}
    </SafeAreaView>
  );
}

// PageHead names a page, with the way out of it on the left.
export function PageHead(props: {
  title: string;
  // A line below the title, or what is drawn there.
  sub?: string | ReactElement;
  // Large for the pages one starts from, small for one of many.
  small?: boolean;
  // Left out, the page has none: beside its list there is nothing to go back to.
  back?: { label?: string; go(): void } | false;
  onLongPress?(): void;
  right?: ReactNode;
}) {
  const c = usePalette();
  const { split, list, waiting, showList } = usePanes();
  const back = props.back ?? (split ? false : { go: goBack });
  const folded = props.back === undefined && split && !list;
  return (
    <View style={[styles.head, !back && !folded && styles.flush]}>
      {back && (
        <IconButton
          icon="back"
          label={back.label ?? '返回'}
          onPress={back.go}
        />
      )}
      {folded && (
        <>
          <IconButton
            icon="sidebar"
            label={waiting ? '展开任务列表，有任务等你处理' : '展开任务列表'}
            dot={waiting}
            onPress={showList}
          />
          <IconButton icon="plus" label="新建任务" onPress={() => openNew()} />
        </>
      )}
      <View style={styles.main}>
        <Text
          numberOfLines={1}
          accessibilityRole="header"
          accessibilityHint={props.onLongPress ? '长按可以重命名' : undefined}
          onLongPress={props.onLongPress}
          style={[props.small ? styles.small : styles.title, { color: c.text }]}
        >
          {props.title}
        </Text>
        {typeof props.sub === 'object' && props.sub}
        {typeof props.sub === 'string' && props.sub !== '' && (
          <Text
            numberOfLines={1}
            style={[styles.sub, { color: c.textTertiary }]}
          >
            {props.sub}
          </Text>
        )}
      </View>
      {props.right}
    </View>
  );
}

const styles = StyleSheet.create({
  page: { flex: 1 },
  head: {
    flexDirection: 'row',
    alignItems: 'center',
    minHeight: 56,
    paddingHorizontal: space.sm,
  },
  flush: { paddingLeft: 16 },
  main: { flex: 1, minWidth: 0, marginLeft: space.xs },
  title: { fontSize: 22, lineHeight: 30, fontWeight: '700' },
  small: { fontSize: 17, lineHeight: 24, fontWeight: '600' },
  sub: { fontSize: 13, lineHeight: 18 },
});
