import { findDetail } from '@shared/detail';
import { conversation, taskKey } from '@shared/state';
import { memo, useEffect, useMemo } from 'react';
import { ScrollView, StyleSheet, Text, View } from 'react-native';

import { IconButton } from '@/components/icon-button';
import { useFollow } from '@/components/use-follow';
import { Page, PageHead } from '@/layout/page';
import { usePanes } from '@/layout/panes';
import { useTaskStore } from '@/rift/tasks';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

const PIECE = 1500;

// pieces cuts a text between lines: Android is slow with one that is many screens long, and only the last of them
// changes while the agent thinks.
export function pieces(text: string): string[] {
  const out: string[] = [];
  let part = '';
  for (const line of text.split('\n')) {
    if (part.length > PIECE) {
      out.push(part);
      part = line;
    } else part = part === '' && !out.length ? line : `${part}\n${line}`;
  }
  return [...out, part];
}

const Piece = memo(function Piece({ text }: { text: string }) {
  const c = usePalette();
  return (
    <Text selectable style={[styles.text, { color: c.textSecondary }]}>
      {text}
    </Text>
  );
});

// ThoughtDetail is all of one stretch of thinking.
export function ThoughtDetail(props: {
  device: string;
  id: string;
  // By its key.
  thought: string;
  // To the sub-agent it is of.
  onBack?(): void;
  onClose(): void;
}) {
  const { device, id } = props;
  const c = usePalette();
  const { split } = usePanes();
  const { state, history, openHistory } = useTaskStore();
  const key = taskKey(device, id);
  const known = !!state.tasks[key];
  const events = state.events[key];
  useEffect(() => {
    if (known) openHistory(device, id);
  }, [known, openHistory, device, id]);
  const items = useMemo(() => conversation(events ?? []), [events]);
  const found = findDetail(items, props.thought);
  const thought = found?.kind === 'think' ? found : null;
  const loading = history(device, id);
  return (
    <Page as="panel">
      <PageHead
        small
        title="思考过程"
        sub={thought ? (thought.streaming ? '思考中' : '已结束') : undefined}
        back={
          props.onBack
            ? { label: '返回上一层', go: props.onBack }
            : split
              ? false
              : { go: props.onClose }
        }
        right={
          split ? (
            <IconButton icon="close" label="关闭" onPress={props.onClose} />
          ) : undefined
        }
      />
      {thought ? (
        <Whole text={thought.text} streaming={thought.streaming} />
      ) : (
        <Text style={[styles.p, { color: c.textTertiary }]}>
          {!known || loading.loading
            ? '正在加载对话记录…'
            : loading.error
              ? `没能加载对话记录：${loading.error}`
              : '找不到这段思考。'}
        </Text>
      )}
    </Page>
  );
}

function Whole({ text, streaming }: { text: string; streaming: boolean }) {
  const follow = useFollow(streaming ? 'end' : 'start');
  return (
    <ScrollView
      {...follow}
      style={styles.scroll}
      contentContainerStyle={styles.body}
    >
      <View testID="thought-panel">
        {pieces(text).map((p, i) => (
          <Piece key={i} text={p} />
        ))}
      </View>
    </ScrollView>
  );
}

const styles = StyleSheet.create({
  scroll: { flex: 1 },
  body: { paddingHorizontal: 20, paddingBottom: space.xl },
  text: { fontSize: 15, lineHeight: 24 },
  p: { fontSize: 15, lineHeight: 21, paddingHorizontal: 20 },
});
