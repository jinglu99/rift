import type { HereWork } from '@shared/workview';
import { MAX_ATTACHMENTS } from '@shared/attachments';
import { joinMessage, messageProblem } from '@shared/pasted';
import { asOfNow, inSentence, labelsOf } from '@shared/projectref';
import { wholeProblem } from '@shared/wholechat';
import { filesOf, type Quote, quoteFrom, quoteText } from '@shared/quote';
import {
  ONLY_NAMES,
  onlyNames,
  quotesFold,
  workNow,
  workQuote,
} from '@shared/workquote';
import type { Boss } from '@shared/bosses';
import type { DeviceTask } from '@shared/state';
import type { AgentKind, AttachmentRef, SendMode } from '@shared/types';
import { useEffect, useRef, useState } from 'react';
import {
  Pressable,
  StyleSheet,
  Text,
  TextInput,
  type TextInputInstance,
  View,
} from 'react-native';

import { Button } from '@/components/button';
import { Dock, DockError } from '@/components/dock';
import { CommandList } from '@/components/command-list';
import { DraftStrip } from '@/components/draft-strip';
import { Icon } from '@/components/icon';
import { EnterSends } from '@/components/input-view';
import { MentionList } from '@/components/mention-list';
import { drafting, PastedStrip } from '@/components/pasted';
import { ProjectList } from '@/components/project-list';
import { QuotePicker } from '@/components/quote-picker';
import { QuoteStrip } from '@/components/quotes';
import { afterSheet } from '@/components/sheet';
import { useTagged } from '@/components/tagged';
import { Planning, TaskOptions } from '@/components/task-options';
import { useKept } from '@/rift/kept';
import { useAttachments } from '@/rift/use-attachments';
import { useCommands } from '@/rift/use-commands';
import { useMention } from '@/rift/use-mention';
import { useOffers } from '@/rift/use-offers';
import { useQuotes } from '@/rift/use-quoting';
import { useWork } from '@/rift/use-work';
import { useSeal } from '@/rift/use-seal';
import { radius, space } from '@/theme/tokens';
import { useSized } from '@/theme/look';
import { usePalette } from '@/theme/use-palette';

type Props = {
  // The task it writes to, whose draft it keeps.
  task: DeviceTask;
  // A message that was gone back on, by its count: its files are to go with the next one again.
  restore?: { n: number; refs: AttachmentRef[] };
  // The boss it is for, whose work the message can be about.
  boss?: Boss;
  // Something was put in from elsewhere, by its count: the user goes on writing.
  attend?: number;
  // The work whose conversation this is: a message can be about what is done in it.
  whole?: HereWork;
  // The agent is working, so a message becomes an interjection and the stop button shows.
  active: boolean;
  // Why nothing can be sent right now; replaces the placeholder and locks the input.
  blocked: string | null;
  // The first message still waits for the init script, so text can only be queued.
  firstPending?: boolean;
  // What to write here, in a few words.
  hint?: string;
  // Each resolves with an error message to show, or null on success.
  onSend(
    text: string,
    mode?: SendMode,
    attachments?: string[],
  ): Promise<string | null>;
  onInterrupt(): Promise<string | null>;
  summoned?: { n: number; agent: AgentKind };
};

// What the buttons do: during a turn an empty box stops it and text is queued or steered in;
// otherwise text is simply sent.
export function composerMode(
  active: boolean,
  hasText: boolean,
): 'interrupt' | 'send' | 'queue' {
  if (!active) return 'send';
  return hasText ? 'queue' : 'interrupt';
}

export function Composer({
  task,
  restore,
  boss,
  attend = 0,
  whole,
  active,
  blocked,
  firstPending = false,
  hint,
  onSend,
  onInterrupt,
  summoned,
}: Props) {
  const c = usePalette();
  const sized = useSized();
  const [text, setText] = useKept(`draft:${task.key}`, () => '');
  const [pastes, setPastes] = useKept<string[]>(`pastes:${task.key}`, () => []);
  const quoting = useQuotes(task.key);
  const its = useWork(boss, whole);
  const theirs = useOffers(boss);
  const labels = labelsOf(quoting.quotes);
  const shown = useTagged(text, labels);
  // A project goes along for as long as the sentence names it.
  const { quotes: quotesNow, set: setQuotes } = quoting;
  useEffect(() => {
    const left = inSentence(quotesNow, text);
    if (left !== quotesNow) setQuotes(left);
  }, [quotesNow, setQuotes, text]);
  const { upToNow, seal } = useSeal(task, (q) =>
    q.kind === 'project'
      ? asOfNow(q, theirs?.offers ?? [])
      : workNow(q, its?.work, its?.facts),
  );
  const input = useRef<TextInputInstance>(null);
  // One that still has the cursor, though the user put the keyboard away, is let go of first: it would not come back.
  const writeOn = () =>
    afterSheet(() => {
      if (input.current?.isFocused()) input.current.blur();
      input.current?.focus();
    });
  const attended = useRef(attend);
  useEffect(() => {
    if (attended.current === attend) return;
    attended.current = attend;
    writeOn();
  }, [attend]);
  const draft = drafting({ text, pastes }, (to) => {
    setText(to.text);
    setPastes(to.pastes);
  });
  const { device, id: taskId } = task;
  const files = useAttachments({ key: task.key, device, taskId });
  const back = useRef(files.restore);
  back.current = files.restore;
  useEffect(() => {
    if (restore?.n) back.current(restore.refs);
  }, [restore]);
  const commands = useCommands({
    device,
    agent: task.agent,
    workdir: task.workdir,
    ready: !blocked,
    text,
  });
  // Kept with the draft: that is still there when the page comes back before the message has gone.
  const [busy, setBusy] = useKept(`sending:${task.key}`, () => false);
  const [error, setError] = useKept(`send-error:${task.key}`, () => '');
  const [picking, setPicking] = useState(false);
  const mention = useMention({
    work: blocked ? undefined : its?.work,
    offers: blocked ? undefined : theirs?.offers,
    labels,
    onRefer: quoting.refer,
    text,
    setText,
    input,
    onPick: (r) => !!its && quoting.add([workQuote(r, its.facts)]),
  });

  const run = async (fn: () => Promise<string | null>) => {
    setBusy(true);
    setError('');
    try {
      const err = await fn();
      if (err) setError(err);
      return err === null;
    } finally {
      setBusy(false);
    }
  };

  const send = async (mode?: SendMode) => {
    if (draft.problem) return setError(draft.problem);
    if (!hasText || files.uploading || busy || blocked) return;
    const { quotes } = quoting;
    const more = quotes.filter((q) => q.raw).length;
    if (
      new Set(quotes.flatMap(filesOf)).size + more + files.drafts.length >
      MAX_ATTACHMENTS
    )
      return setError(
        `一条消息最多带 ${MAX_ATTACHMENTS} 个附件，引用里的图也算，先去掉一些`,
      );
    const now = quotes.map(upToNow);
    const long =
      wholeProblem(now) ??
      messageProblem(joinMessage({ text, pastes, quotes: now }));
    if (long) return setError(long);
    let ids: string[] = [];
    const sent = await run(async () => {
      const got = await files.ids();
      if (!got) return '附件没有传上去，先重试或移除它';
      ids = got;
      const said: Quote[] = [];
      for (const q of now) {
        const r = await seal(q);
        if (typeof r === 'string') return r;
        said.push(r);
      }
      const whole = joinMessage({ text, pastes, quotes: said });
      return onSend(whole, mode, [
        ...new Set([...ids, ...said.flatMap(filesOf)]),
      ]);
    });
    if (!sent) return;
    // More may have been written while it was on its way.
    setText((now) => (now.trim() === text.trim() ? '' : now));
    setPastes((now) => now.filter((p) => !pastes.includes(p)));
    files.sent(ids);
    quoting.sent(quotes);
  };

  // The names of tasks alone say nothing. A file alone is a message too.
  const namesOnly = pastes.length === 0 && onlyNames(text, quoting.quotes);
  const says = draft.message !== '' && !namesOnly;
  const hasText = says || files.drafts.length > 0;
  const mode = composerMode(active || (firstPending && hasText), hasText);
  const canSend =
    (says || files.ready) && !files.uploading && !busy && !blocked;
  const quotedAbove = quoting.quotes.filter((q) => q.kind !== 'project').length;
  const quoteNote =
    quoting.problem ||
    (quoting.quotes.some((q) => q.kind === 'approval')
      ? '引用不算批准。要批准，请点卡片里的「批准」'
      : namesOnly && !hasText
        ? ONLY_NAMES
        : '');
  return (
    <Dock>
      <DockError>{error || files.error}</DockError>
      <CommandList
        items={commands.items}
        onPick={(x) => setText(commands.complete(x))}
      />
      {its && <MentionList mention={mention} its={its} />}
      {theirs && <ProjectList mention={mention} its={theirs} />}
      <Planning task={task} disabled={!!blocked} />
      {/* The list needs the room there is above the keyboard. */}
      {mention.open && quotedAbove > 0 ? (
        <Text style={[styles.note, { color: c.textSecondary }]}>
          {quotesFold(quotedAbove)}
        </Text>
      ) : (
        <QuoteStrip
          quotes={quoting.quotes}
          home={{ device, id: taskId }}
          onRemove={quoting.remove}
        />
      )}
      {!!quoteNote && (
        <Text
          accessibilityRole="summary"
          style={[styles.note, { color: c.textSecondary }]}
        >
          {quoteNote}
        </Text>
      )}
      <DraftStrip files={files} device={device} taskId={taskId} />
      <PastedStrip
        pastes={pastes}
        onRemove={draft.remove}
        onOpen={draft.open}
      />
      <EnterSends
        onSend={
          mention.enter ??
          (canSend
            ? () => void send(mode === 'queue' ? 'queue' : undefined)
            : undefined)
        }
        keys={mention.keys}
        onKey={mention.key}
      >
        <TextInput
          ref={input}
          accessibilityLabel="消息"
          editable={!blocked}
          multiline
          {...shown}
          onChangeText={(next) => {
            if (!mention.typed(next)) draft.type(next);
          }}
          onSelectionChange={(e) => mention.moved(e.nativeEvent.selection.end)}
          placeholder={blocked ?? (active ? '插话或排队' : (hint ?? '继续说'))}
          placeholderTextColor={c.textTertiary}
          style={[styles.text, sized(16, 24), { color: c.text }]}
        />
      </EnterSends>
      <View style={styles.row}>
        <TaskOptions
          task={task}
          files={files}
          disabled={!!blocked}
          onQuote={() => setPicking(true)}
          onMention={
            its &&
            (() => {
              mention.begin('@');
              writeOn();
            })
          }
          onRefer={
            theirs &&
            (() => {
              mention.begin('#');
              writeOn();
            })
          }
          summoned={summoned}
          onInterrupt={() => void run(onInterrupt)}
          takeDraft={() => {
            setText('');
            setPastes([]);
            quoting.set([]);
            // Another conversation has not what is quoted to look back at, so it goes along as text.
            const quoted = quoting.quotes.map(
              (q) => `${quoteFrom(q)}：\n${q.raw ?? quoteText(q)}`,
            );
            return { text, pastes: [...quoted, ...pastes] };
          }}
        />
        <View style={styles.space} />
        {canSend && mode === 'send' && (
          <Pressable
            accessibilityRole="button"
            accessibilityLabel="发送"
            onPress={() => void send()}
            style={({ pressed }) => [
              styles.round,
              { backgroundColor: c.cta, opacity: pressed ? 0.7 : 1 },
            ]}
          >
            <Icon name="up" color={c.ctaText} />
          </Pressable>
        )}
        {mode === 'interrupt' && (
          <Pressable
            accessibilityRole="button"
            accessibilityLabel="中断"
            disabled={busy || !!blocked}
            onPress={() => void run(onInterrupt)}
            style={({ pressed }) => [
              styles.round,
              {
                backgroundColor: c.cta,
                opacity: busy || blocked ? 0.5 : pressed ? 0.7 : 1,
              },
            ]}
          >
            <View style={[styles.square, { backgroundColor: c.ctaText }]} />
          </Pressable>
        )}
        {mode === 'queue' && !firstPending && (
          <Button
            label="插话"
            disabled={!canSend}
            onPress={() => void send('steer')}
          />
        )}
        {mode === 'queue' && (
          <Button
            label="排队"
            primary
            disabled={!canSend}
            onPress={() => void send('queue')}
          />
        )}
      </View>
      {picking && (
        <QuotePicker
          here={task}
          had={quoting.quotes.length}
          onQuote={(list) => {
            setPicking(false);
            quoting.add(list);
          }}
          onClose={() => setPicking(false)}
        />
      )}
    </Dock>
  );
}

const styles = StyleSheet.create({
  row: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: space.sm,
    minHeight: 44,
    margin: -space.xs,
  },
  space: { flex: 1 },
  note: { fontSize: 13, lineHeight: 18 },
  text: {
    maxHeight: 168,
    paddingVertical: 10,
    paddingHorizontal: space.sm,
  },
  round: {
    width: 44,
    height: 44,
    borderRadius: radius.pill,
    alignItems: 'center',
    justifyContent: 'center',
  },
  square: { width: 14, height: 14, borderRadius: 3 },
});
