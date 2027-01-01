import { agentHosts } from '@shared/agentchoice';
import {
  lastSwitch,
  others,
  speakers,
  type Switched,
} from '@shared/agentswitch';
import { asksIn } from '@shared/board';
import { askTool, enterPlanTool, planOf, planTool } from '@shared/ask';
import { bossFor, bossy } from '@shared/bosses';
import { cutShort, replyTurns } from '@shared/bossreply';
import { letterOf } from '@shared/bosspage';
import { chatReadOnly, chatReadOnlyNote } from '@shared/chat';
import { agentName } from '@shared/format';
import { ownFiles } from '@shared/attachments';
import { splitMessage } from '@shared/pasted';
import { type Quote, thingQuote } from '@shared/quote';
import { agentCalled } from '@shared/quotepick';
import { fileOf } from '@shared/wholechat';
import { missing } from '@shared/outofsight';
import { fileGeneration } from '@shared/mdimage';
import { routes } from '@shared/routes';
import {
  foldProgress,
  goesFurther,
  noneOpened,
  openAt,
  openReply,
  type Opened,
  rowOf,
  withoutPassed,
} from '@shared/progress';
import { jumpTarget } from '@shared/search';
import {
  awaitingReply,
  conversation,
  initPending,
  pendingRequests,
  queueOf,
  retryNotice,
  taskKey,
  withCarried,
} from '@shared/state';
import { hiddenSeqs, rewindTargets, visibleEvents } from '@shared/rewind';
import {
  endedSteps,
  recentCountPhone,
  recentRows,
  turnEnds,
  turnTimes,
} from '@shared/turns';
import { limitsOn } from '@shared/sources';
import { waitNow } from '@shared/waits';
import type {
  AgentKind,
  Category,
  AttachmentRef,
  Event,
  MemoryNote,
  PermissionDecisionRequest,
  Task,
} from '@shared/types';
import {
  pieceRows,
  shortOf,
  talkHint,
  talkOf,
  workReadOnly,
} from '@shared/workview';
import { router } from 'expo-router';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  KeyboardAvoidingView,
  ScrollView,
  StyleSheet,
  Text,
  View,
} from 'react-native';

import { ApprovalCard } from '@/components/approval-card';
import { BackgroundBar } from '@/components/background-bar';
import { AskCard, EnterPlanCard, PlanCard } from '@/components/ask-card';
import { BossPanelButton } from '@/components/boss-panel';
import { useBosses } from '@/components/bosses';
import { Button } from '@/components/button';
import { Composer } from '@/components/composer';
import { Asks } from '@/components/consent';
import { LINE } from '@/components/dock';
import { Blocks, Elapsed, Thinking } from '@/components/feed-row';
import { ForkSheet } from '@/components/fork-sheet';
import { IconButton } from '@/components/icon-button';
import { EditSheet } from '@/components/edit-sheet';
import {
  HeldDock,
  WaitsForFolder,
  useWorkBoss,
  WorkButton,
  WorkMenu,
  WRITE,
} from '@/components/works';
import { type Held, MessageMenu } from '@/components/message-menu';
import { HaltedDock } from '@/components/limits';
import { CutOffDock } from '@/components/cut-off';
import { QueueList } from '@/components/queue-list';
import { WaitLine } from '@/components/waits';
import { RenameTask } from '@/components/rename-task';
import { RewindSheet } from '@/components/rewind-sheet';
import { BrokeDown, HandoverSheet } from '@/components/switched';
import { TaskTools } from '@/components/task-tools';
import { settingsHref } from '@/components/settings/at';
import { useOpenPanel } from '@/components/panels';
import { PlaceLine, PlaceSheet } from '@/components/place';
import { TextButton } from '@/components/text-button';
import { after } from '@/components/draft-strip';
import { useOpenAttachment } from '@/components/media';
import { QuotedText } from '@/components/quotes';
import { AsksBelow, ToLatest, WayBack } from '@/components/to-latest';
import { useQuotes, useQuoting } from '@/rift/use-quoting';
import { useAsksBelow } from '@/components/use-asks-below';
import { useFollow } from '@/components/use-follow';
import { useTail } from '@/components/use-tail';
import { useShown } from '@/components/use-shown';
import { ABOVE, useUnseen } from '@/components/use-unseen';
import { useWayBack } from '@/components/use-way-back';
import { goBack } from '@/layout/go';
import { Page, PageHead } from '@/layout/page';
import { Markdown } from '@/markdown/markdown';
import { drop, peekKept, useKept } from '@/rift/kept';
import { taskHref } from '@/rift/routes';
import { useTaskStore } from '@/rift/tasks';
import { useAsk } from '@/rift/use-ask';
import { useTaskGit } from '@/rift/use-task-git';
import { useStepAction } from '@/rift/use-step-action';
import { space } from '@/theme/tokens';
import { usePalette } from '@/theme/use-palette';

export function TaskDetail(props: {
  device: string;
  id: string;
  // The event a search found, whose message is to be shown, or 'asked' for what the task asks of the user, if anything.
  at?: string;
  // The conversation a quote led here from, by its title.
  back?: string;
  // There is a panel to its right.
  beside: boolean;
  // The sub-agent shown in it, by its card's key.
  agent?: string;
  onOpenAgent(key: string): void;
  onOpenThought(key: string): void;
}) {
  const { device, id } = props;
  const askDevice = useAsk();
  const memory = useMemo(
    () => ({
      undo: async (note: MemoryNote) => {
        const r = await askDevice(
          routes.undoMemory(device, note.id, note.version, id),
        );
        return r.ok ? null : r.error;
      },
      old: () =>
        router.push(settingsHref({ cat: 'memory', on: device, legacy: true })),
    }),
    [askDevice, device, id],
  );
  const c = usePalette();
  const {
    boards,
    devices,
    state,
    syncing,
    send,
    interrupt,
    decide,
    queued,
    resumeQueue,
    act,
    order,
    categories,
    putCategories,
    deviceName,
    deviceOnline,
    history,
    openHistory,
    retryHistory,
    earlierHistory,
    openEarlier,
    retryEarlierHistory,
    works,
  } = useTaskStore();
  // Outlives the approval card, which closes as soon as the request is settled anywhere.
  const [notice, setNotice] = useState('');
  const [renaming, setRenaming] = useState(false);
  const [atPlace, setAtPlace] = useState(false);
  const openPanel = useOpenPanel();
  const key = taskKey(device, id);
  const task = state.tasks[key];
  const bosses = useBosses();
  // The work whose conversation this is (decision 0296); those put away are read once one of them is opened.
  const whole = talkOf(works.list, task) ?? talkOf(works.archived, task);
  const bossOf = useWorkBoss();
  const lookingBack = !!task?.archived && task.role === 'boss_chat' && !whole;
  const { loadArchived } = works;
  useEffect(() => {
    if (lookingBack) loadArchived();
  }, [lookingBack, loadArchived]);
  // It may be held to a limit on models (decision 0268), which can change on any device and comes with no notice; a task
  // it stops changes its status.
  const limited = !!task?.kept_by?.length;
  const status = task?.status;
  useEffect(() => {
    if (!limited) return;
    const read = () =>
      void askDevice<Category[]>(routes.categories(device)).then(
        (r) => r.ok && putCategories(device, r.data),
      );
    read();
    const t = setInterval(read, 10_000);
    return () => clearInterval(t);
  }, [limited, device, status, askDevice, putCategories]);
  // The phone keeps no board of its own: every device goes by its id.
  const asks = useMemo(
    () => (task && bossy(task) ? asksIn(boards, task, '') : []),
    [boards, task],
  );
  const events = state.events[key];
  const name = deviceName(device);
  // Until the list of devices is there, nothing is known to be offline.
  const offline = devices !== null && !deviceOnline(device);
  // A device that is offline cannot answer; its task loads once it is back.
  const readable = !!task && deviceOnline(device);
  useEffect(() => {
    if (readable) openHistory(device, id);
  }, [readable, openHistory, device, id]);
  const loading = history(device, id);
  const earlierLoading = earlierHistory(device, id);
  const complete = !!state.complete[key];
  const historyReady = !loading.loading && !loading.error;
  const [hadMore, setHadMore] = useState(false);
  useEffect(() => {
    setHadMore(false);
  }, [key]);
  useEffect(() => {
    if (task && state.loaded[key] && !complete && (events?.length ?? 0) > 0)
      setHadMore(true);
  }, [task, state.loaded, key, complete, events]);
  // Like the desktop, without what rewinds went back on (decision 0144).
  const [shown, setShown] = useState<ReadonlySet<number>>(new Set());
  const visible = useMemo(
    () => visibleEvents(events ?? [], shown),
    [events, shown],
  );
  const hidden = useMemo(() => hiddenSeqs(events ?? []), [events]);
  const targets = useMemo(
    () => rewindTargets(visibleEvents(events ?? []), complete),
    [events, complete],
  );
  const times = useMemo(
    () => new Map((events ?? []).map((e) => [String(e.seq), e.ts])),
    [events],
  );
  const items = useMemo(() => conversation(visible), [visible]);
  // What a boss did that asks nothing of the user is one line each time, and no news (decision 0290).
  const rows = useMemo(() => foldProgress(items, visible), [items, visible]);
  const news = useMemo(() => withoutPassed(visible, rows), [visible, rows]);
  const [openedIn, setOpenedIn] = useState({ of: '', o: noneOpened });
  const opened = openedIn.of === key ? openedIn.o : noneOpened;
  const setOpened = (o: Opened) => setOpenedIn({ of: key, o });
  const now = useMemo(
    () => withCarried(state.carried[key], events ?? []),
    [state.carried, key, events],
  );
  const nowItems = useMemo(
    () => (now === events ? items : conversation(visibleEvents(now, shown))),
    [now, events, items, shown],
  );
  const turns = useMemo(() => turnTimes(visible), [visible]);
  const ends = useMemo(() => turnEnds(items, turns.ended), [items, turns]);
  const ended = useMemo(() => endedSteps(items, turns.ended), [items, turns]);
  const recent = useMemo(
    () => recentRows(items, turns, recentCountPhone),
    [items, turns],
  );
  const pending = useMemo(() => pendingRequests(events ?? []), [events]);
  const asking = useMemo(
    () => new Set(pending.map((p) => p.tool_use_id ?? '')),
    [pending],
  );
  const ask = pending[0];
  const queue = useMemo(() => queueOf(now), [now]);
  const firstPending = useMemo(() => initPending(events ?? []), [events]);
  const retry = useMemo(
    () => (task ? retryNotice(events ?? [], task.status) : ''),
    [events, task],
  );
  const step = useStepAction(device, id);
  const follow = useFollow('end', visible.length, visible[0]?.seq);
  const loadEarlier = useCallback(() => {
    if (!task || complete || (events?.length ?? 0) === 0) return;
    openEarlier(device, id, events![0].seq);
  }, [task, complete, events, openEarlier, device, id]);
  const git = useTaskGit(
    task,
    deviceOnline(device),
    useMemo(() => fileGeneration(events ?? []), [events]),
  );
  const { stay, led: stays, ref: feed } = follow;
  // A quote leads elsewhere in the same conversation, also twice to the same place.
  const [jump, setJump] = useState<{ seq: number; n: number }>();
  const asked = !jump && props.at === 'asked';
  const found = jump ? String(jump.seq) : asked ? undefined : props.at;
  const unseen = useUnseen({
    task,
    events,
    visible: news,
    items: rows,
    ready: historyReady && !!state.loaded[key],
    complete,
    failed: offline || loading.error !== '' || earlierLoading.error !== '',
    led: !!found || (asked && task?.status === 'waiting'),
    follow,
    loadEarlier,
  });
  const hit = useMemo(
    () =>
      // One that was gone back on is being unfolded.
      found &&
      (!hidden.has(Number(found)) ||
        visible.some((e) => e.seq === Number(found)))
        ? jumpTarget(items, Number(found))
        : null,
    [items, found, hidden, visible],
  );
  // The line of progress it is in, which opens for them, once for each time they are led there.
  const hitRow = hit && rowOf(rows, hit);
  const openedFor = useRef('');
  const ledTo = `${key} ${found}/${jump?.n ?? 0}`;
  useEffect(() => {
    if (!hit || openedFor.current === ledTo) return;
    openedFor.current = ledTo;
    setOpenedIn((was) => ({
      of: key,
      o: openReply(
        openAt(was.of === key ? was.o : noneOpened, rows, Number(found)),
        hit,
      ),
    }));
  }, [key, found, ledTo, hit, rows]);
  const target = unseen.target?.key ?? hitRow;
  const tail = useTail(
    rows.length,
    follow.away,
    target ? rows.findIndex((b) => b.key === target) : -1,
    loadEarlier,
  );
  // A search hit or notification on an older page loads pages until its message is in view.
  useEffect(() => {
    if (!found || !task || offline || !historyReady || complete) return;
    const evs = events ?? [];
    if (evs.length === 0) return;
    const wanted = Number(found);
    if (!Number.isFinite(wanted)) return;
    if (evs[0].seq > wanted) loadEarlier();
  }, [found, task, offline, historyReady, complete, events, loadEarlier]);
  // So does a line of progress that begins before what is there.
  const further = goesFurther(rows, complete);
  useEffect(() => {
    if (further && !offline && historyReady && earlierLoading.error === '')
      loadEarlier();
  }, [further, offline, historyReady, earlierLoading.error, loadEarlier]);
  const led = useRef<string>(undefined);
  const leading = `${found}/${jump?.n ?? 0}`;
  const leadTo = useRef(0);
  // Until they move on their own it keeps to its place: what is above it is drawn later and moves it down, and Android
  // forgets a scroll to where nothing is drawn yet.
  const lead = useCallback(
    (y: number) => {
      if (led.current === leading && !stays()) return;
      led.current = leading;
      leadTo.current = y;
      stay();
      const go = () =>
        feed.current?.scrollTo({ y: Math.max(0, y - ABOVE), animated: false });
      go();
      setTimeout(() => {
        if (stays() && leadTo.current === y) go();
      }, 300);
    },
    [leading, stay, stays, feed],
  );
  const { clear } = unseen;
  const asksBelow = useAsksBelow(asks, follow);
  const called = task ? agentCalled(task, bosses) : '';
  const speaker = useMemo(() => speakers(visible, called), [visible, called]);
  const who = typeof speaker === 'string' ? undefined : speaker;
  const switchedAt = useMemo(() => lastSwitch(events ?? []), [events]);
  // summoned opens the models at another agent.
  const [summoned, setSummoned] = useState<{ n: number; agent: AgentKind }>();
  const [handover, setHandover] = useState<Switched | null>(null);
  const [next] = task
    ? others(
        task,
        {
          execName: '',
          hosts: agentHosts(device, null, devices ?? []),
          providers: null,
          web: false,
        },
        limitsOn(task, categories[device]),
      )
    : [];
  const broke = task?.status === 'error' && !!next && task.last_error !== '';
  const quoting = useQuoting({
    key,
    items,
    ends,
    times,
    complete,
    loadEarlier,
    stuck: offline ? '现在连不上那台设备' : earlierLoading.error,
    agent: speaker,
  });
  const openAttachment = useOpenAttachment();
  const { set: setQuotes } = useQuotes(key);
  const [quoted, setQuoted] = useState<{ q: Quote; why?: string } | null>(null);
  // What was gone back on is folded away: a quote of it unfolds it first.
  const wantedSeq = found ? Number(found) : undefined;
  useEffect(() => {
    if (wantedSeq === undefined || !hidden.has(wantedSeq)) return;
    const over = events?.find(
      (e) =>
        e.type === 'rewound' &&
        e.rewind?.conversation &&
        e.rewind.to_seq <= wantedSeq &&
        wantedSeq < e.seq,
    );
    if (over) setShown((s) => (s.has(over.seq) ? s : new Set(s).add(over.seq)));
  }, [wantedSeq, hidden, events]);
  // Where to go back to after a quote led somewhere else in this conversation.
  const way = useWayBack(rows, follow);
  const { place } = unseen;
  const { note } = way;
  // What is behind a line of a reply was not before the user, so the whole of it was not either.
  const seenWhole = useMemo(() => {
    const cut = cutShort(items, replyTurns(items, ends).marks, opened);
    return cut.size ? items.filter((b) => !cut.has(b.key)) : items;
  }, [items, ends, opened]);
  const placeShown = useShown({
    task,
    items: seenWhole,
    events,
    view: follow.view,
    looking: unseen.looking,
    online: !offline,
  });
  const onPlace = useCallback(
    (key: string, y: number, height: number) => {
      place(key, y, height);
      note(key, y, height);
      placeShown(key, y, height);
    },
    [place, note, placeShown],
  );
  const jumpTo = (seq: number) => {
    clear();
    setJump((j) => ({ seq, n: (j?.n ?? 0) + 1 }));
  };
  const openQuote = (q: Quote, from: number) => {
    const work = q.kind === 'work';
    if (q.kind === 'approval' || (!work && q.seq === undefined))
      return setQuoted({ q });
    if (!q.task) {
      if (q.seq === undefined) return;
      way.leave(from);
      return jumpTo(q.seq);
    }
    const there = Object.values(state.tasks).find((t) => t.id === q.task);
    if (!there)
      return setQuoted({
        q,
        why: `${missing(work ? '这个任务' : '原来的对话', q.task, { ...state, order, online: deviceOnline, deviceName })}。这里是引用时留下的内容。`,
      });
    if (!deviceOnline(there.device))
      return setQuoted({
        q,
        why: `${work ? '这个任务' : '这段对话'}在「${deviceName(there.device)}」上，它现在离线。这里是引用时留下的内容。`,
      });
    const href = taskHref(there.device, there.id, q.seq);
    router.push({
      ...href,
      params: { ...href.params, back: task?.title ?? '' },
    });
  };
  const seeking =
    !!found &&
    !complete &&
    historyReady &&
    (events?.[0]?.seq ?? 0) > Number(found);
  const [held, setHeld] = useState<Held | null>(null);
  // How often something was put into the message box that is to be written on.
  const [attend, setAttend] = useState(0);
  useEffect(() => {
    if (peekKept<string>(WRITE) !== key) return;
    drop(WRITE);
    setAttend((n) => n + 1);
  }, [key]);
  const [tools, setTools] = useState(false);
  const [rewindAt, setRewindAt] = useState<number | null>(null);
  const [editAt, setEditAt] = useState<number | null>(null);
  const [forkAt, setForkAt] = useState<number | null>(null);
  // What went back into the message box: written again there, by its count.
  const [, setDraft] = useKept(`draft:${key}`, () => '');
  const [, setPastes] = useKept<string[]>(`pastes:${key}`, () => []);
  const [restore, setRestore] = useState<{ n: number; refs: AttachmentRef[] }>({
    n: 0,
    refs: [],
  });

  const intoBox = (message: string, refs: AttachmentRef[]) => {
    const { text, pastes, quotes = [] } = splitMessage(message);
    setDraft(text);
    setPastes(pastes);
    setQuotes(quotes);
    setRestore((r) => ({ n: r.n + 1, refs: ownFiles(refs, quotes) }));
  };
  const editing = events?.find((e) => e.seq === editAt);

  const active = task?.status === 'running' || task?.status === 'waiting';
  const blocked = offline ? '设备离线' : null;
  const respond = async (req: PermissionDecisionRequest) => {
    const err = await decide(device, id, ask?.request_id ?? '', req);
    setNotice(err ?? '');
    return err;
  };
  const card = {
    id: `${key}/${ask?.request_id}`,
    more: pending.length - 1,
    online: !blocked,
    onRespond: respond,
  };
  const quiet = { color: c.textTertiary };
  const wait = waitNow(task, () => !offline);
  const isBoss = !!task && bossy(task);
  const boss = isBoss ? bossFor(bosses, task) : undefined;
  const replies = useMemo(
    () => (isBoss ? replyTurns(items, ends) : undefined),
    [isBoss, items, ends],
  );
  const talkAside = async () => {
    const r = await askDevice<Task>(
      routes.startBossChat(device, task?.category_id),
    );
    if (r.ok) router.push(taskHref(device, r.data.id));
    else setNotice(`没能另开一段：${r.error}`);
  };
  const own = task?.agent === 'claude-code' && !task.agent_device_id;
  const forkWhy = !own
    ? '只有在这台设备上运行的 Claude Code 任务能分叉'
    : offline
      ? '连不上任务所在的设备'
      : undefined;
  const rewindWhy = !own
    ? '只有在这台设备上运行的 Claude Code 任务能回退'
    : offline
      ? '连不上任务所在的设备'
      : active || firstPending
        ? '任务正在运行，等这一轮结束再回退'
        : undefined;
  const lastFork = turns.ended.findLast(
    (t) => t.fork && t.endSeq > switchedAt,
  )?.fork;
  const toggle = useCallback(
    (seq: number) =>
      setShown((s) => {
        const next = new Set(s);
        if (!next.delete(seq)) next.add(seq);
        return next;
      }),
    [],
  );
  const loud = { color: c.textAttention };
  const last = items.at(-1);
  const stepping =
    last?.kind === 'steps' && last.rows.some((r) => recent.has(r.key));

  return (
    <Page beside={props.beside}>
      {/* Edge-to-edge Android does not resize the window for the keyboard, so pad on both platforms. */}
      <KeyboardAvoidingView style={styles.root} behavior="padding">
        <PageHead
          small
          title={whole?.title ?? (task ? task.title || '未命名任务' : '任务')}
          sub={
            !task ? undefined : syncing.includes(device) ? (
              '正在同步…'
            ) : wait ? (
              <WaitLine wait={wait} />
            ) : whole ? (
              `${bossOf(whole).name}${whole.archived_at ? '，已归档' : bossOf(whole).off ? '停用了' : '在管'} · ${shortOf(whole, pieceRows(whole, deviceOnline))}`
            ) : bossy(task) ? (
              `${bossFor(bosses, task)?.title || '总管'}，在 ${name} 上`
            ) : (
              <PlaceLine
                task={task}
                git={git}
                onPress={() => setAtPlace(true)}
              />
            )
          }
          onLongPress={
            task
              ? () => (whole ? setTools(true) : setRenaming(true))
              : undefined
          }
          right={
            task && (
              <>
                {task.role === 'boss' && boss && (
                  <BossPanelButton
                    boss={boss}
                    here={task}
                    blocked={!!blocked}
                    noQuote={
                      blocked ??
                      (ask?.request_id ? '有一步在等你批准，处理完再引用' : '')
                    }
                    onQuoted={() => setAttend((n) => n + 1)}
                    onTalkAside={() => void talkAside()}
                  />
                )}
                {whole && (
                  <WorkButton
                    w={whole}
                    onWrite={() => setAttend((n) => n + 1)}
                  />
                )}
                {task.role === 'boss_chat' && boss && !whole && (
                  <TextButton
                    label="回主对话"
                    onPress={() =>
                      router.push(taskHref(boss.device, boss.task.id))
                    }
                  />
                )}
                <IconButton
                  icon="more"
                  label="更多操作"
                  onPress={() => setTools(true)}
                />
              </>
            )
          }
        />

        {!task ? (
          <Text style={[styles.p, styles.alone, quiet]}>
            {state.gone[key]
              ? '这个任务已经删除。'
              : offline && !order.includes(device)
                ? '找不到这个任务，它所在的设备可能已被移除。'
                : offline
                  ? `${name} 离线了，等它重新上线后才能看到这个任务。`
                  : '正在读取任务…'}
          </Text>
        ) : (
          <>
            <View style={styles.notes}>
              {offline && items.length > 0 && (
                <Text style={[styles.note, quiet]}>
                  设备离线，显示的是离线前收到的内容
                </Text>
              )}
              {retry !== '' && (
                <Text accessibilityRole="summary" style={[styles.note, loud]}>
                  {retry}
                </Text>
              )}
              {(loading.loading || unseen.searching) && (
                <Text accessibilityRole="summary" style={[styles.note, quiet]}>
                  正在加载对话记录…
                </Text>
              )}
              {loading.error !== '' && (
                <View style={styles.failed}>
                  <Text
                    accessibilityRole="alert"
                    style={[styles.note, styles.grow, loud]}
                  >
                    没能加载对话记录：{loading.error}
                  </Text>
                  <TextButton
                    label="重试"
                    onPress={() => retryHistory(device, id)}
                  />
                </View>
              )}
              {[notice, step.notice].filter(Boolean).map((n) => (
                <Text
                  key={n}
                  accessibilityRole="alert"
                  style={[styles.note, loud]}
                >
                  {n}
                </Text>
              ))}
            </View>
            <View style={styles.root}>
              <ScrollView
                {...follow.props}
                keyboardShouldPersistTaps="handled"
                testID="feed"
                onScrollBeginDrag={(e) => {
                  follow.props.onScrollBeginDrag(e);
                  unseen.drop();
                }}
                onScroll={(e) => {
                  follow.props.onScroll(e);
                  tail.onScroll(e);
                  unseen.noteRead();
                  asksBelow.check();
                }}
                onLayout={(e) => {
                  follow.props.onLayout(e);
                  asksBelow.check();
                }}
                // What is added above moves nothing under the reader.
                maintainVisibleContentPosition={keepPlace}
                style={[styles.root, unseen.unplaced && styles.unplaced]}
                contentContainerStyle={styles.feed}
              >
                {items.length === 0 && !loading.loading && !loading.error && (
                  <Text style={[styles.p, quiet]}>
                    {offline
                      ? '等设备上线后才能看到对话记录。'
                      : '还没有内容。'}
                  </Text>
                )}
                {earlierLoading.error !== '' ? (
                  <View style={styles.failed}>
                    <Text
                      accessibilityRole="alert"
                      style={[styles.note, styles.grow, loud]}
                    >
                      没能加载更早的消息：{earlierLoading.error}
                    </Text>
                    <TextButton
                      label="重试"
                      onPress={() => retryEarlierHistory(device, id)}
                    />
                  </View>
                ) : earlierLoading.loading ? (
                  <Text
                    accessibilityRole="summary"
                    style={[styles.note, quiet]}
                  >
                    正在加载更早的消息…
                  </Text>
                ) : tail.start > 0 ? (
                  <TextButton label="看更早的内容" quiet onPress={tail.more} />
                ) : complete ? (
                  hadMore ? (
                    <Text style={[styles.note, quiet]}>已加载全部对话</Text>
                  ) : null
                ) : (events?.length ?? 0) > 0 ? (
                  <TextButton
                    label="加载更早的消息"
                    quiet
                    onPress={loadEarlier}
                  />
                ) : null}
                <Blocks
                  items={rows.slice(tail.start)}
                  opened={opened}
                  onOpened={setOpened}
                  ended={ended}
                  recent={recent}
                  asking={asking}
                  wait={wait}
                  agent={props.agent}
                  workdir={task.workdir}
                  device={device}
                  taskId={id}
                  quoting={{
                    has: quoting.has,
                    loading: quoting.loading,
                    turn: quoting.turn,
                    block: (b, part) => {
                      const q = quoting.of(b, part);
                      if (q) quoting.add([q]);
                    },
                    open: openQuote,
                  }}
                  onOpenAgent={props.onOpenAgent}
                  onOpenThought={props.onOpenThought}
                  onStep={step.run}
                  times={times}
                  ends={ends}
                  onHold={setHeld}
                  rewind={{
                    // The work a boss gave away would not come back.
                    to: isBoss ? none : targets,
                    why: rewindWhy,
                    go: setRewindAt,
                    edit: setEditAt,
                    shown,
                    hidden,
                    toggle,
                  }}
                  fork={isBoss ? undefined : { why: forkWhy, go: setForkAt }}
                  who={who}
                  from={switchedAt}
                  onHandover={setHandover}
                  failed={
                    broke
                      ? items.findLast((b) => b.kind === 'error')?.key
                      : undefined
                  }
                  memory={memory}
                  boss={
                    replies && {
                      name: boss?.name ?? task.title,
                      avatar: boss?.avatar,
                      replies,
                    }
                  }
                  onPlace={onPlace}
                  newFrom={unseen.newFrom}
                  target={
                    unseen.target
                      ? { ...unseen.target, quiet: true, found: unseen.found }
                      : hitRow
                        ? { key: hitRow, n: jump?.n, found: lead }
                        : undefined
                  }
                />
                {ask?.tool === planTool && (
                  <View accessibilityLabel="计划">
                    <Markdown
                      text={planOf(ask.input ?? {}) || '（计划是空的）'}
                    />
                  </View>
                )}
                {!offline && awaitingReply(items, task.status, !!wait) && (
                  <Thinking next={stepping} />
                )}
                {active && !!turns.running && <Elapsed since={turns.running} />}
                <Asks
                  list={asks}
                  events={events ?? noEvents}
                  onQuote={(t) => quoting.add([thingQuote(t)])}
                  onPlace={asksBelow.place}
                />
                {firstPending && !active && !task.cut_off && (
                  <View style={styles.rerun}>
                    <Text style={[styles.p, quiet]}>
                      第一条消息还没交给
                      Agent，改好项目的初始化脚本后可以重新运行。
                    </Text>
                    <Button
                      label="重新运行初始化脚本"
                      disabled={!!blocked}
                      onPress={() =>
                        void act(routes.retryInitScript(device, id)).then((e) =>
                          setNotice(e ?? ''),
                        )
                      }
                    />
                  </View>
                )}
                {broke && (
                  <BrokeDown
                    name={agentName[task.agent]}
                    why={task.last_error}
                    disabled={!!blocked}
                    onSwitch={() =>
                      setSummoned((s) => ({ n: (s?.n ?? 0) + 1, agent: next }))
                    }
                  />
                )}
                {!broke &&
                  task.status === 'error' &&
                  task.last_error !== '' && (
                    <Text
                      accessibilityRole="alert"
                      style={[styles.p, { color: c.textError }]}
                    >
                      {task.last_error}
                    </Text>
                  )}
              </ScrollView>
              <WayBack
                raised={follow.away}
                looking={seeking}
                label={
                  way.left
                    ? '回到刚才的位置'
                    : props.back
                      ? `回到${props.back}的对话`
                      : ''
                }
                onPress={() => {
                  if (!way.left) return goBack();
                  const seq = way.back();
                  if (seq !== undefined) jumpTo(seq);
                }}
              />
              {follow.away && asksBelow.count > 0 ? (
                <AsksBelow
                  count={asksBelow.count}
                  onPress={() => {
                    unseen.clear();
                    asksBelow.go();
                  }}
                />
              ) : (
                <ToLatest
                  away={follow.away}
                  unread={follow.unread}
                  onPress={() => {
                    unseen.clear();
                    follow.latest();
                  }}
                />
              )}
            </View>
            <BackgroundBar
              items={nowItems}
              wait={wait?.background ? wait : undefined}
              disabled={!!blocked}
              onStep={step.run}
            />
            {ask?.request_id ? (
              ask.tool === askTool ? (
                <AskCard key={card.id} input={ask.input ?? {}} {...card} />
              ) : ask.tool === planTool ? (
                <PlanCard key={card.id} {...card} />
              ) : ask.tool === enterPlanTool ? (
                <EnterPlanCard key={card.id} {...card} />
              ) : (
                <ApprovalCard
                  key={card.id}
                  request={ask}
                  workdir={task.workdir}
                  letter={letterOf(
                    ask,
                    boss?.category,
                    categories[device],
                    (id) =>
                      devices?.find((d) => d.info.device_id === id)?.info
                        .name ?? '一台已经不在的设备',
                  )}
                  onFree={async (l) => {
                    const r = await askDevice(
                      routes.updateCategory(device, l.from.id, {
                        reach: { [l.to.id]: 'free' },
                      }),
                    );
                    return r.ok ? null : r.error;
                  }}
                  {...card}
                />
              )
            ) : // Its conversation may be on another device, which hears of it a little later.
            chatReadOnly(task) || whole?.archived_at ? (
              <Text style={[styles.readOnly, quiet]}>
                {whole ? workReadOnly : chatReadOnlyNote}
              </Text>
            ) : (
              <>
                <HaltedDock
                  task={task}
                  disabled={!!blocked}
                  onFail={(why) => setNotice(why ? `没能换：${why}` : '')}
                />
                <CutOffDock
                  task={task}
                  disabled={!!blocked}
                  onFail={(why) => setNotice(why ? `没能继续：${why}` : '')}
                />
                <HeldDock
                  tasks={
                    whole ? whole.pieces.flatMap((p) => p.task ?? []) : [task]
                  }
                  own={!whole}
                  disabled={!!blocked}
                />
                <WaitsForFolder task={task} />
                <QueueList
                  queue={queue}
                  wait={wait}
                  held={!!task.waits_for}
                  disabled={!!blocked}
                  onOp={async (qid, op) => {
                    const err = await queued(device, id, qid, op);
                    setNotice(err ?? '');
                    return err;
                  }}
                  onResume={() =>
                    void resumeQueue(device, id).then((e) => setNotice(e ?? ''))
                  }
                />
                <Composer
                  task={task}
                  boss={boss}
                  attend={attend}
                  whole={whole}
                  restore={restore}
                  active={active}
                  blocked={blocked}
                  firstPending={firstPending}
                  hint={
                    whole
                      ? talkHint(whole, bossOf(whole))
                      : !isBoss
                        ? undefined
                        : task.role === 'boss'
                          ? `告诉${boss?.name ?? task.title}要做什么`
                          : '接着说'
                  }
                  onSend={(text, mode, files) => {
                    way.forget();
                    return send(device, id, text, mode, files);
                  }}
                  onInterrupt={() => interrupt(device, id)}
                  summoned={summoned}
                />
              </>
            )}
          </>
        )}
      </KeyboardAvoidingView>
      {quoted && (
        <QuotedText
          q={quoted.q}
          why={quoted.why}
          onFile={() => {
            const { file = '', chat = '' } = quoted.q;
            setQuoted(null);
            after(() =>
              openAttachment({
                id: file,
                name: fileOf(chat),
                mime: 'text/markdown',
                size: 0,
                kind: 'file',
              }),
            );
          }}
          onClose={() => setQuoted(null)}
        />
      )}
      {handover && (
        <HandoverSheet
          device={device}
          taskId={id}
          of={handover}
          onWhole={(a) => {
            setHandover(null);
            after(() => openAttachment(a));
          }}
          onClose={() => setHandover(null)}
        />
      )}
      {held && <MessageMenu of={held} onClose={() => setHeld(null)} />}
      {tools && whole && (
        <WorkMenu
          w={whole}
          onBoss={
            boss && (() => router.push(taskHref(boss.device, boss.task.id)))
          }
          onClose={() => setTools(false)}
        />
      )}
      {tools && task && !whole && (
        <TaskTools
          task={task}
          git={git}
          fork={{
            go: () => lastFork && setForkAt(lastFork.seq),
            why:
              forkWhy ??
              (!lastFork
                ? '还没有一轮结束'
                : lastFork.ok
                  ? undefined
                  : '这一轮早于分叉功能，不能从这里分叉'),
          }}
          onWhere={() => after(() => setAtPlace(true))}
          onClose={() => setTools(false)}
        />
      )}
      {atPlace && task && (
        <PlaceSheet
          task={task}
          git={git}
          onOpen={(panel) => openPanel({ panel })}
          onClose={() => setAtPlace(false)}
        />
      )}
      {forkAt !== null && task && (
        <ForkSheet
          device={device}
          id={id}
          seq={forkAt}
          chat={!!task.chat}
          onDone={(t) => {
            setForkAt(null);
            router.push(taskHref(device, t.id));
          }}
          onClose={() => setForkAt(null)}
        />
      )}
      {rewindAt !== null && (
        <RewindSheet
          device={device}
          id={id}
          seq={rewindAt}
          onDone={(talk) => {
            setRewindAt(null);
            if (!talk) return;
            const said = events?.find((e) => e.seq === rewindAt);
            intoBox(said?.text ?? '', said?.attachments ?? []);
          }}
          onClose={() => setRewindAt(null)}
        />
      )}
      {editing && (
        <EditSheet
          key={editing.seq}
          device={device}
          id={id}
          seq={editing.seq}
          message={editing.text ?? ''}
          attachments={editing.attachments ?? []}
          blocked={rewindWhy}
          onDone={(unsent) => {
            setEditAt(null);
            setNotice(unsent?.why ?? '');
            if (unsent) intoBox(unsent.message, editing.attachments ?? []);
          }}
          onClose={() => setEditAt(null)}
        />
      )}
      {renaming && task && (
        <RenameTask
          device={device}
          id={id}
          title={task.title}
          onClose={() => setRenaming(false)}
        />
      )}
    </Page>
  );
}

const column = {
  width: '100%',
  maxWidth: LINE + 40,
  alignSelf: 'center',
  paddingHorizontal: 20,
} as const;

const noEvents: Event[] = [];
const none: ReadonlySet<string> = new Set();
const keepPlace = { minIndexForVisible: 1 };

const styles = StyleSheet.create({
  unplaced: { opacity: 0 },
  root: { flex: 1 },
  notes: { ...column, gap: 2 },
  note: { fontSize: 13, lineHeight: 18 },
  failed: { flexDirection: 'row', alignItems: 'center' },
  grow: { flex: 1 },
  feed: {
    ...column,
    paddingTop: space.md,
    paddingBottom: space.lg,
    gap: space.md,
  },
  rerun: { gap: space.sm, alignItems: 'flex-start' },
  p: { fontSize: 15, lineHeight: 22 },
  alone: { padding: 20 },
  readOnly: {
    fontSize: 14,
    lineHeight: 20,
    textAlign: 'center',
    padding: space.lg,
  },
});
