import {
  actsOf,
  ALL,
  awayToEnd,
  columnsOf,
  endActs,
  endedText,
  finishedText,
  noteOf,
  originOf,
  partsOf,
  placeOf,
  quickAsks,
  type Thing,
  thingAt,
  thingKey,
  things,
} from '@shared/board';
import { askAway, offBar, talkAway } from '@shared/boardaway';
import { bossy } from '@shared/bosses';
import { isEnded } from '@shared/ended';
import { askedBy, handsIn, lineActs } from '@shared/line';
import { routes } from '@shared/routes';
import { backNote } from '@shared/settled';
import { taskOf } from '@shared/state';
import type { Todo, TodoTalk } from '@shared/types';
import { knownGit } from '@shared/workplace';
import { router } from 'expo-router';
import {
  type ComponentRef,
  type ReactNode,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import {
  KeyboardAvoidingView,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  TextInput,
  View,
} from 'react-native';

import { Acts } from '@/components/board-page';
import {
  EndedNote,
  Mark,
  useBoardActs,
  useEnding,
} from '@/components/board-parts';
import { Button } from '@/components/button';
import { Icon } from '@/components/icon';
import { IconButton } from '@/components/icon-button';
import { Asked, type Line, LineSteps, useLine } from '@/components/line';
import { PlaceLine, PlaceSheet } from '@/components/place';
import { Field } from '@/components/setting-page';
import { Confirm } from '@/components/settings/confirm';
import { Sheet, SheetItem } from '@/components/sheet';
import { Spinner } from '@/components/spinner';
import { useWaited, useWaits } from '@/components/waits';
import { TakenPart } from '@/components/took';
import { goBack } from '@/layout/go';
import { Page, PageHead } from '@/layout/page';
import { Markdown } from '@/markdown/markdown';
import { taskHref } from '@/rift/routes';
import { useTaskStore } from '@/rift/tasks';
import { useAsk, useRead } from '@/rift/use-ask';
import { useNow } from '@/rift/use-now';
import { radius, space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

// ThingPage is one thing on the board in full, with the talk about it.
export function ThingPage(props: { device: string; id: string }) {
  const { id } = props;
  const c = usePalette();
  const { boards, categories, deviceName, deviceOnline, ended, order, state } =
    useTaskStore();
  const now = useNow();
  const t = useMemo(
    () => thingAt(things(boards), thingKey(props.device, id)),
    [boards, props.device, id],
  );
  // Older ones that are done are not in what is held.
  const [last, setLast] = useState<Thing>();
  if (t && t !== last) setLast(t);
  // It may have gone to another one while it is open.
  const device = (t ?? last)?.device ?? props.device;
  const shown = t ?? (deviceOnline(device) ? last : undefined);
  const online = deviceOnline(device) && !shown?.off;
  const bar = shown?.off && offBar(shown, deviceName, now);
  const { act, dialog, error } = useBoardActs(goBack);
  const ending = useEnding(shown);
  const waits = useLine(shown);
  const line = useMemo<Line>(
    () => ({
      lined: columnsOf(things(boards)).lined,
      hands: handsIn({ boards, categories, online: deviceOnline, tab: ALL }),
    }),
    [boards, categories, deviceOnline],
  );
  const ask = useAsk();
  const talk = useRead<TodoTalk[]>(routes.todoTalk(device, id));
  const { reload } = talk;
  const moved = state.boards[device] ?? 0;
  useEffect(() => void reload(), [reload, moved]);
  const [text, setText] = useState('');
  const [problem, setProblem] = useState('');
  const [menu, setMenu] = useState(false);
  const [editing, setEditing] = useState(false);
  const [atPlace, setAtPlace] = useState(false);
  const feed = useRef<ComponentRef<typeof ScrollView>>(null);
  const list = talk.data ?? [];
  const thinking = list.length > 0 && !list[list.length - 1].answer;
  const said = list.length + (thinking ? 0 : 1);
  useEffect(() => {
    if (said > 1) feed.current?.scrollToEnd({ animated: true });
  }, [said]);
  const say = async (q: string) => {
    if (!q.trim() || thinking || !online) return;
    const r = await ask<TodoTalk>(routes.askTodo(device, id, q.trim()));
    setProblem(r.ok ? '' : r.error);
    if (!r.ok) return;
    setText('');
    talk.set([...list, r.data]);
  };
  if (!shown)
    return (
      <Page>
        <PageHead title="任务板" back={{ go: goBack }} />
        <Text style={[styles.p, styles.pad, { color: c.textTertiary }]}>
          {deviceOnline(device)
            ? '这件事不在任务板上了。'
            : `${deviceName(device)} 离线了，等它上线后才能看。`}
        </Text>
      </Page>
    );
  const place = placeOf(shown);
  const task = taskOf(state.tasks, device, shown.task_id ?? '');
  const { more } = actsOf(shown);
  const inLine =
    place === 'lined' && online ? lineActs(shown, line.lined, line.hands) : [];
  const [begin] = inLine;
  const near = inLine.filter((a) => ['start', 'first', 'off'].includes(a.act));
  return (
    <Page>
      <KeyboardAvoidingView style={styles.fill} behavior="padding">
        <PageHead
          small
          title=""
          back={{ go: goBack }}
          right={
            !shown.off &&
            !shown.moving && (
              <IconButton
                icon="more"
                label="更多"
                onPress={() => setMenu(true)}
              />
            )
          }
        />
        <ScrollView
          ref={feed}
          keyboardShouldPersistTaps="handled"
          style={styles.fill}
          contentContainerStyle={styles.body}
        >
          <Text style={[styles.small, { color: c.textTertiary }]}>
            {[originOf(shown), order.length > 1 && deviceName(device)]
              .filter(Boolean)
              .join(' · ')}
          </Text>
          <Text
            accessibilityRole="header"
            style={[styles.title, { color: c.text }]}
          >
            {shown.title}
          </Text>
          {task && !bossy(task) && (
            <PlaceLine
              task={task}
              git={knownGit(task)}
              onPress={() => setAtPlace(true)}
            />
          )}
          {!!shown.text && <Markdown text={shown.text} />}
          <TakenPart t={shown} now={now} />
          {partsOf(shown).map(([name, words]) => (
            <View key={name}>
              <Text style={[styles.name, { color: c.textSecondary }]}>
                {name}
              </Text>
              <Markdown text={words} />
            </View>
          ))}
          {(place === 'now' || place === 'finished') && (
            <Progress t={shown} note={noteOf(shown, now)} />
          )}
          {place === 'lined' ? (
            <LineSteps t={shown} line={line} says={waits.says} />
          ) : (
            <Asked t={shown} who={askedBy(shown)} />
          )}
          {place === 'finished' && !!shown.result && (
            <ForBoss text={shown.result} />
          )}
          {shown.clash?.map((x) => (
            <Pressable
              key={x.file + x.task_id}
              accessibilityRole="button"
              onPress={() => router.push(taskHref(device, x.task_id))}
            >
              <Text style={[styles.small, { color: c.textAttention }]}>
                「{x.title}」也在改 {x.file}，合在一起时可能冲突
              </Text>
            </Pressable>
          ))}
          {isEnded(ended, shown) && (
            <EndedNote
              t={shown}
              online={online}
              busy={ending.busy}
              onUndo={() => void ending.run('next')}
            />
          )}
          {bar && !isEnded(ended, shown) && (
            <View style={[styles.away, { backgroundColor: c.fill }]}>
              <Text style={[styles.awayTitle, { color: c.text }]}>
                {bar.title}
              </Text>
              <Text style={[styles.awayText, { color: c.textSecondary }]}>
                {`${bar.until}。${bar.text}`}
              </Text>
            </View>
          )}
          {!bar && (
            <>
              <Acts t={shown} onAct={(a) => act(shown, a)}>
                {near.map((a, i) => (
                  <Button
                    key={a.act}
                    label={a.label}
                    primary={i === 0}
                    disabled={waits.busy}
                    onPress={() => void waits.act(a.act)}
                    style={styles.end}
                  />
                ))}
                {place === 'finished' && online && (
                  <Button
                    label={endActs.done.label}
                    disabled={ending.busy}
                    onPress={() => void ending.run('done')}
                    style={styles.end}
                  />
                )}
              </Acts>
              {shown.settled && (
                <Text style={[styles.small, { color: c.textTertiary }]}>
                  {backNote(shown)}
                </Text>
              )}
              {place === 'finished' && (
                <Text style={[styles.small, { color: c.textTertiary }]}>
                  {online ? `${endedText.before}。` : awayToEnd('done')}
                </Text>
              )}
            </>
          )}
          {begin && (
            <Text
              accessibilityRole={waits.error ? 'alert' : undefined}
              style={[
                styles.small,
                { color: waits.error ? c.textError : c.textTertiary },
              ]}
            >
              {waits.error || `「${begin.label}」${begin.note}。`}
            </Text>
          )}
          {ending.error !== '' && (
            <Text
              accessibilityRole="alert"
              style={[styles.small, { color: c.textError }]}
            >
              {ending.error}
            </Text>
          )}
          {error !== '' && (
            <Text
              accessibilityRole="alert"
              style={[styles.small, { color: c.textError }]}
            >
              {error}
            </Text>
          )}
          <View style={[styles.line, { backgroundColor: c.separator }]} />
          {list.map((x) => (
            <View key={x.seq} style={styles.turn}>
              <Text
                style={[styles.me, { backgroundColor: c.fill, color: c.text }]}
              >
                {x.question}
              </Text>
              <Text style={[styles.small, { color: c.textTertiary }]}>
                {x.from ? `「${x.from.title}」的 Agent` : 'Agent'}
              </Text>
              {x.answer ? <Markdown text={x.answer} /> : <Spinner />}
            </View>
          ))}
        </ScrollView>
        <View style={styles.foot}>
          {problem !== '' && (
            <Text
              accessibilityRole="alert"
              style={[styles.small, { color: c.textError }]}
            >
              {problem}
            </Text>
          )}
          {!bar && (
            <ScrollView
              horizontal
              keyboardShouldPersistTaps="handled"
              showsHorizontalScrollIndicator={false}
              contentContainerStyle={styles.quick}
            >
              {quickAsks(shown).map((q) => (
                <Pressable
                  key={q}
                  accessibilityRole="button"
                  disabled={thinking}
                  onPress={() => void say(q)}
                  style={[
                    styles.chip,
                    {
                      borderColor: c.borderStrong,
                      opacity: thinking ? 0.45 : 1,
                    },
                  ]}
                >
                  <Text style={[styles.chipText, { color: c.textSecondary }]}>
                    {q}
                  </Text>
                </Pressable>
              ))}
            </ScrollView>
          )}
          <View
            style={[
              styles.box,
              bar
                ? { backgroundColor: c.fill, borderColor: c.fill }
                : { backgroundColor: c.surface, borderColor: c.separator },
            ]}
          >
            <TextInput
              accessibilityLabel="接着聊这件事"
              placeholder={bar ? askAway(shown, deviceName) : '接着聊这件事'}
              placeholderTextColor={c.textTertiary}
              editable={!bar}
              // All of the reason is to be read, also in large type.
              multiline={!!bar}
              value={bar ? '' : text}
              onChangeText={setText}
              onSubmitEditing={() => void say(text)}
              style={[styles.input, { color: c.text }]}
            />
            {!bar && (
              <Pressable
                accessibilityRole="button"
                accessibilityLabel="问"
                disabled={!text.trim() || thinking}
                onPress={() => void say(text)}
                style={[
                  styles.round,
                  {
                    backgroundColor: c.cta,
                    opacity: !text.trim() || thinking ? 0.4 : 1,
                  },
                ]}
              >
                <Icon name="up" color={c.ctaText} />
              </Pressable>
            )}
          </View>
          <Text style={[styles.small, styles.hint, { color: c.textTertiary }]}>
            {!bar
              ? '只是聊，不会开始做，也不改文件'
              : list.length === 0 && talkAway}
          </Text>
        </View>
      </KeyboardAvoidingView>
      {menu && online && (
        <Sheet label="这件事" onClose={() => setMenu(false)}>
          <SheetItem
            label="改标题和说明"
            onPress={() => {
              setMenu(false);
              setEditing(true);
            }}
          />
          {inLine
            .filter((a) => !near.includes(a))
            .map((a) => (
              <SheetItem
                key={a.act}
                label={a.label}
                onPress={() => {
                  setMenu(false);
                  void waits.act(a.act);
                }}
              />
            ))}
          {more.map((m) => (
            <SheetItem
              key={m.act}
              label={m.label}
              danger={m.act === 'delete'}
              onPress={() => {
                setMenu(false);
                act(shown, m.act);
              }}
            />
          ))}
        </Sheet>
      )}
      {editing && online && (
        <EditThing t={shown} onClose={() => setEditing(false)} />
      )}
      {atPlace && task && (
        <PlaceSheet task={task} onClose={() => setAtPlace(false)} />
      )}
      {dialog}
      {waits.dialog}
    </Page>
  );
}

function EditThing({ t, onClose }: { t: Thing; onClose(): void }) {
  const ask = useAsk();
  const { putTodo } = useTaskStore();
  const [title, setTitle] = useState(t.title);
  const [text, setText] = useState(t.text ?? '');
  return (
    <Confirm
      title="改这件事"
      body=""
      action="保存"
      danger={false}
      onYes={async () => {
        const r = await ask<Todo>(
          routes.changeTodo(t.device, t.id, {
            version: t.version,
            title: title.trim(),
            text: text.trim(),
          }),
        );
        if (r.ok) putTodo(t.device, r.data);
        return r.ok ? null : r.error;
      }}
      onClose={onClose}
    >
      <Field label="标题" autoFocus value={title} onChangeText={setTitle} />
      <Field label="说明" multiline value={text} onChangeText={setText} />
    </Confirm>
  );
}

// Progress is what the agent that does it says about its work.
function Progress({ t, note }: { t: Thing; note: string }) {
  const c = usePalette();
  const { did = [], doing, next, blocked } = t.card ?? {};
  const wait = useWaits().of(t);
  const waits = useWaited(wait);
  const finished = placeOf(t) === 'finished';
  const line = (key: string, mark: ReactNode, words: string, loud = false) => (
    <View key={key} style={styles.step}>
      {mark}
      <Text
        style={[
          styles.p,
          styles.fill,
          { color: loud ? c.text : c.textTertiary },
        ]}
      >
        {words}
      </Text>
    </View>
  );
  const check = <Icon name="check" size={16} color={c.textSecondary} />;
  return (
    <View
      accessibilityLabel="进展"
      style={[styles.steps, { backgroundColor: c.fill }]}
    >
      {did.map((d) => line(d, check, d))}
      {finished
        ? line(
            'over',
            <Icon name="check-ring" size={16} color={c.textSecondary} />,
            finishedText.now,
            true,
          )
        : line(
            'doing',
            t.off || wait ? <Mark t={t} /> : <Spinner size={16} />,
            doing || waits || note,
            true,
          )}
      {wait && !!doing && (
        <View style={styles.step}>
          <View style={styles.gap} />
          <Text style={[styles.p, styles.fill, { color: c.textTertiary }]}>
            {waits}
          </Text>
        </View>
      )}
      {!!blocked &&
        line(
          'blocked',
          <Icon name="alert" size={16} color={c.textAttention} />,
          `卡住了：${blocked}`,
          true,
        )}
      {!!(finished || next) &&
        line(
          'next',
          <View style={styles.gap} />,
          finished ? finishedText.next : (next ?? ''),
        )}
    </View>
  );
}

// ForBoss is what the agent wrote about its work for the boss that checks it.
function ForBoss({ text }: { text: string }) {
  const c = usePalette();
  const [open, setOpen] = useState(false);
  return (
    <View>
      <Pressable
        accessibilityRole="button"
        accessibilityState={{ expanded: open }}
        onPress={() => setOpen(!open)}
        style={styles.fold}
      >
        <View style={open && styles.turned}>
          <Icon name="chevron" size={16} color={c.textTertiary} />
        </View>
        <Text style={[styles.name, { color: c.textSecondary }]}>
          {finishedText.words}
        </Text>
      </Pressable>
      {open && <Markdown text={text} />}
    </View>
  );
}

const styles = StyleSheet.create({
  fill: { flex: 1 },
  end: { minHeight: 44 },
  pad: { padding: 20 },
  body: {
    width: '100%',
    maxWidth: 680,
    alignSelf: 'center',
    gap: space.md,
    paddingHorizontal: 20,
    paddingBottom: space.lg,
  },
  away: { gap: 3, padding: 14, borderRadius: 14 },
  awayTitle: { fontSize: 16, lineHeight: 23, fontWeight: '600' },
  awayText: { fontSize: 14, lineHeight: 21 },
  p: { fontSize: 15, lineHeight: 22 },
  small: { fontSize: 13, lineHeight: 19 },
  title: { fontSize: 23, lineHeight: 32, fontWeight: '700' },
  name: { fontSize: 14, lineHeight: 20, fontWeight: '600' },
  line: { height: StyleSheet.hairlineWidth, marginVertical: space.xs },
  turn: { gap: space.xs },
  me: {
    alignSelf: 'flex-end',
    maxWidth: '85%',
    overflow: 'hidden',
    paddingVertical: 10,
    paddingHorizontal: space.lg,
    borderRadius: 18,
    fontSize: 16,
    lineHeight: 24,
  },
  foot: {
    width: '100%',
    maxWidth: 680,
    alignSelf: 'center',
    gap: space.sm,
    paddingHorizontal: space.lg,
    paddingTop: space.sm,
    paddingBottom: space.md,
  },
  quick: { gap: space.sm },
  chip: {
    minHeight: 40,
    justifyContent: 'center',
    paddingHorizontal: 14,
    borderWidth: StyleSheet.hairlineWidth,
    borderRadius: radius.pill,
  },
  chipText: { fontSize: 14, lineHeight: 20 },
  box: {
    flexDirection: 'row',
    alignItems: 'center',
    minHeight: 52,
    paddingLeft: space.lg,
    paddingRight: 4,
    borderWidth: StyleSheet.hairlineWidth,
    borderRadius: 26,
  },
  input: { flex: 1, fontSize: 16, minHeight: 44 },
  round: {
    width: 44,
    height: 44,
    alignItems: 'center',
    justifyContent: 'center',
    borderRadius: 22,
  },
  hint: { paddingHorizontal: space.sm },
  steps: { gap: 6, padding: space.md, borderRadius: radius.control },
  step: { flexDirection: 'row', alignItems: 'center', gap: space.sm },
  gap: { width: 16 },
  fold: { flexDirection: 'row', alignItems: 'center', gap: 6, minHeight: 44 },
  turned: { transform: [{ rotate: '90deg' }] },
});
