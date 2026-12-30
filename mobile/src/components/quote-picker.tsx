import { bossy, byBoss } from '@shared/bosses';
import { taskPlace } from '@shared/chat';
import { clockTime } from '@shared/format';
import { plainMessage } from '@shared/pasted';
import { projectNamer } from '@shared/projects';
import {
  type Line,
  MAX_QUOTES,
  moveImages,
  type Quote,
  quotable,
  readable,
  TOO_MANY_QUOTES,
  USER,
} from '@shared/quote';
import {
  agentCalled,
  chatsToQuote,
  chosenNote,
  fromChat,
  strangerNote,
  strangers,
} from '@shared/quotepick';
import { visibleEvents } from '@shared/rewind';
import { routes } from '@shared/routes';
import { type DeviceResult, merge } from '@shared/search';
import { conversation, type DeviceTask, taskKey } from '@shared/state';
import { turnEnds, turnTimes } from '@shared/turns';
import { hideTasks } from '@shared/tasklink';
import type { TaskSearchHit } from '@shared/types';
import {
  facts,
  measure,
  talkIn,
  wholeNote,
  wholeQuote,
  wholeWarning,
} from '@shared/wholechat';
import {
  type ComponentRef,
  type ReactNode,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import {
  Modal,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  View,
} from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { useBosses } from '@/components/bosses';
import { Button } from '@/components/button';
import { DockInput, LINE } from '@/components/dock';
import { IconButton } from '@/components/icon-button';
import { Mark, Parts } from '@/components/quotes';
import { Segments, useCovers } from '@/components/sheet';
import { TextButton } from '@/components/text-button';
import type { RiftClient } from '@/rift/client';
import { useRiftClient } from '@/rift/context';
import { copyOf, dropFile } from '@/rift/files';
import { useTaskStore } from '@/rift/tasks';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

const WAIT = 250;

type At = { key: string; seq?: number };

// bringImages takes the pictures of a quote along into the conversation it is quoted in; missed is how many did not get
// there.
async function bringImages(
  client: RiftClient,
  q: Quote,
  from: DeviceTask,
  to: DeviceTask,
): Promise<{ quote: Quote; missed: number }> {
  const { images, ...rest } = q;
  if (!images?.length) return { quote: q, missed: 0 };
  const moved: Record<string, string> = {};
  for (const id of images) {
    let uri = '';
    try {
      const { mime, bytes } = await client.readAttachment(
        from.device,
        from.id,
        id,
      );
      const kind = mime.split(';')[0].trim();
      const file = copyOf(
        `引用的图片.${kind.split('/')[1]?.replace(/\+.*/, '') || 'png'}`,
        kind,
        bytes,
      );
      uri = file.uri;
      moved[id] = (await client.upload(to.device, to.id, file)).id;
    } catch {
      // Counted as missed.
    } finally {
      if (uri) dropFile(uri);
    }
  }
  const there = images.flatMap((id) => moved[id] ?? []);
  return {
    quote: {
      ...rest,
      ...(there.length ? { images: there } : {}),
      text: moveImages(q.text, moved),
    },
    missed: images.length - there.length,
  };
}

// QuotePicker chooses what to quote: from this conversation or any other of the user's (decision 0232).
export function QuotePicker(props: {
  here: DeviceTask;
  // How many the message quotes already.
  had: number;
  onQuote(quotes: Quote[]): void;
  onClose(): void;
}) {
  const c = usePalette();
  const inset = useSafeAreaInsets();
  const { here, had } = props;
  const client = useRiftClient();
  const { state, me, order, deviceName, deviceOnline, projects } =
    useTaskStore();
  const bosses = useBosses();
  const [query, setQuery] = useState('');
  const [found, setFound] = useState<Record<string, DeviceResult>>({});
  const [at, setAt] = useState<At | null>(null);
  const q = query.trim();
  const tasks = useMemo(() => Object.values(state.tasks), [state.tasks]);
  const near = order.filter(deviceOnline);
  const nearKey = JSON.stringify(near);
  useEffect(() => {
    if (!client || !q) return setFound({});
    let live = true;
    const timer = setTimeout(() => {
      for (const device of JSON.parse(nearKey) as string[])
        client
          .run<TaskSearchHit[] | null>(routes.search(device, q))
          .then(
            (hits): DeviceResult => ({ hits: hits ?? [] }),
            (e: unknown): DeviceResult => ({
              error: e instanceof Error ? e.message : String(e),
            }),
          )
          .then((r) => live && setFound((f) => ({ ...f, [device]: r })));
    }, WAIT);
    return () => {
      live = false;
      clearTimeout(timer);
    };
  }, [client, q, nearKey]);
  const named = useMemo(() => projectNamer(projects), [projects]);
  const place = (t: DeviceTask) => taskPlace(t, deviceName, named);
  const {
    recent,
    bosses: others,
    away,
  } = chatsToQuote(tasks, here, me, deviceOnline);
  const { rows, failed } = merge(near, found);
  const quiet = { color: c.textTertiary };
  const row = (t: DeviceTask, small: string, off = false, seq?: number) => (
    <Pressable
      key={t.key}
      accessibilityRole="button"
      accessibilityLabel={`${t.title}，${small}`}
      accessibilityState={{ disabled: off }}
      disabled={off}
      onPress={() => setAt({ key: t.key, seq })}
      style={({ pressed }) => [
        styles.row,
        {
          borderBottomColor: c.separator,
          opacity: off || pressed ? 0.5 : 1,
        },
      ]}
    >
      <Text numberOfLines={1} style={[styles.name, { color: c.text }]}>
        {t.title}
      </Text>
      <Text numberOfLines={2} style={[styles.small, quiet]}>
        {small}
      </Text>
    </Pressable>
  );
  const head = (text: string) => (
    <Text style={[styles.head, { color: c.textSecondary }]}>{text}</Text>
  );
  const task = at && (state.tasks[at.key] ?? null);
  useCovers();
  return (
    <Modal
      animationType="slide"
      supportedOrientations={['portrait', 'landscape']}
      onRequestClose={() => (at ? setAt(null) : props.onClose())}
    >
      <View
        style={[
          styles.page,
          {
            backgroundColor: c.bg,
            paddingTop: inset.top,
            paddingBottom: Math.max(inset.bottom, space.lg),
          },
        ]}
      >
        {at && task ? (
          <Inside
            key={at.key}
            at={at}
            task={task}
            here={here}
            had={had}
            stranger={strangers(task, here, bosses, byBoss(tasks))}
            agent={agentCalled(task, bosses)}
            self={agentCalled(here, bosses)}
            onBack={() => setAt(null)}
            onQuote={props.onQuote}
          />
        ) : (
          <>
            <Top title="引用">
              <IconButton icon="close" label="关闭" onPress={props.onClose} />
            </Top>
            <DockInput
              accessibilityLabel="找一段对话"
              autoCapitalize="none"
              autoCorrect={false}
              value={query}
              onChangeText={setQuery}
              placeholder="按标题或内容搜索"
              style={{ backgroundColor: c.fill }}
            />
            <ScrollView
              keyboardShouldPersistTaps="handled"
              style={styles.wide}
              contentContainerStyle={styles.list}
            >
              {q ? (
                <>
                  {rows.map(({ device, hit }) => {
                    const t = state.tasks[taskKey(device, hit.task.id)];
                    return (
                      t &&
                      row(
                        t,
                        hit.snippet || place(t),
                        false,
                        hit.seq || undefined,
                      )
                    );
                  })}
                  {rows.length === 0 && (
                    <Text style={[styles.note, quiet]}>
                      {near.some((d) => !found[d])
                        ? '正在搜索…'
                        : '没有找到相关的对话'}
                    </Text>
                  )}
                  {[
                    ...failed.map((f) => f.device),
                    ...order.filter((d) => !deviceOnline(d)),
                  ].map((d) => (
                    <Text key={d} style={[styles.note, quiet]}>
                      「{deviceName(d)}」现在连不上，没有搜它
                    </Text>
                  ))}
                </>
              ) : (
                <>
                  {row(here, '这段对话，你正在看的')}
                  {recent.length > 0 && head('最近')}
                  {recent.map((t) => row(t, place(t)))}
                  {others.length > 0 && head('总管')}
                  {others.map((t) => row(t, place(t)))}
                  {away.length > 0 && head('现在打不开')}
                  {away.map((t) =>
                    row(t, `「${deviceName(t.device)}」离线`, true),
                  )}
                </>
              )}
            </ScrollView>
          </>
        )}
      </View>
    </Modal>
  );
}

function Top(props: { title: string; onBack?(): void; children?: ReactNode }) {
  const c = usePalette();
  return (
    <View style={styles.top}>
      {props.onBack && (
        <IconButton icon="back" label="返回" onPress={props.onBack} />
      )}
      <Text
        accessibilityRole="header"
        numberOfLines={1}
        style={[styles.title, { color: c.text }]}
      >
        {props.title}
      </Text>
      {props.children}
    </View>
  );
}

// Inside is one conversation, to choose from what was said in it.
function Inside(props: {
  at: At;
  task: DeviceTask;
  here: DeviceTask;
  had: number;
  stranger: string;
  agent: string;
  self: string;
  onBack(): void;
  onQuote(quotes: Quote[]): void;
}) {
  const c = usePalette();
  const client = useRiftClient();
  const {
    state,
    history,
    openHistory,
    retryHistory,
    earlierHistory,
    openEarlier,
    retryEarlierHistory,
  } = useTaskStore();
  const { at, task, here, had, agent } = props;
  const { device, id, key } = task;
  useEffect(() => openHistory(device, id), [openHistory, device, id]);
  const events = state.events[key];
  const complete = !!state.complete[key];
  const loading = history(device, id);
  const older = earlierHistory(device, id);
  const ready = !!state.loaded[key] && !loading.loading;
  const lines = useMemo(() => {
    const visible = visibleEvents(events ?? []);
    const items = conversation(visible);
    return quotable(
      items,
      turnEnds(items, turnTimes(visible).ended),
      new Map(visible.map((e) => [String(e.seq), e.ts])),
      complete,
      agent,
      plainMessage,
    );
  }, [events, complete, agent]);
  const [chosen, setChosen] = useState<string[]>([]);
  const [part, setPart] = useState<Line | null>(null);
  // All of the conversation is to be quoted, not some of what was said in it.
  const [all, setAll] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const list = useRef<ComponentRef<typeof ScrollView>>(null);
  // Opened at its end, or at what the search found; what is added above later moves nothing.
  const placed = useRef(false);
  const first = events?.[0]?.seq;
  const seeking = !!at.seq && ready && !complete && (first ?? 0) > at.seq;
  useEffect(() => {
    if (seeking && first !== undefined) openEarlier(device, id, first);
  }, [seeking, first, openEarlier, device, id]);
  // All of it has to be there to know what goes along.
  const reading = all && ready && !complete && !older.error;
  useEffect(() => {
    if (reading && first !== undefined) openEarlier(device, id, first);
  }, [reading, first, openEarlier, device, id]);
  const talk = useMemo(
    () => (all && complete ? talkIn(events ?? [], agent) : null),
    [all, complete, events, agent],
  );
  const whole = talk && measure(talk);
  const target = at.seq
    ? lines.findLast((l) => (l.quote.seq ?? 0) <= at.seq!)?.key
    : undefined;
  const picked = lines.filter((l) => chosen.includes(l.key));

  const quote = async (quotes: Quote[]) => {
    if (had + quotes.length > MAX_QUOTES)
      return setError(chosenNote(had, quotes.length));
    if (task.key === here.key || !client) return props.onQuote(quotes);
    setBusy(true);
    const got: Quote[] = [];
    let missed = 0;
    for (const x of quotes) {
      const r = await bringImages(client, fromChat(x, task, here), task, here);
      missed += r.missed;
      got.push(r.quote);
    }
    setBusy(false);
    // Said once; a second tap goes on without them.
    if (missed && !error)
      return setError(
        `有 ${missed} 张图没能带过来，再点一次就只引用文字和其余的图`,
      );
    props.onQuote(got);
  };

  const quiet = { color: c.textTertiary };
  const title = task.key === here.key ? '这段对话' : task.title;
  if (part)
    return (
      <>
        <Top title="引用哪一段" onBack={() => setPart(null)} />
        <ScrollView style={styles.wide} contentContainerStyle={styles.list}>
          <Parts
            text={part.quote.text}
            onPick={(text) => {
              const { images: _, ...rest } = part.quote;
              void quote([
                {
                  ...rest,
                  // A picture in it stays where it is.
                  text: task.key === here.key ? text : moveImages(text, {}),
                },
              ]);
            }}
          />
          {!!error && <Text style={[styles.note, quiet]}>{error}</Text>}
        </ScrollView>
      </>
    );
  const tabs = task.key !== here.key && (
    <Segments
      label="引用多少"
      options={[
        ['some', '挑几条'],
        ['all', '整个对话'],
      ]}
      value={all ? 'all' : 'some'}
      onPick={(v) => {
        setAll(v === 'all');
        setError('');
      }}
    />
  );
  if (all)
    return (
      <>
        <Top title={title} onBack={props.onBack} />
        {tabs}
        <ScrollView style={styles.wide} contentContainerStyle={styles.list}>
          <Text style={[styles.wholeTitle, { color: c.text }]}>
            引用整个对话「{task.title}」
          </Text>
          <Text style={[styles.foot, { color: c.textSecondary }]}>
            {wholeNote(props.self, props.stranger, !!whole?.long)}
          </Text>
          {whole ? (
            facts(whole, agent, new Date()).map(([what, how]) => (
              <View
                key={what}
                style={[styles.fact, { borderTopColor: c.separator }]}
              >
                <Text style={[styles.what, quiet]}>{what}</Text>
                <Text style={[styles.how, { color: c.text }]}>{how}</Text>
              </View>
            ))
          ) : older.error || loading.error ? (
            <TextButton
              label={`没能读完：${older.error || loading.error}，重试`}
              onPress={() =>
                older.error
                  ? retryEarlierHistory(device, id)
                  : retryHistory(device, id)
              }
            />
          ) : (
            <Text accessibilityRole="summary" style={[styles.note, quiet]}>
              正在读完这段对话，已读 {events?.length ?? 0} 条记录…
            </Text>
          )}
          {!!whole && !!props.stranger && (
            <Text
              style={[styles.warn, { backgroundColor: c.fill, color: c.text }]}
            >
              {wholeWarning(props.self, bossy(here))}
            </Text>
          )}
        </ScrollView>
        <Text accessibilityRole="summary" style={[styles.foot, quiet]}>
          {had >= MAX_QUOTES
            ? TOO_MANY_QUOTES
            : `算 1 条，一条消息最多 ${MAX_QUOTES} 条`}
        </Text>
        <Button
          label={
            props.stranger && whole
              ? `带整个对话，${whole.count} 条`
              : '引用整个对话'
          }
          primary
          disabled={!whole?.count || had >= MAX_QUOTES}
          onPress={() =>
            talk &&
            props.onQuote([
              wholeQuote(talk, { title: task.title, task: id }, new Date()),
            ])
          }
        />
      </>
    );
  return (
    <>
      <Top title={title} onBack={props.onBack} />
      {tabs}
      <ScrollView
        ref={list}
        testID="quote-lines"
        maintainVisibleContentPosition={{ minIndexForVisible: 1 }}
        style={styles.wide}
        contentContainerStyle={styles.list}
        onContentSizeChange={() => {
          if (placed.current || !ready || seeking || target) return;
          placed.current = true;
          list.current?.scrollToEnd({ animated: false });
        }}
      >
        {loading.error ? (
          <TextButton
            label={`${loading.error}，重试`}
            onPress={() => retryHistory(device, id)}
          />
        ) : !ready || seeking || older.loading ? (
          <Text style={[styles.note, quiet]}>正在加载…</Text>
        ) : older.error ? (
          <TextButton
            label={`${older.error}，重试`}
            onPress={() => retryEarlierHistory(device, id)}
          />
        ) : complete ? (
          lines.length === 0 && (
            <Text style={[styles.note, quiet]}>还没有可以引用的话</Text>
          )
        ) : (
          <TextButton
            label="加载更早的消息"
            quiet
            onPress={() =>
              first !== undefined && openEarlier(device, id, first)
            }
          />
        )}
        {lines.map((l) => {
          const on = chosen.includes(l.key);
          const who = l.quote.by === USER ? '你' : l.quote.by;
          const when = l.quote.at ? clockTime(l.quote.at, new Date()) : '';
          return (
            <Pressable
              key={l.key}
              accessibilityRole="checkbox"
              accessibilityState={{ checked: on }}
              accessibilityLabel={`${who}：${readable(l.quote.text)}`}
              accessibilityHint="长按可以只引用其中一段"
              onLayout={(e) => {
                if (l.key !== target || placed.current) return;
                placed.current = true;
                const { y } = e.nativeEvent.layout;
                list.current?.scrollTo({
                  y: Math.max(0, y - 80),
                  animated: false,
                });
              }}
              onPress={() => {
                setError('');
                setChosen((k) =>
                  on ? k.filter((x) => x !== l.key) : [...k, l.key],
                );
              }}
              onLongPress={() => {
                setError('');
                setPart(l);
              }}
              style={[
                styles.line,
                (on || l.key === target) && {
                  backgroundColor: on ? c.fill : c.ring,
                },
              ]}
            >
              <Mark on={on} />
              <View style={styles.words}>
                <Text style={[styles.small, quiet]}>
                  {[who, when].filter(Boolean).join(' · ')}
                </Text>
                <Text
                  numberOfLines={6}
                  style={[styles.said, { color: c.text }]}
                >
                  {readable(l.quote.text) || hideTasks(l.quote.text)}
                </Text>
              </View>
            </Pressable>
          );
        })}
      </ScrollView>
      <Text accessibilityRole="summary" style={[styles.foot, quiet]}>
        {error ||
          (props.stranger && picked.length
            ? strangerNote(
                props.stranger,
                props.self,
                bossy(here),
                picked.length,
              )
            : chosenNote(had, picked.length))}
      </Text>
      <Button
        label={picked.length ? `引用 ${picked.length} 条` : '引用'}
        primary
        busy={busy}
        disabled={!picked.length || had + picked.length > MAX_QUOTES}
        onPress={() => void quote(picked.map((l) => l.quote))}
      />
    </>
  );
}

const styles = StyleSheet.create({
  page: {
    flex: 1,
    width: '100%',
    maxWidth: LINE + 40,
    alignSelf: 'center',
    paddingHorizontal: 20,
    gap: space.sm,
  },
  top: {
    flexDirection: 'row',
    alignItems: 'center',
    minHeight: 56,
    gap: space.xs,
    marginHorizontal: -space.sm,
    paddingLeft: space.sm,
  },
  title: { flex: 1, fontSize: 20, lineHeight: 28, fontWeight: '700' },
  // What is chosen reaches a little beyond the words.
  wide: { marginHorizontal: -space.md },
  list: { paddingHorizontal: space.md, paddingBottom: space.lg },
  head: {
    paddingTop: space.lg,
    fontSize: 13,
    lineHeight: 18,
    fontWeight: '600',
  },
  row: {
    paddingVertical: space.md,
    borderBottomWidth: StyleSheet.hairlineWidth,
  },
  name: { fontSize: 16, lineHeight: 23, fontWeight: '500' },
  small: { fontSize: 13, lineHeight: 18 },
  note: { fontSize: 14, lineHeight: 20, paddingVertical: space.md },
  line: {
    flexDirection: 'row',
    gap: space.md,
    padding: space.md,
    marginHorizontal: -space.md,
    borderRadius: radius.control,
  },
  words: { flex: 1, minWidth: 0 },
  said: { fontSize: 16, lineHeight: 24 },
  foot: { fontSize: 14, lineHeight: 20 },
  wholeTitle: { fontSize: 18, lineHeight: 26, fontWeight: '700' },
  fact: {
    flexDirection: 'row',
    gap: space.lg,
    paddingVertical: space.md,
    borderTopWidth: StyleSheet.hairlineWidth,
  },
  what: { width: 56, fontSize: 15, lineHeight: 22 },
  how: { flex: 1, fontSize: 15, lineHeight: 22 },
  warn: {
    marginTop: space.sm,
    padding: space.md,
    borderRadius: radius.control,
    fontSize: 15,
    lineHeight: 22,
  },
});
