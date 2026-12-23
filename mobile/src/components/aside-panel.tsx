import { routes } from '@shared/routes';
import { taskKey } from '@shared/state';
import type { SideQuestion } from '@shared/types';
import { useEffect, useRef, useState } from 'react';
import {
  KeyboardAvoidingView,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  View,
} from 'react-native';

import { Dock, DockError, DockInput } from '@/components/dock';
import { Icon } from '@/components/icon';
import { PanelPage } from '@/components/panel-page';
import { Spinner } from '@/components/spinner';
import { copy } from '@/components/toast';
import { useFollow } from '@/components/use-follow';
import { Markdown } from '@/markdown/markdown';
import { useRiftClient } from '@/rift/context';
import { useKept } from '@/rift/kept';
import { usePoll } from '@/rift/use-poll';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

const EVERY = 1500;

// AsidePanel asks about a task without touching its conversation; the answers come back only here.
export function AsidePanel(props: {
  device: string;
  id: string;
  onClose(): void;
}) {
  const c = usePalette();
  const { device, id } = props;
  const client = useRiftClient();
  const [list, setList] = useState<SideQuestion[] | null>(null);
  const [text, setText] = useKept(`aside:${taskKey(device, id)}`, () => '');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const load = () =>
    client?.run<SideQuestion[] | null>(routes.sideQuestions(device, id)).then(
      (l) => setList(l ?? []),
      (e: unknown) => setError(e instanceof Error ? e.message : String(e)),
    );
  const first = useRef(load);
  first.current = load;
  useEffect(() => void first.current(), [client, device, id]);
  const waiting = !!list?.some((q) => q.status === 'pending');
  usePoll(() => void load(), EVERY, waiting);
  const follow = useFollow();
  const said = text.trim();
  const ask = async () => {
    if (!client) return;
    setBusy(true);
    setError('');
    try {
      const q = await client.run<SideQuestion>(
        routes.askSide(device, id, said),
      );
      setText('');
      setList((l) => [...(l ?? []), q]);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };
  return (
    <PanelPage
      title="侧边追问"
      sub="不打断任务，回答只在这里"
      onClose={props.onClose}
    >
      <KeyboardAvoidingView behavior="padding" style={styles.fill}>
        <ScrollView
          {...follow.props}
          style={styles.fill}
          contentContainerStyle={styles.body}
        >
          {list?.length === 0 && (
            <Text style={[styles.p, { color: c.textTertiary }]}>
              基于这个任务的上下文提一个问题，比如“刚才为什么这样改”。
            </Text>
          )}
          {list === null && !error && (
            <Text style={[styles.p, { color: c.textTertiary }]}>正在读取…</Text>
          )}
          {list?.map((q) => (
            <View key={q.id} style={styles.one}>
              <Text
                style={[styles.me, { backgroundColor: c.fill, color: c.text }]}
              >
                {q.question}
              </Text>
              {q.status === 'pending' && (
                <View style={styles.wait}>
                  <Spinner size={16} />
                  <Text style={[styles.p, { color: c.textTertiary }]}>
                    思考中
                  </Text>
                </View>
              )}
              {q.status === 'answered' && (
                <Pressable
                  accessible={false}
                  onLongPress={() => void copy(q.answer)}
                >
                  <Markdown text={q.answer} />
                </Pressable>
              )}
              {q.status === 'failed' && (
                <Text style={[styles.p, { color: c.textError }]}>
                  没有回答：{q.error}
                </Text>
              )}
            </View>
          ))}
        </ScrollView>
        <Dock>
          <DockError>{error}</DockError>
          <View style={styles.row}>
            <DockInput
              accessibilityLabel="追问"
              multiline
              value={text}
              onChangeText={setText}
              placeholder="问一个和任务有关的问题"
              style={styles.field}
            />
            <Pressable
              accessibilityRole="button"
              accessibilityLabel="提问"
              accessibilityState={{ disabled: !said || busy || waiting }}
              disabled={!said || busy || waiting}
              onPress={() => void ask()}
              style={({ pressed }) => [
                styles.send,
                {
                  backgroundColor: c.cta,
                  opacity: !said || busy || waiting ? 0.35 : pressed ? 0.7 : 1,
                },
              ]}
            >
              <Icon name="up" color={c.ctaText} />
            </Pressable>
          </View>
        </Dock>
      </KeyboardAvoidingView>
    </PanelPage>
  );
}

const styles = StyleSheet.create({
  fill: { flex: 1 },
  body: { paddingHorizontal: 20, paddingBottom: space.lg, gap: space.lg },
  p: { fontSize: 15, lineHeight: 22 },
  one: { gap: space.md },
  me: {
    alignSelf: 'flex-end',
    maxWidth: '84%',
    overflow: 'hidden',
    borderRadius: 20,
    borderBottomRightRadius: 6,
    paddingVertical: space.md,
    paddingHorizontal: space.lg,
    fontSize: 16,
    lineHeight: 24,
  },
  wait: { flexDirection: 'row', alignItems: 'center', gap: space.sm },
  row: { flexDirection: 'row', alignItems: 'flex-end', gap: space.sm },
  field: { flex: 1, maxHeight: 140, lineHeight: 22, paddingVertical: space.md },
  send: {
    width: 44,
    height: 44,
    marginBottom: 2,
    borderRadius: radius.pill,
    alignItems: 'center',
    justifyContent: 'center',
  },
});
